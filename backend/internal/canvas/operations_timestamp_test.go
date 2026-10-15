package canvas

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const timestampedCanvasPayload = `{"id":"canvas","title":"Timestamp regression","nodes":[{"id":"node","type":"image","title":"Original","position":{"x":0,"y":0},"updatedAt":"2026-10-15T01:00:00.000Z","metadata":{}}],"connections":[]}`

func timestampedCanvasDocument(t *testing.T) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal([]byte(timestampedCanvasPayload), &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func timestampedCanvasNode(document map[string]any) map[string]any {
	return document["nodes"].([]any)[0].(map[string]any)
}

func TestApplyCanvasOperationsMergesTimestampedDisjointEditsAndReplays(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	if err := svc.repo.Create(&model.CanvasProject{
		ID: "canvas", UserID: "user", Title: "Timestamp regression", PayloadJSON: timestampedCanvasPayload,
	}); err != nil {
		t.Fatal(err)
	}
	base := timestampedCanvasDocument(t)
	firstWriter := timestampedCanvasDocument(t)
	timestampedCanvasNode(firstWriter)["title"] = "First writer"
	timestampedCanvasNode(firstWriter)["updatedAt"] = "2026-10-15T01:00:02.000Z"
	if _, err := svc.ApplyUserCanvasOperations("user", "canvas", CanvasOperationsRequest{
		MutationID: "timestamp-title", Operations: DiffCanvasDocuments(base, firstWriter),
	}); err != nil {
		t.Fatal(err)
	}

	lateWriter := timestampedCanvasDocument(t)
	timestampedCanvasNode(lateWriter)["position"].(map[string]any)["x"] = float64(64)
	timestampedCanvasNode(lateWriter)["updatedAt"] = "2026-10-15T01:00:01.000Z"
	request := CanvasOperationsRequest{
		MutationID: "timestamp-position", Operations: DiffCanvasDocuments(base, lateWriter),
	}
	if len(request.Operations) != 1 || len(request.Operations[0].Before["updatedAt"]) == 0 {
		t.Fatal("regression request must include the original timestamp precondition")
	}
	originalDigest := CanvasOperationsDigest(request)
	first, err := svc.ApplyUserCanvasOperations("user", "canvas", request)
	if err != nil {
		t.Fatalf("disjoint edits with a stale timestamp must merge: %v", err)
	}
	replay, err := svc.ApplyUserCanvasOperations("user", "canvas", request)
	if err != nil {
		t.Fatalf("original pending request must replay: %v", err)
	}
	if replay.Revision != first.Revision {
		t.Fatalf("replay incremented revision: first=%d replay=%d", first.Revision, replay.Revision)
	}
	if CanvasOperationsDigest(request) != originalDigest {
		t.Fatal("applying the request changed its digest")
	}
	receipt, err := svc.repo.CanvasMutationReceiptForUser("user", "canvas", request.MutationID)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.PayloadDigest != originalDigest || receipt.Revision != first.Revision {
		t.Fatalf("receipt no longer represents the original request: %#v", receipt)
	}
	stored, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(stored.PayloadJSON), &document); err != nil {
		t.Fatal(err)
	}
	node := timestampedCanvasNode(document)
	if node["title"] != "First writer" || node["position"].(map[string]any)["x"] != float64(64) {
		t.Fatalf("merge lost a disjoint edit: %#v", node)
	}
	if node["updatedAt"] != "2026-10-15T01:00:02.000Z" {
		t.Fatalf("late request moved the timestamp backwards: %#v", node["updatedAt"])
	}

	request.Operations[0].Patch["updatedAt"] = jsonRawValue("2026-10-15T01:00:03.000Z")
	_, err = svc.ApplyUserCanvasOperations("user", "canvas", request)
	var appError *kernel.AppError
	if !errors.As(err, &appError) || appError.Status != http.StatusConflict || appError.Reason != "canvas_mutation_id_reused" {
		t.Fatalf("changed timestamp must still change the request identity: %v", err)
	}
}

func TestApplyCanvasOperationsTimestampDoesNotWeakenContentConflict(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	if err := svc.repo.Create(&model.CanvasProject{
		ID: "canvas", UserID: "user", Title: "Timestamp regression", PayloadJSON: timestampedCanvasPayload,
	}); err != nil {
		t.Fatal(err)
	}
	base := timestampedCanvasDocument(t)
	firstWriter := timestampedCanvasDocument(t)
	timestampedCanvasNode(firstWriter)["title"] = "First writer"
	timestampedCanvasNode(firstWriter)["updatedAt"] = "2026-10-15T01:00:02.000Z"
	if _, err := svc.ApplyUserCanvasOperations("user", "canvas", CanvasOperationsRequest{
		MutationID: "timestamp-first-content", Operations: DiffCanvasDocuments(base, firstWriter),
	}); err != nil {
		t.Fatal(err)
	}
	beforeConflict, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	lateWriter := timestampedCanvasDocument(t)
	timestampedCanvasNode(lateWriter)["title"] = "Conflicting writer"
	timestampedCanvasNode(lateWriter)["updatedAt"] = "2026-10-15T01:00:03.000Z"
	request := CanvasOperationsRequest{
		MutationID: "timestamp-content-conflict",
		Operations: append([]CanvasOperation{{
			Type: "patch_node", ID: "node",
			Patch:  map[string]json.RawMessage{"position.x": jsonRawValue(64)},
			Before: map[string]json.RawMessage{"position.x": jsonRawValue(0)},
		}}, DiffCanvasDocuments(base, lateWriter)...),
	}
	_, err = svc.ApplyUserCanvasOperations("user", "canvas", request)
	var appError *kernel.AppError
	if !errors.As(err, &appError) || appError.Status != http.StatusConflict ||
		appError.Reason != "canvas_field_conflict" || !strings.Contains(appError.Message, `"title"`) {
		t.Fatalf("real content conflict must still be reported: %v", err)
	}
	afterConflict, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	if beforeConflict.PayloadJSON != afterConflict.PayloadJSON || beforeConflict.Revision != afterConflict.Revision {
		t.Fatal("failed batch committed part of the node changes")
	}
	if _, err := svc.repo.CanvasMutationReceiptForUser("user", "canvas", request.MutationID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("failed content mutation left a receipt: %v", err)
	}
}

func TestApplyCanvasOperationsMergesOnlyValidIncreasingNodeTimestamps(t *testing.T) {
	tests := []struct {
		name     string
		actual   any
		incoming any
		want     any
	}{
		{"newer", "2026-10-15T01:00:01.000Z", "2026-10-15T01:00:02.000Z", "2026-10-15T01:00:02.000Z"},
		{"older", "2026-10-15T01:00:02.000Z", "2026-10-15T01:00:01.000Z", "2026-10-15T01:00:02.000Z"},
		{"same instant", "2026-10-15T01:00:02.000Z", "2026-10-15T09:00:02+08:00", "2026-10-15T01:00:02.000Z"},
		{"nanoseconds", "2026-10-15T01:00:02.000000001Z", "2026-10-15T01:00:02.000000002Z", "2026-10-15T01:00:02.000000002Z"},
		{"legacy missing", nil, "2026-10-15T01:00:02.000Z", "2026-10-15T01:00:02.000Z"},
		{"legacy invalid", "legacy", "2026-10-15T01:00:02.000Z", "2026-10-15T01:00:02.000Z"},
		{"null", "2026-10-15T01:00:02.000Z", nil, "2026-10-15T01:00:02.000Z"},
		{"invalid", "2026-10-15T01:00:02.000Z", "not-a-date", "2026-10-15T01:00:02.000Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node := map[string]any{"id": "node", "title": "Original"}
			if tt.actual != nil {
				node["updatedAt"] = tt.actual
			}
			payload := map[string]json.RawMessage{
				"nodes": jsonRawValue([]any{node}), "connections": json.RawMessage(`[]`),
			}
			if err := applyCanvasOperations(payload, []CanvasOperation{{
				Type: "patch_node", ID: "node",
				Patch:  map[string]json.RawMessage{"title": jsonRawValue("New title"), "updatedAt": jsonRawValue(tt.incoming)},
				Before: map[string]json.RawMessage{"title": jsonRawValue("Original"), "updatedAt": jsonRawValue(tt.actual)},
			}}); err != nil {
				t.Fatal(err)
			}
			merged := orderedCanvasObjects(rawJSON(payload["nodes"]))[0]
			if merged["updatedAt"] != tt.want || merged["title"] != "New title" {
				t.Fatalf("merged node = %#v, want timestamp %#v", merged, tt.want)
			}
		})
	}
}

func TestApplyCanvasOperationsTimestampKeepsOtherPreconditionsStrict(t *testing.T) {
	for _, tt := range []struct {
		name   string
		before map[string]json.RawMessage
	}{
		{"timestamp only", map[string]json.RawMessage{"updatedAt": jsonRawValue("2026-10-15T01:00:00.000Z")}},
		{"empty content baseline", map[string]json.RawMessage{"title": nil}},
		{"invalid content baseline", map[string]json.RawMessage{"title": json.RawMessage("invalid")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			payload := map[string]json.RawMessage{
				"nodes": json.RawMessage(`[{"id":"node","title":"Original","updatedAt":"2026-10-15T01:00:01.000Z"}]`),
			}
			err := applyCanvasOperations(payload, []CanvasOperation{{
				Type: "patch_node", ID: "node",
				Patch: map[string]json.RawMessage{"title": jsonRawValue("Unprotected overwrite")}, Before: tt.before,
			}})
			if err == nil {
				t.Fatal("business patch without its own valid baseline was accepted")
			}
		})
	}
	t.Run("nested metadata", func(t *testing.T) {
		payload := map[string]json.RawMessage{
			"nodes": json.RawMessage(`[{"id":"node","metadata":{"updatedAt":"new"}}]`),
		}
		err := applyCanvasOperations(payload, []CanvasOperation{{
			Type: "patch_node", ID: "node",
			Patch:  map[string]json.RawMessage{"metadata.updatedAt": jsonRawValue("replacement")},
			Before: map[string]json.RawMessage{"metadata.updatedAt": jsonRawValue("old")},
		}})
		if !errors.Is(err, ErrCanvasOperationConflict) {
			t.Fatalf("nested metadata timestamp precondition was bypassed: %v", err)
		}
	})
	t.Run("remove node", func(t *testing.T) {
		payload := map[string]json.RawMessage{
			"nodes": json.RawMessage(`[{"id":"node","updatedAt":"2026-10-15T01:00:02.000Z"}]`),
		}
		err := applyCanvasOperations(payload, []CanvasOperation{{
			Type: "remove_node", ID: "node",
			Expected: json.RawMessage(`{"id":"node","updatedAt":"2026-10-15T01:00:01.000Z"}`),
		}})
		if !errors.Is(err, ErrCanvasOperationConflict) {
			t.Fatalf("remove-node object precondition was bypassed: %v", err)
		}
	})
}

func TestApplyCanvasOperationsAllowsExplicitNullNodePreconditions(t *testing.T) {
	tests := []struct {
		name  string
		node  string
		patch json.RawMessage
		old   json.RawMessage
		want  any
	}{
		{"add missing field", `{"id":"node"}`, jsonRawValue("New title"), json.RawMessage("null"), "New title"},
		{"delete existing field", `{"id":"node","title":"Original"}`, json.RawMessage("null"), jsonRawValue("Original"), nil},
		{"delete absent field", `{"id":"node"}`, json.RawMessage("null"), json.RawMessage("null"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := map[string]json.RawMessage{
				"nodes": json.RawMessage("[" + tt.node + "]"),
			}
			if err := applyCanvasOperations(payload, []CanvasOperation{{
				Type: "patch_node", ID: "node",
				Patch: map[string]json.RawMessage{"title": tt.patch}, Before: map[string]json.RawMessage{"title": tt.old},
			}}); err != nil {
				t.Fatal(err)
			}
			if node := orderedCanvasObjects(rawJSON(payload["nodes"]))[0]; node["title"] != tt.want {
				t.Fatalf("node title = %#v, want %#v", node["title"], tt.want)
			}
		})
	}
}
