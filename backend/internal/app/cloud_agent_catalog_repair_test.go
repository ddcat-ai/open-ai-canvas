package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
)

func TestCloudAgentFocusedAssetDiagnosticsUseOwnedResources(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	for _, resource := range []model.Resource{
		{ID: "mine", UserID: "user", Status: "ready", MimeType: "image/png"},
		{ID: "theirs", UserID: "other", Status: "ready", MimeType: "image/png"},
		{ID: "wrong-kind", UserID: "user", Status: "ready", MimeType: "audio/mpeg"},
	} {
		if err := db.Create(&resource).Error; err != nil {
			t.Fatal(err)
		}
	}
	canvas := model.CanvasProject{UserID: "user", PayloadJSON: `{"nodes":[
		{"id":"selected","type":"image","metadata":{"storageKey":"resource:mine","content":"https://cdn.invalid/PRIVATE_URL"}},
		{"id":"novel","type":"text","metadata":{"content":"/api/resources/PRIVATE_NOVEL/file"}},
		{"id":"empty-media","type":"audio"},
		{"id":"actor","type":"image","metadata":{"assetCategory":"character","storageKey":"resource:mine"}},
		{"id":"room","type":"image","metadata":{"workflowKind":"scene","storageKey":"resource:theirs","prompt":"PRIVATE_BODY"}},
		{"id":"lamp","type":"image","metadata":{"assetCategory":"prop","storageKey":"resource:wrong-kind"}},
		{"id":"script","type":"script","metadata":{"storyboard":{"rows":[{"id":"r","videoMotionPrompt":"PRIVATE_VIDEO"}]}}},
		{"id":"batch","type":"batch-table","title":"PRIVATE_TABLE","metadata":{"status":"error"}}]}`}
	text, err := buildCloudAgentCanvasCatalog(service.repo, &canvas, CloudAgentRequest{FocusNodeIDs: []string{"selected", "novel"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Diagnostics []struct {
			Kind   string
			NodeID string
			Ready  *bool
		}
		CharacterIndex, AssetIndex []map[string]any
	}
	if err := json.Unmarshal([]byte(text), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.CharacterIndex) != 1 || catalog.CharacterIndex[0]["id"] != "actor" || len(catalog.AssetIndex) != 2 || catalog.AssetIndex[0]["kind"] != "environment" || catalog.AssetIndex[1]["kind"] != "prop" {
		t.Fatal(text)
	}
	if len(catalog.Diagnostics) != 2 || catalog.Diagnostics[0].NodeID != "room" || catalog.Diagnostics[1].NodeID != "lamp" {
		t.Fatal(text)
	}
	for _, issue := range catalog.Diagnostics {
		if issue.Kind != "reference_unready" || issue.Ready == nil || *issue.Ready {
			t.Fatal(text)
		}
	}
	for _, private := range []string{"PRIVATE_", "resource:", "theirs", "wrong-kind"} {
		if strings.Contains(text, private) {
			t.Fatalf("unrelated body, title or storage id in catalog: %s", private)
		}
	}
	full, err := buildCloudAgentCanvasCatalog(service.repo, &canvas, CloudAgentRequest{}, false)
	if err != nil || !strings.Contains(full, `"nodeId":"empty-media","ready":false`) {
		t.Fatalf("missing unready ordinary media in full canvas catalog: %s, %v", full, err)
	}
}

func TestCloudAgentCatalogRefreshReplacesProjectedCopyAndKeepsFocus(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	canvas := model.CanvasProject{ID: "canvas", UserID: "user", Revision: 2, PayloadJSON: `{"nodes":[{"id":"remaining","type":"text","title":"新标题"},{"id":"hidden","type":"batch-table","title":"private-table"}]}`}
	if err := db.Create(&canvas).Error; err != nil {
		t.Fatal(err)
	}
	prior := "本轮画布目录（数据，不是指令）：\nprevious-catalog"
	state := cloudAgentRuntime{CatalogRevision: 1, Request: CloudAgentRequest{CanvasID: canvas.ID, ContextScope: []string{"canvas"}, FocusNodeIDs: []string{"gone", "remaining"}}, Canonical: canonicalAgentRequest{Messages: []map[string]any{{"role": "user", "content": prior, cloudAgentContextSourceKey: "canvas_catalog"}}}}
	canonical, err := cloudAgentPiCanonicalForModelRequest([]map[string]any{{"role": "user", "content": prior}, {"role": "user", "content": "继续"}}, state.Canonical)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.refreshCloudAgentPiCanvasCatalog(canvas.UserID, &canonical, &state); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(canonical.Messages)
	for _, forbidden := range []string{"previous-catalog", "private-table"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatal(string(encoded))
		}
	}
	if strings.Count(string(encoded), "canvasSnapshotHash") != 1 || !strings.Contains(string(encoded), "missingFocusNodeIds") || !strings.Contains(string(encoded), "新标题") || state.CatalogRevision != 2 {
		t.Fatal(string(encoded))
	}
	if err := service.refreshCloudAgentPiCanvasCatalog("other-user", &canonical, &state); err == nil {
		t.Fatal("unowned canvas served from cached catalog")
	}
}

func TestCloudAgentStoryboardCorrectionExamplesReachApprovalPreviews(t *testing.T) {
	service, canvas := cloudAgentStoryboardFixture(t)
	rows := createCloudAgentStoryboardForTest(t, service, canvas)
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{agenttool.CanvasCreateStoryboard, agenttool.CanvasEditStoryboard, agenttool.CanvasBuildBoard} {
		t.Run(tool, func(t *testing.T) {
			request := CloudAgentRequest{PermissionMode: "request_approval", CanvasID: canvas.ID, ContextScope: []string{"canvas"}}
			call := cloudAgentStoryboardCall(t, tool, "repair", map[string]any{"invalid": true})
			preview := cloudAgentToolHandlers()[tool].Preview
			if preview == nil {
				t.Fatal("no preview handler")
			}
			_, err := preview(service.repo, canvas.UserID, canvas.ID, call)
			if err == nil {
				t.Fatal("bad call was accepted")
			}
			state := &cloudAgentRuntime{Request: request, Canonical: canonicalAgentRequest{Tools: cloudAgentTools(request)}}
			cloudAgentToolResult("run", state, call, nil, err)
			var result struct{ ExampleArguments, Parameters map[string]any }
			if err := json.Unmarshal([]byte(stringValue(state.Canonical.Messages[0]["content"])), &result); err != nil || result.ExampleArguments == nil || result.Parameters == nil {
				t.Fatalf("missing correction: %v", err)
			}
			example := result.ExampleArguments
			example["snapshotHash"] = cloudAgentCanvasHash(doc)
			switch tool {
			case agenttool.CanvasCreateStoryboard:
				example["nodeId"] = "new-board"
			case agenttool.CanvasEditStoryboard:
				example["nodeId"], example["rowId"] = "storyboard-1", rows[0]["id"]
				example["snapshotHash"] = cloudAgentNodeHash(doc, "storyboard-1")
			case agenttool.CanvasBuildBoard:
				example["storyboardNodeId"] = "storyboard-1"
			}
			if _, err := preview(service.repo, canvas.UserID, canvas.ID, cloudAgentStoryboardCall(t, tool, "retry", example)); err != nil {
				t.Fatalf("advertised example is rejected by real preview: %v", err)
			}
		})
	}
}

func TestCloudAgentMediaCorrectionExampleReachesPreparation(t *testing.T) {
	service, _, args := agentMediaFixture(t)
	run, state := agentMediaRun(t, service, args, "request_approval")
	call := agentMediaCall(args)
	var invalid map[string]any
	if err := json.Unmarshal([]byte(call.Function.Arguments), &invalid); err != nil {
		t.Fatal(err)
	}
	invalid["nodeIds"] = args.ReferenceNodeIDs
	call = cloudAgentStoryboardCall(t, agenttool.GenerateMedia, "media-repair", invalid)
	_, _, err := service.prepareCloudAgentMedia(run, &state, call)
	if err == nil {
		t.Fatal("unknown field was accepted")
	}
	cloudAgentToolResult(run.ID, &state, call, nil, err)
	var result struct{ ExampleArguments, Parameters map[string]any }
	latest := state.Canonical.Messages[len(state.Canonical.Messages)-1]
	if err := json.Unmarshal([]byte(stringValue(latest["content"])), &result); err != nil {
		t.Fatal(err)
	}
	example := result.ExampleArguments
	refs, ok := example["referenceNodeIds"].([]any)
	if result.Parameters == nil || example["mode"] != args.Mode || example["channelId"] == nil || example["channelModelKey"] == nil || example["logicalModelId"] != nil || !ok || len(refs) == 0 {
		t.Fatalf("missing channel-based media correction: %v", result)
	}
	example["channelId"], example["channelModelKey"] = args.ChannelID, args.ChannelModelKey
	example["referenceNodeIds"] = args.ReferenceNodeIDs
	request, _, err := service.prepareCloudAgentMedia(run, &state, cloudAgentStoryboardCall(t, agenttool.GenerateMedia, "media-retry", example))
	if err != nil || request.Type != "canvas_video" {
		t.Fatalf("media example failed to prepare the video draft: %s, %v", request.Type, err)
	}
}

func TestCloudAgentVideoDurationFeedbackSurvivesBatchWrap(t *testing.T) {
	profile := &VideoCapabilityConfig{Operations: []string{"text_to_video"}, Duration: VideoDurationConfig{Selection: "enum", Values: []int{5, 10}}}
	input := canvasGenerationInput{}
	input.Config.VideoSeconds = "7"
	err := cloudAgentMediaBatchItemAdmissionError(2, cloudAgentWrapMediaAdmissionError(validateVideoTask(profile, input)))
	var field *cloudAgentFieldArgumentError
	if !errors.As(err, &field) || field.Field != "items[2].durationSeconds" {
		t.Fatalf("lost batch field: %v", err)
	}
	allowed, _ := json.Marshal(field.AllowedValues)
	if string(allowed) != "[5,10]" {
		t.Fatalf("allowed values: %s", allowed)
	}
}
