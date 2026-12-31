package app

import (
	"slices"
	"testing"
)

func TestCloudAgentBoardBuildUsesCurrentExitAndBoundReferences(t *testing.T) {
	service, _, _ := agentMediaFixture(t)
	policy, err := service.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	const canvasID, scriptID = "agent-canvas", "letter-storyboard"
	const redExit, blueExit = "乙左手握红信。", "乙右手握蓝信。\n窗光从右侧照入。"
	readCanvas := func() map[string]any {
		t.Helper()
		project, err := service.repo.CanvasProjectForUser("user", canvasID)
		if err != nil {
			t.Fatal(err)
		}
		return mustCreationDocument(t, project.PayloadJSON)
	}
	mutate := func(tool, callID string, args map[string]any) {
		t.Helper()
		args["nodeId"] = scriptID
		call := cloudAgentStoryboardCall(t, tool, callID, args)
		if _, err := applyCloudAgentStoryboardMutation(service.repo, "user", canvasID, call, policy); err != nil {
			t.Fatal(err)
		}
	}
	readRows := func(doc map[string]any) []map[string]any {
		t.Helper()
		_, _, rows, err := storyboardNodeFromDocument(doc, scriptID)
		if err != nil || len(rows) != 3 {
			t.Fatalf("expected three letter shots: rows=%v error=%v", rows, err)
		}
		return rows
	}
	mutate("canvas_create_storyboard", "create-letters", map[string]any{
		"snapshotHash": cloudAgentCanvasHash(readCanvas()), "title": "递信、拆信与多年后",
		"rows": []map[string]any{
			{"durationSeconds": 3, "plotDescription": "甲递信。", "continuityOut": redExit},
			{"durationSeconds": 4, "imageGenerationPrompt": "乙低头。", "videoMotionPrompt": "乙拆信。", "continueFromPrevious": true, "continuityOut": "乙读完信。"},
			{"durationSeconds": 5, "plotDescription": "多年后。"},
		},
	})
	doc := readCanvas()
	rows := readRows(doc)
	firstID, secondID := stringValue(rows[0]["id"]), stringValue(rows[1]["id"])
	mutate("canvas_edit_storyboard", "bind-images", map[string]any{
		"snapshotHash": cloudAgentCanvasHash(doc), "rowId": secondID, "action": "bind_assets", "linkedNodeIds": []string{"hero", "cat"},
	})
	build := func(images, videos bool) map[string]any {
		t.Helper()
		call := cloudAgentStoryboardCall(t, "canvas_build_board", "build-letters", map[string]any{
			"snapshotHash": cloudAgentCanvasHash(readCanvas()), "storyboardNodeId": scriptID, "keyframes": images, "videos": videos,
			"acts": []map[string]any{{"label": "倒序审片", "rowIds": []string{secondID, firstID}}},
		})
		if _, err := applyCloudAgentBuildBoard(service.repo, "user", canvasID, call, policy); err != nil {
			t.Fatal(err)
		}
		return readCanvas()
	}
	inspect := func(doc map[string]any, nodeID, mode string) cloudAgentMediaArgs {
		t.Helper()
		call := cloudAgentStoryboardCall(t, "generate_media_batch", "inspect", map[string]any{"mode": mode, "items": []map[string]any{{"nodeId": nodeID}}})
		args, err := decodeCloudAgentMediaBatchArgs(call.Function.Arguments)
		if err != nil {
			t.Fatal(err)
		}
		item, err := cloudAgentMediaBatchItemArgs(doc, args, 0)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	doc = build(true, false)
	rows = readRows(doc)
	frameID := stringValue(rows[1]["imageNodeId"])
	frame := inspect(doc, frameID, "image")
	if frame.Prompt != "乙低头。\n承接上镜："+redExit || !slices.Equal(frame.ReferenceNodeIDs, []string{"hero", "cat"}) {
		t.Fatalf("wrong second keyframe prompt or reference order: %q %v", frame.Prompt, frame.ReferenceNodeIDs)
	}
	if later := inspect(doc, stringValue(rows[2]["imageNodeId"]), "image"); later.Prompt != "多年后。" || len(later.ReferenceNodeIDs) != 0 {
		t.Fatalf("independent scene inherited another row's inputs: %q %v", later.Prompt, later.ReferenceNodeIDs)
	}
	mutate("canvas_edit_storyboard", "edit-exit", map[string]any{
		"snapshotHash": cloudAgentNodeHash(doc, scriptID), "action": "update", "rowId": firstID, "patch": map[string]any{"continuityOut": blueExit},
	})
	doc = build(true, true)
	rows = readRows(doc)
	video := inspect(doc, stringValue(rows[1]["videoNodeId"]), "video")
	if video.Prompt != "乙拆信。\n落幅：乙读完信。\n承接上镜："+blueExit || !slices.Equal(video.ReferenceNodeIDs, []string{"hero", "cat", frameID}) || video.VideoStartFrameNodeID != frameID {
		t.Fatalf("wrong second video prompt or frame bindings: %q %v %q", video.Prompt, video.ReferenceNodeIDs, video.VideoStartFrameNodeID)
	}
	if kept := inspect(doc, stringValue(rows[1]["imageNodeId"]), "image"); kept.NodeID != frameID || kept.Prompt != frame.Prompt {
		t.Fatalf("board replaced existing keyframe: %s %q", kept.NodeID, kept.Prompt)
	}
	if later := inspect(doc, stringValue(rows[2]["videoNodeId"]), "video"); later.Prompt != "多年后。" || !slices.Equal(later.ReferenceNodeIDs, []string{stringValue(rows[2]["imageNodeId"])}) {
		t.Fatalf("later scene inherited another row's video inputs: %q %v", later.Prompt, later.ReferenceNodeIDs)
	}
}

func TestCloudAgentBoardContinuityRequiresAdjacentRowAndExistingPrompt(t *testing.T) {
	previous := map[string]any{"id": "letter", "continuityOut": "红信\n左手"}
	shot := map[string]any{"id": "open", "continuityFromRowId": "letter"}
	for _, example := range []struct {
		name, prompt, want string
		preceding          []map[string]any
	}{
		{"empty base", "", "", []map[string]any{previous}},
		{"blank exit", "拆信", "拆信", []map[string]any{{"id": "letter", "continuityOut": "  "}}},
		{"deleted predecessor", "拆信", "拆信", nil},
		{"inserted scene", "拆信", "拆信", []map[string]any{previous, {"id": "later", "continuityOut": "绿灯"}}},
		{"complete multiline block", "承接上镜：红信\n左手\n拆信", "承接上镜：红信\n左手\n拆信", []map[string]any{previous}},
	} {
		t.Run(example.name, func(t *testing.T) {
			shot["imageGenerationPrompt"] = example.prompt
			rows := append(slices.Clone(example.preceding), shot)
			if got := cloudAgentBoardRowPrompt(rows, len(rows)-1, "imageGenerationPrompt"); got != example.want {
				t.Fatalf("got %q, want %q", got, example.want)
			}
		})
	}
}

func TestCloudAgentBoardRespectsLockedStoryboard(t *testing.T) {
	service, canvas := cloudAgentStoryboardFixture(t)
	createCloudAgentStoryboardForTest(t, service, canvas)
	doc := mustCreationDocument(t, canvas.PayloadJSON)
	script, _, _, err := storyboardNodeFromDocument(doc, "storyboard-1")
	if err != nil {
		t.Fatal(err)
	}
	script["metadata"].(map[string]any)["locked"] = true
	policy, err := service.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveCloudAgentDocument(service.repo, canvas, doc, policy); err != nil {
		t.Fatal(err)
	}
	call := cloudAgentStoryboardCall(t, "canvas_build_board", "build-locked", map[string]any{"snapshotHash": cloudAgentCanvasHash(doc), "storyboardNodeId": "storyboard-1"})
	_, err = applyCloudAgentBuildBoard(service.repo, "user", canvas.ID, call, policy)
	if rejected, ok := err.(*cloudAgentFieldArgumentError); !ok || rejected.Issue != "target_locked" {
		t.Fatalf("expected locked storyboard rejection, got %v", err)
	}
}
