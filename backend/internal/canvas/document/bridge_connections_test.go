package document

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProjectBridgeConnectionsPreservesUnrelatedData(t *testing.T) {
	raw := json.RawMessage(`[
		{"id":"old","source":" img ","target":"prompt","custom":{"from":"unchanged","seq":9007199254740993}},
		{"id":"current","fromNodeId":"img","toNodeId":"prompt","toHandleId":"row:2","relation":"batch-input"},
		{"id":"partial","from":"img"}]`)
	projected, err := ProjectBridgeConnections(raw)
	if err != nil {
		t.Fatal(err)
	}
	var edges []map[string]json.RawMessage
	if err := json.Unmarshal(projected, &edges); err != nil || len(edges) != 3 {
		t.Fatalf("invalid projection: %s %v", projected, err)
	}
	if stringField(edges[0]["fromNodeId"]) != "img" || stringField(edges[0]["toNodeId"]) != "prompt" {
		t.Fatalf("incorrect endpoints: %s", projected)
	}
	var custom struct {
		From string
		Seq  int64
	}
	if err := json.Unmarshal(edges[0]["custom"], &custom); err != nil || custom.From != "unchanged" || custom.Seq != 9007199254740993 {
		t.Fatalf("nested fields changed: %s", projected)
	}
	if stringField(edges[1]["toHandleId"]) != "row:2" || stringField(edges[1]["relation"]) != "batch-input" {
		t.Fatalf("lost distinct handle: %s", projected)
	}
	if stringField(edges[2]["from"]) != "img" || edges[2]["toNodeId"] != nil {
		t.Fatalf("incomplete link rewritten: %s", projected)
	}
	again, err := ProjectBridgeConnections(projected)
	if err != nil || !bytes.Equal(projected, again) {
		t.Fatalf("projection was not stable: %s %v", again, err)
	}
}
