package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCloudAgentStoryboardStatePreciseBudgetNeverNegative(t *testing.T) {
	storyboard := map[string]any{
		"rows": []any{
			map[string]any{
				"id":                    "row-1",
				"shotNumber":            float64(1),
				"plotDescription":       strings.Repeat("剧", 16001),
				"imageGenerationPrompt": strings.Repeat("图", 8000),
				"dialogue":              "x",
				"motion":                "推镜头",
			},
		},
	}
	state := cloudAgentStoryboardState(storyboard, 0, true)
	rows := state["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	row := rows[0].(map[string]any)
	total := 0
	for key, value := range row {
		if text, ok := value.(string); ok && key != "id" {
			total += len([]rune(text))
		}
	}
	if total > 24003 {
		t.Fatalf("string budget exceeded: %d", total)
	}
}

func TestCloudAgentPrevisKeyframeIDsStayUniqueAfterRemoval(t *testing.T) {
	item := map[string]any{"id": "obj1"}
	for _, tm := range []float64{1, 2, 3} {
		if err := cloudAgentPrevisUpsertKeyframe(item, cloudAgentPrevisPatchOperation{Time: &tm}, 60); err != nil {
			t.Fatal(err)
		}
	}
	removedID := stringValue(creationMaps(item["keyframes"])[0]["id"])
	if err := cloudAgentPrevisRemoveKeyframe(item, cloudAgentPrevisPatchOperation{KeyframeID: &removedID}); err != nil {
		t.Fatal(err)
	}
	tm := 4.0
	if err := cloudAgentPrevisUpsertKeyframe(item, cloudAgentPrevisPatchOperation{Time: &tm}, 60); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, kf := range creationMaps(item["keyframes"]) {
		id := stringValue(kf["id"])
		if seen[id] {
			t.Fatalf("duplicate keyframe id after remove+add: %s", id)
		}
		seen[id] = true
	}
}

func TestCloudAgentPrevisValidateSceneRejectsDuplicateKeyframeIDs(t *testing.T) {
	s, canvas := previsMutationFixture(t)
	policy, err := s.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	beforeDoc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	createCall := previsMutationCall(t, "previs-create-dup", "previs_scene_create", map[string]any{
		"canvasSnapshotHash": cloudAgentCanvasHash(beforeDoc),
		"sceneId":            "scene-1",
		"title":              "关键帧校验",
		"templateId":         "dialogue",
	})
	okRecorder := func(repo *repository.Repository, input cloudAgentMutationInput) error { return nil }
	if _, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, createCall, policy, okRecorder); err != nil {
		t.Fatal(err)
	}
	stored, err := s.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(stored.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	orig, ok := findPrevisScene(creationMaps(doc["previsScenes"]), "scene-1")
	if !ok {
		t.Fatal("scene missing")
	}
	base, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	transform := func() map[string]any {
		return map[string]any{"position": []any{0.0, 0.0, 0.0}, "rotation": []any{0.0, 0.0, 0.0}, "scale": []any{1.0, 1.0, 1.0}}
	}
	for _, target := range []string{"objects", "cameras"} {
		var scene map[string]any
		if err := json.Unmarshal(base, &scene); err != nil {
			t.Fatal(err)
		}
		items := creationMaps(scene[target])
		if len(items) == 0 {
			t.Fatalf("template scene has no %s", target)
		}
		items[0]["keyframes"] = []any{
			map[string]any{"id": "kf-dup", "time": 1.0, "transform": transform()},
			map[string]any{"id": "kf-dup", "time": 2.0, "transform": transform()},
		}
		err := cloudAgentPrevisValidateScene(scene)
		if err == nil || !strings.Contains(err.Error(), "关键帧 ID 重复") {
			t.Fatalf("expected duplicate keyframe id error in %s, got %v", target, err)
		}
	}
}

func TestCloudAgentPrevisUpsertByIDWinsOverTimeMatch(t *testing.T) {
	item := map[string]any{
		"id": "obj1",
		"keyframes": []map[string]any{
			{"id": "k1", "time": 1.0},
			{"id": "k2", "time": 2.0},
		},
	}
	kfID := "k2"
	tm := 1.0
	err := cloudAgentPrevisUpsertKeyframe(item, cloudAgentPrevisPatchOperation{KeyframeID: &kfID, Time: &tm}, 60)
	kfs := creationMaps(item["keyframes"])
	ids := map[string]int{}
	for _, kf := range kfs {
		ids[stringValue(kf["id"])]++
	}
	if err == nil && (len(ids) != 2 || ids["k1"] != 1 || ids["k2"] != 1) {
		t.Fatalf("keyframe IDs corrupted: %+v (err=%v)", kfs, err)
	}
}

func TestCloudAgentPrevisActorMotionAddAfterRemove(t *testing.T) {
	obj := map[string]any{"id": "actor1", "kind": "actor"}
	add := func() error {
		tm := 0.0
		return cloudAgentPrevisApplyActorMotion(obj, cloudAgentPrevisPatchOperation{Type: "actor_motion_add", Motion: "walk", Time: &tm}, 60)
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	firstID := stringValue(creationMaps(obj["motions"])[0]["id"])
	if err := cloudAgentPrevisApplyActorMotion(obj, cloudAgentPrevisPatchOperation{Type: "actor_motion_remove", KeyframeID: &firstID}, 60); err != nil {
		t.Fatal(err)
	}
	if err := add(); err != nil {
		t.Fatalf("adding motion after removal should succeed with fresh id: %v", err)
	}
}

func TestCloudAgentPrevisRecorderFailureRollsBackCanvas(t *testing.T) {
	s, canvas := previsMutationFixture(t)
	policy, err := s.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	beforeDoc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	createCall := previsMutationCall(t, "previs-create-1", "previs_scene_create", map[string]any{
		"canvasSnapshotHash": cloudAgentCanvasHash(beforeDoc),
		"sceneId":            "scene-1",
		"title":              "客厅对白",
		"templateId":         "dialogue",
	})
	okRecorder := func(repo *repository.Repository, input cloudAgentMutationInput) error { return nil }
	if _, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, createCall, policy, okRecorder); err != nil {
		t.Fatal(err)
	}
	afterCreate, err := s.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforePayload, beforeRevision := afterCreate.PayloadJSON, afterCreate.Revision

	patchCall := previsMutationCall(t, "previs-patch-1", "previs_apply_patch", map[string]any{
		"snapshotHash": afterCreateHash(t, afterCreate.PayloadJSON),
		"sceneId":      "scene-1",
		"operations": []map[string]any{{
			"type": "object_add", "id": "actor-1", "kind": "actor", "primitive": "character",
			"name": "演员甲", "position": []float64{0, 0, 0}, "color": "#f1f3f5",
		}},
	})
	failRecorder := func(repo *repository.Repository, input cloudAgentMutationInput) error {
		return errors.New("injected mutation record failure")
	}
	if _, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, patchCall, policy, failRecorder); err == nil {
		t.Fatal("expected recorder error")
	}
	stored, err := s.repo.CanvasProjectForUser("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PayloadJSON != beforePayload || stored.Revision != beforeRevision {
		t.Fatalf("canvas changed despite recorder failure: rev %d -> %d", beforeRevision, stored.Revision)
	}
}

func afterCreateHash(t *testing.T, payload string) string {
	t.Helper()
	doc, err := creationDocument(payload)
	if err != nil {
		t.Fatal(err)
	}
	scene, ok := findPrevisScene(creationMaps(doc["previsScenes"]), "scene-1")
	if !ok {
		t.Fatal("scene missing")
	}
	return creationHash(scene)
}

// D5（维护者定义）：auto 模式下只含新增的修改直接生效；改写或删除已有记忆必须先确认。
func TestMemoryUpdateAutoModeAppliesAddsButStagesRewritesAndRemovals(t *testing.T) {
	s, _, _, _ := creationTestService(t)
	doc, err := s.AgentMemoryDocument("user")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Mode != model.AgentMemoryDocumentModeAuto {
		t.Fatalf("expected default auto mode, got %s", doc.Mode)
	}
	added, _, err := s.agentMemoryAgentWrite("user", "run-1", "call-add", []agentMemoryOperation{{Action: "add", Section: "user", Text: "偏好暖色调"}}, "测试")
	if err != nil || added.Status != agentMemoryOutcomeApplied {
		t.Fatalf("auto mode add must apply immediately: %+v err=%v", added, err)
	}
	view, err := s.AgentMemoryDocument("user")
	if err != nil || len(view.Entries) != 1 || view.PendingCount != 0 {
		t.Fatalf("added entry must be persisted: %+v err=%v", view, err)
	}
	entryID := view.Entries[0].ID

	for _, tc := range []struct {
		name string
		ops  []agentMemoryOperation
	}{
		{"replace", []agentMemoryOperation{{Action: "replace", ID: entryID, Text: "偏好冷色调"}}},
		{"remove", []agentMemoryOperation{{Action: "remove", ID: entryID}}},
		{"mixed add and replace", []agentMemoryOperation{{Action: "add", Section: "notes", Text: "竖版 9:16"}, {Action: "replace", ID: entryID, Text: "偏好冷色调"}}},
	} {
		outcome, _, err := s.agentMemoryAgentWrite("user", "run-1", "call-"+tc.name, tc.ops, "测试")
		if err != nil || outcome.Status != agentMemoryOutcomePending {
			t.Fatalf("%s: auto mode must stage the change for confirmation: %+v err=%v", tc.name, outcome, err)
		}
		view, err := s.AgentMemoryDocument("user")
		if err != nil || len(view.Entries) != 1 || view.Entries[0].Text != "偏好暖色调" {
			t.Fatalf("%s: existing entry must stay unchanged before approval: %+v err=%v", tc.name, view, err)
		}
		if _, err := s.DecideAgentMemoryRevision("user", outcome.RevisionID, AgentMemoryDocDecisionRequest{Decision: "reject"}); err != nil {
			t.Fatalf("%s: reject pending revision: %v", tc.name, err)
		}
	}
}

func TestMemoryUpdateReviewModeStagesAdds(t *testing.T) {
	s, _, _, _ := creationTestService(t)
	if _, err := s.UpdateAgentMemoryDocumentSettings("user", AgentMemoryDocSettingsRequest{Mode: "review"}); err != nil {
		t.Fatal(err)
	}
	outcome, _, err := s.agentMemoryAgentWrite("user", "run-1", "call-1", []agentMemoryOperation{{Action: "add", Section: "user", Text: "偏好暖色调"}}, "测试")
	if err != nil || outcome.Status != agentMemoryOutcomePending {
		t.Fatalf("review mode add must be pending: %+v err=%v", outcome, err)
	}
	view, err := s.AgentMemoryDocument("user")
	if err != nil || len(view.Entries) != 0 || view.PendingCount != 1 {
		t.Fatalf("entry must not be persisted before approval: %+v err=%v", view, err)
	}
}

func TestMemoryWriteIdempotencyIsScopedToRun(t *testing.T) {
	s, _, _, _ := creationTestService(t)
	first, _, err := s.agentMemoryAgentWrite("user", "run-1", "same-call", []agentMemoryOperation{{Action: "add", Section: "user", Text: "第一条"}}, "测试")
	if err != nil || first.Status != agentMemoryOutcomeApplied {
		t.Fatalf("first write: %+v err=%v", first, err)
	}
	replay, _, err := s.agentMemoryAgentWrite("user", "run-1", "same-call", []agentMemoryOperation{{Action: "add", Section: "user", Text: "第一条"}}, "测试")
	if err != nil || replay.RevisionID != first.RevisionID {
		t.Fatalf("same-run replay should return the existing revision: %+v err=%v", replay, err)
	}
	second, _, err := s.agentMemoryAgentWrite("user", "run-2", "same-call", []agentMemoryOperation{{Action: "add", Section: "user", Text: "第二条"}}, "测试")
	if err != nil || second.Status != agentMemoryOutcomeApplied || second.RevisionID == first.RevisionID {
		t.Fatalf("same callID in a later run must be a new write: %+v err=%v", second, err)
	}
	view, err := s.AgentMemoryDocument("user")
	if err != nil || len(view.Entries) != 2 {
		t.Fatalf("both runs should persist their adds: %+v err=%v", view, err)
	}
}
