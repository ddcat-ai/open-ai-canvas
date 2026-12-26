package canvas

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustCanvasRaw(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func canvasOperationTestPayload(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	return map[string]json.RawMessage{
		"nodes": mustCanvasRaw(t, []map[string]any{
			{"id": "n1", "title": "一"},
			{"id": "n2", "title": "二"},
			{"id": "n3", "title": "三"},
		}),
		"connections": mustCanvasRaw(t, []map[string]any{
			{"id": "c1", "fromNodeId": "n1", "toNodeId": "n2"},
			{"id": "c2", "fromNodeId": "n2", "toNodeId": "n3"},
		}),
	}
}

func TestApplyCanvasOperationsRemoveNodeDropsAttachedConnections(t *testing.T) {
	payload := canvasOperationTestPayload(t)
	err := applyCanvasOperations(payload, []CanvasOperation{{
		Type:     canvasOpRemoveNode,
		ID:       "n1",
		Expected: mustCanvasRaw(t, map[string]any{"id": "n1", "title": "一"}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	var nodes, connections []map[string]any
	if err := json.Unmarshal(payload["nodes"], &nodes); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload["connections"], &connections); err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || canvasString(nodes[0]["id"]) != "n2" || canvasString(nodes[1]["id"]) != "n3" {
		t.Fatalf("nodes = %v", nodes)
	}
	if len(connections) != 1 || canvasString(connections[0]["id"]) != "c2" {
		t.Fatalf("connections = %v", connections)
	}
}

func TestApplyCanvasOperationsRejectsUnknownTypeAndInvalidConnections(t *testing.T) {
	cases := []struct {
		name string
		op   CanvasOperation
		want string
	}{
		{"unknown", CanvasOperation{Type: "reorder_nodes"}, "不支持的画布操作"},
		{"create-missing-id", CanvasOperation{Type: canvasOpCreateConnection, Connection: json.RawMessage(`{"fromNodeId":"n1","toNodeId":"n2"}`)}, "连线操作缺少有效连线"},
		{"update-id-mismatch", CanvasOperation{Type: canvasOpUpdateConnection, ID: "c2", Connection: mustCanvasRaw(t, map[string]any{"id": "c1", "fromNodeId": "n1", "toNodeId": "n2"}), Expected: mustCanvasRaw(t, map[string]any{"id": "c1"})}, "连线操作 ID 与对象 ID 不一致"},
		{"update-missing-baseline", CanvasOperation{Type: canvasOpUpdateConnection, ID: "c1", Connection: mustCanvasRaw(t, map[string]any{"id": "c1", "fromNodeId": "n1", "toNodeId": "n2"})}, "连线更新缺少对象基线"},
		{"remove-missing-baseline", CanvasOperation{Type: canvasOpRemoveConnection, ID: "c1"}, "删除连线缺少对象基线"},
		{"remove-missing-id", CanvasOperation{Type: canvasOpRemoveConnection}, "删除连线缺少 ID"},
	}
	for _, tc := range cases {
		payload := canvasOperationTestPayload(t)
		err := applyCanvasOperations(payload, []CanvasOperation{tc.op})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %s", tc.name, err, tc.want)
		}
	}
}

func TestApplyCanvasOperationsRemovesAndUpdatesConnections(t *testing.T) {
	payload := canvasOperationTestPayload(t)
	err := applyCanvasOperations(payload, []CanvasOperation{
		{
			Type:       canvasOpUpdateConnection,
			ID:         "c1",
			Connection: mustCanvasRaw(t, map[string]any{"id": "c1", "fromNodeId": "n1", "toNodeId": "n3", "label": "改"}),
			Expected:   mustCanvasRaw(t, map[string]any{"id": "c1", "fromNodeId": "n1", "toNodeId": "n2"}),
		},
		{
			Type:     canvasOpRemoveConnection,
			ID:       "c2",
			Expected: mustCanvasRaw(t, map[string]any{"id": "c2", "fromNodeId": "n2", "toNodeId": "n3"}),
		},
		{
			Type:     canvasOpRemoveConnection,
			ID:       "missing",
			Expected: mustCanvasRaw(t, map[string]any{"id": "missing"}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var connections []map[string]any
	if err := json.Unmarshal(payload["connections"], &connections); err != nil {
		t.Fatal(err)
	}
	if len(connections) != 1 || canvasString(connections[0]["toNodeId"]) != "n3" || canvasString(connections[0]["label"]) != "改" {
		t.Fatalf("connections = %v", connections)
	}
}

func TestCanvasFieldOperationValue(t *testing.T) {
	raw := json.RawMessage(`"值"`)
	value, err := canvasFieldOperationValue("title", "value", raw)
	if err != nil || string(value) != string(raw) {
		t.Fatalf("value = %s, err = %v", value, err)
	}
	value, err = canvasFieldOperationValue("timeline", "value", nil)
	if err != nil || string(value) != canvasNullLiteral {
		t.Fatalf("optional missing value = %s, err = %v", value, err)
	}
	_, err = canvasFieldOperationValue("title", "value", nil)
	if err == nil || !strings.Contains(err.Error(), "缺少 value") {
		t.Fatalf("required missing value err = %v", err)
	}
	_, err = canvasFieldOperationValue("title", "beforeValue", nil)
	if err == nil || !strings.Contains(err.Error(), "缺少 beforeValue") {
		t.Fatalf("required missing beforeValue err = %v", err)
	}
}

func TestApplyCanvasOperationsSetFieldNullDeletesPayloadKey(t *testing.T) {
	payload := canvasOperationTestPayload(t)
	payload["projectId"] = json.RawMessage(`"p1"`)
	err := applyCanvasOperations(payload, []CanvasOperation{{
		Type:        canvasOpSetField,
		Field:       "projectId",
		BeforeValue: mustCanvasRaw(t, "p1"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := payload["projectId"]; exists {
		t.Fatalf("projectId should be deleted when value is null")
	}
}
