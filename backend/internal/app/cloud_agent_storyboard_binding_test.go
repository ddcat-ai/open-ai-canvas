package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func storyboardBindingsFixture(t *testing.T) (*Service, *model.CanvasProject, map[string]any) {
	t.Helper()
	service, canvas := cloudAgentStoryboardFixture(t)
	initial := canvas.PayloadJSON
	doc := storyboardHandleGuidanceDocument(t)
	doc["nodes"] = append(creationMaps(doc["nodes"]), map[string]any{"id": "clip", "type": "video", "title": "尾声视频"}, map[string]any{"id": "narration", "type": "text"})
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	canvas.PayloadJSON = string(raw)
	if err := saveCreationCanvasWithHistory(service.repo, canvas, initial); err != nil {
		t.Fatal(err)
	}
	canvas, err = service.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc, err = creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: canvas.ID}}
	value, err := cloudAgentReadTool(service.repo, "user", state, cloudAgentStoryboardCall(t, "canvas_read_storyboard", "read", map[string]any{"nodeId": "script", "offset": 1}))
	if err != nil {
		t.Fatal(err)
	}
	view := value.(map[string]any)
	rows := creationMaps(view["storyboard"].(map[string]any)["rows"])
	if len(rows) != 1 || rows[0]["rowId"] != "r2" || view["nodeSnapshotHash"] != cloudAgentNodeHash(doc, "script") || view["snapshotHash"] != view["nodeSnapshotHash"] || view["canvasSnapshotHash"] != cloudAgentCanvasHash(doc) {
		t.Fatalf("directional read lost its row or snapshot scopes: %#v", view)
	}
	return service, canvas, view
}

func TestCloudAgentStoryboardBindingsAreScopedAndAtomic(t *testing.T) {
	service, canvas, view := storyboardBindingsFixture(t)
	policy, err := service.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	bind := func(userID, action string, hash any, rowID string, linkedIDs ...string) (map[string]any, error) {
		call := cloudAgentStoryboardCall(t, "canvas_edit_storyboard", action, map[string]any{"nodeId": "script", "snapshotHash": hash, "rowId": rowID, "action": action, "linkedNodeIds": linkedIDs})
		value, err := applyCloudAgentStoryboardMutation(service.repo, userID, canvas.ID, call, policy)
		if err != nil {
			return nil, err
		}
		return value.(map[string]any), nil
	}
	if _, err := bind("another-user", "bind_assets", view["canvasSnapshotHash"], "r2", "asset"); err == nil {
		t.Fatal("another account accessed the canvas")
	}
	for _, test := range []struct {
		action string
		hash   any
		row    string
		nodes  []string
		issue  string
	}{
		{"bind_assets", view["nodeSnapshotHash"], "r2", []string{"asset"}, "stale_snapshot"},
		{"bind_assets", view["canvasSnapshotHash"], "r2", []string{"asset", "absent"}, "not_found"},
		{"bind_assets", view["canvasSnapshotHash"], "r2", []string{"narration"}, "invalid_value"},
		{"bind_outputs", view["canvasSnapshotHash"], "r1", []string{"clip", "asset"}, "output_exists"},
		{"bind_outputs", view["canvasSnapshotHash"], "r2", []string{"narration"}, "invalid_value"},
		{"bind_outputs", view["canvasSnapshotHash"], "2", []string{"clip"}, "not_found"},
	} {
		_, err := bind("user", test.action, test.hash, test.row, test.nodes...)
		var fieldError *cloudAgentFieldArgumentError
		if !errors.As(err, &fieldError) || fieldError.Issue != test.issue {
			t.Fatalf("%s %v: expected %s, got %v", test.action, test.nodes, test.issue, err)
		}
	}
	before, err := service.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil || before.PayloadJSON != canvas.PayloadJSON {
		t.Fatalf("rejected batch partially changed the canvas: %v", err)
	}
	assets, err := bind("user", "bind_assets", view["canvasSnapshotHash"], "r2", "asset", "clip")
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := service.repo.CanvasProjectForUser("user", canvas.ID)
	bound, _ := creationDocument(stored.PayloadJSON)
	_, _, rows, err := storyboardNodeFromDocument(bound, "script")
	bindings := creationMaps(rows[1]["assetBindings"])
	if err != nil || len(bindings) != 2 || bindings[0]["role"] != "environment" || bindings[1]["role"] != "motion" || len(creationMaps(bound["connections"])) != 5 || rows[0]["imageNodeId"] != "output" {
		t.Fatalf("failed to reconcile existing and new per-row edges: %#v", bound)
	}
	if _, err := bind("user", "bind_assets", view["canvasSnapshotHash"], "r2", "asset", "clip"); err == nil {
		t.Fatal("accepted a stale binding snapshot")
	}
	if _, err := bind("user", "bind_assets", assets["canvasSnapshotHash"], "r2", "asset", "clip"); err != nil {
		t.Fatal(err)
	}
	repeated, _ := service.repo.CanvasProjectForUser("user", canvas.ID)
	if repeated.Revision != stored.Revision || repeated.PayloadJSON != stored.PayloadJSON {
		t.Fatal("replaying identical bindings wrote a new canvas revision")
	}
}

func TestCloudAgentStoryboardLockedEditRejectsUpdatesAndBindings(t *testing.T) {
	service, canvas, _ := storyboardBindingsFixture(t)
	initial := canvas.PayloadJSON
	doc, err := creationDocument(initial)
	if err != nil {
		t.Fatal(err)
	}
	node, _, _, err := storyboardNodeFromDocument(doc, "script")
	if err != nil {
		t.Fatal(err)
	}
	node["metadata"].(map[string]any)["locked"] = true
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	canvas.PayloadJSON = string(raw)
	if err := saveCreationCanvasWithHistory(service.repo, canvas, initial); err != nil {
		t.Fatal(err)
	}
	locked, err := service.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: canvas.ID}}
	value, err := cloudAgentReadTool(service.repo, "user", state, cloudAgentStoryboardCall(t, "canvas_read_storyboard", "read", map[string]any{"nodeId": "script", "offset": 1}))
	if err != nil {
		t.Fatal(err)
	}
	view := value.(map[string]any)
	policy, err := service.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		{"nodeId": "script", "rowId": "r2", "action": "update", "snapshotHash": view["nodeSnapshotHash"], "patch": map[string]any{"continueFromPrevious": true}},
		{"nodeId": "script", "rowId": "r2", "action": "bind_assets", "snapshotHash": view["canvasSnapshotHash"], "linkedNodeIds": []string{"clip"}},
	} {
		call := cloudAgentStoryboardCall(t, "canvas_edit_storyboard", stringValue(args["action"]), args)
		_, err := applyCloudAgentStoryboardMutation(service.repo, "user", canvas.ID, call, policy)
		var fieldError *cloudAgentFieldArgumentError
		if !errors.As(err, &fieldError) || fieldError.Field != "nodeId" || fieldError.Issue != "target_locked" {
			t.Fatalf("%s did not report the locked storyboard: %v", args["action"], err)
		}
	}
	stored, err := service.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Revision != locked.Revision || stored.PayloadJSON != locked.PayloadJSON {
		t.Fatal("rejected edits modified the locked storyboard")
	}
}

func TestCloudAgentStoryboardOutputBindingApprovalAndUndo(t *testing.T) {
	service, canvas, view := storyboardBindingsFixture(t)
	req := agentTestRequest()
	req.PermissionMode = "request_approval"
	started, err := service.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	call := cloudAgentStoryboardCall(t, "canvas_edit_storyboard", "bind-output", map[string]any{"nodeId": "script", "snapshotHash": view["canvasSnapshotHash"], "rowId": "r2", "action": "bind_outputs", "linkedNodeIds": []string{"output", "clip"}})
	run, err := service.repo.CloudAgent("user", started.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	state.ActiveTaskID, state.Calls, state.CallIndex = "", []cloudAgentCall{call}, 0
	if err := service.repo.MutateCloudAgent("user", run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, &state)
	}); err != nil {
		t.Fatal(err)
	}
	run, _ = service.repo.CloudAgent("user", run.ID)
	if err := service.advanceCloudAgentTool(run, &state); err != nil {
		t.Fatal(err)
	}
	waiting, err := service.CloudAgentRun("user", started.ID)
	if err != nil || waiting.Status != "waiting_approval" || waiting.Approval == nil || !strings.Contains(waiting.Approval.Preview.Description, "尾声视频") || waiting.Approval.Preview.Items[0].Operation != "bind_outputs" {
		t.Fatalf("binding approval did not identify its targets: %+v, %v", waiting, err)
	}
	stored, _ := service.repo.CanvasProjectForUser("user", canvas.ID)
	if stored.PayloadJSON != canvas.PayloadJSON {
		t.Fatal("binding changed the canvas while awaiting approval")
	}
	if err := service.DecideCloudAgentApproval("user", run.ID, waiting.Approval.ID, "approve", "确认绑定"); err != nil {
		t.Fatal(err)
	}
	if err := service.advanceCloudAgentByID("user", run.ID); err != nil {
		t.Fatal(err)
	}
	stored, _ = service.repo.CanvasProjectForUser("user", canvas.ID)
	doc, _ := creationDocument(stored.PayloadJSON)
	_, _, rows, err := storyboardNodeFromDocument(doc, "script")
	if err != nil || rows[1]["imageNodeId"] != "output" || rows[1]["videoNodeId"] != "clip" || len(creationMaps(doc["connections"])) != 6 {
		t.Fatalf("approved output bindings missing: %v, %#v", err, doc)
	}
	if _, err := service.UndoCloudAgentCanvas("user", run.ID, call.ID, cloudAgentCanvasHash(doc), "撤销本次绑定"); err != nil {
		t.Fatal(err)
	}
	restored, _ := service.repo.CanvasProjectForUser("user", canvas.ID)
	restoredDoc, err := creationDocument(restored.PayloadJSON)
	if err != nil || cloudAgentCanvasHash(restoredDoc) != view["canvasSnapshotHash"] {
		t.Fatal("undo did not restore both row metadata and graph edges")
	}
}

func TestCloudAgentStoryboardEditContinuityUsesAdjacentRowID(t *testing.T) {
	service, canvas, view := storyboardBindingsFixture(t)
	policy, err := service.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	hash := view["nodeSnapshotHash"]
	edit := func(action, rowID string, patch map[string]any) ([]map[string]any, error) {
		args := map[string]any{"nodeId": "script", "snapshotHash": hash, "action": action, "rowId": rowID}
		if patch != nil {
			args["patch"] = patch
		}
		result, err := applyCloudAgentStoryboardMutation(service.repo, "user", canvas.ID, cloudAgentStoryboardCall(t, "canvas_edit_storyboard", action, args), policy)
		if err != nil {
			return nil, err
		}
		hash = result.(map[string]any)["nodeSnapshotHash"]
		stored, err := service.repo.CanvasProjectForUser("user", canvas.ID)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := creationDocument(stored.PayloadJSON)
		if err != nil {
			t.Fatal(err)
		}
		_, _, rows, err := storyboardNodeFromDocument(doc, "script")
		return rows, err
	}
	if _, err := edit("update", "r1", map[string]any{"continueFromPrevious": true}); err == nil {
		t.Fatal("first shot accepted a predecessor")
	}
	if _, err := edit("update", "r2", map[string]any{"continueFromPrevious": "true"}); err == nil {
		t.Fatal("non-boolean continuity flag accepted")
	}
	rows, err := edit("update", "r2", map[string]any{"continueFromPrevious": true})
	if err != nil || rows[1]["continuityFromRowId"] != "r1" || rows[1]["continueFromPrevious"] != nil {
		t.Fatalf("failed to resolve the stable predecessor: %v %#v", err, rows)
	}
	rows, err = edit("update", "r2", map[string]any{"continueFromPrevious": false})
	if err != nil || rows[1]["continuityFromRowId"] != nil {
		t.Fatalf("failed to disconnect the predecessor: %v %#v", err, rows)
	}
	rows, err = edit("append", "", map[string]any{"durationSeconds": 4, "plotDescription": "抬头", "continueFromPrevious": true})
	if err != nil || len(rows) != 3 || rows[2]["continuityFromRowId"] != "r2" || rows[2]["continueFromPrevious"] != nil {
		t.Fatalf("appended shot lost its predecessor: %v %#v", err, rows)
	}
	rows, err = edit("remove", "r2", nil)
	if err != nil || len(rows) != 2 || rows[1]["continuityFromRowId"] != nil {
		t.Fatalf("removed predecessor left a stale continuity link: %v %#v", err, rows)
	}
}
