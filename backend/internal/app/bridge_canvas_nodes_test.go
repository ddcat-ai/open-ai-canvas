package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/model"
)

func TestBridgeCanvasNodeWritesAndWebRead(t *testing.T) {
	svc, user := newBridgeTestService(t, true)
	defer svc.Close()
	dev := pairTestBridgeDevice(t, svc, user)
	created, err := svc.BridgeCreateCanvas(dev, BridgeCreateCanvasRequest{Title: "节点同步"})
	if err != nil {
		t.Fatal(err)
	}
	id := stringValue(created["id"])
	op := func(items ...map[string]any) (map[string]any, error) {
		return svc.BridgeMCPApplyCanvasOps(dev, id, BridgeMCPCanvasOpRequest{Ops: items})
	}
	get := func() bridgeCanvasDocument {
		t.Helper()
		raw, err := svc.UserCanvasProject(user, id)
		if err != nil {
			t.Fatal(err)
		}
		var doc bridgeCanvasDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	root := map[string]any{"type": "add_node", "nodeId": "root", "metadata": map[string]any{
		"content": "web text", "custom": true, "richText": map[string]any{"type": "doc"},
	}}
	items := []map[string]any{root}
	for _, name := range []string{"a", "b", "c", "d"} {
		items = append(items, map[string]any{"type": "add_node", "nodeType": "image", "nodeId": name, "afterNodeId": "root", "connectFrom": "root"})
	}
	if _, err := op(items...); err != nil {
		t.Fatal(err)
	}
	doc := get()
	boxes := cloudAgentLayoutNodes(map[string]any{"nodes": doc.Nodes})
	if len(boxes) != 5 || boxes[1].X <= boxes[0].X || boxes[1].Y != boxes[0].Y || len(layout.Overlaps(boxes, 0)) != 0 {
		t.Fatalf("overlapping or misplaced nodes: %+v", boxes)
	}
	list, err := svc.BridgeMCPListCanvases(dev, 1)
	if err != nil || len(list) != 1 || list[0].ConnectionCount != 4 {
		t.Fatalf("MCP list: %v %v", list, err)
	}
	page, err := svc.BridgeListCanvasesWithQuery(dev, 1, 10, "节点同步")
	if err != nil || page["canvases"].([]BridgeMCPCanvasSummary)[0] != list[0] {
		t.Fatalf("CLI list: %v %v", page, err)
	}
	summary, err := svc.BridgeMCPGetCanvas(dev, id)
	if err != nil || summary["nodes"].([]map[string]any)[0]["content"] != "web text" {
		t.Fatalf("web content not visible to bridge: %v %v", summary, err)
	}
	long := "   " + strings.Repeat("文", 9000) + "\n"
	update := func(patch map[string]any) map[string]any {
		return map[string]any{"type": "update_node", "nodeId": "root", "patch": patch}
	}
	result, err := op(update(map[string]any{"content": long, "position": map[string]any{"x": -42.0}}))
	if err != nil {
		t.Fatal(err)
	}
	node := get().Nodes[0]
	meta := node["metadata"].(map[string]any)
	pos := node["position"].(map[string]any)
	if meta["content"] != long || meta["custom"] != true || meta["richText"] != nil || pos["x"] != -42.0 || pos["y"] != boxes[0].Y {
		t.Fatal("web edit lost text, metadata or the unchanged coordinate")
	}
	for label, invalid := range map[string]map[string]any{
		"empty":           update(map[string]any{}),
		"unknown":         update(map[string]any{"other": 1}),
		"malformed":       update(map[string]any{"position": "off"}),
		"axis":            update(map[string]any{"position": map[string]any{"x": "off"}}),
		"non-string":      update(map[string]any{"content": true}),
		"too long":        update(map[string]any{"content": strings.Repeat("字", bridgeTextLimit+1)}),
		"too long prompt": {"type": "add_node", "nodeType": "image", "content": strings.Repeat("字", 32000)},
		"missing":         {"type": "delete_node", "nodeId": "unknown"},
		"blank":           {"type": "delete_node"},
		"duplicate":       root,
		"self":            {"type": "add_node", "nodeId": "x", "connectFrom": "x"},
	} {
		if _, err := op(update(map[string]any{"title": "must roll back"}), invalid); err == nil {
			t.Errorf("accepted %s", label)
		}
	}
	if _, err := svc.BridgeMCPApplyCanvasOps(dev, id, BridgeMCPCanvasOpRequest{ExpectedRevision: -1, Ops: []map[string]any{update(map[string]any{"title": "bad"})}}); err == nil {
		t.Error("negative revision accepted")
	}
	full, err := svc.BridgeGetCanvasWithOptions(dev, id, BridgeGetCanvasOptions{NodeID: "root"})
	if err != nil || full["revision"] != result["revision"] || full["node"].(map[string]any)["content"] != long {
		t.Fatalf("invalid batch changed canvas or content: %v", err)
	}
}

func TestBridgeCanvasMediaBindingsAndRollback(t *testing.T) {
	svc, user := newBridgeTestService(t, true)
	defer svc.Close()
	dev := pairTestBridgeDevice(t, svc, user)
	const id = "media-check"
	for _, kind := range []string{"image", "video", "audio", "foreign"} {
		res := &model.Resource{ID: kind, UserID: user, Kind: kind, MimeType: kind + "/test", Width: 640, Height: 400, Size: 400, Status: model.ResourceStatusReady}
		if kind == "foreign" {
			res.UserID = "admin-bridge"
		}
		if err := svc.repo.CreateResource(res); err != nil {
			t.Fatal(err)
		}
	}
	seed := json.RawMessage(`{"id":"media-check","revision":0,"nodes":[{"id":"old","type":"image","resourceId":"image"},{"id":"prompt","type":"text","content":"web prompt"}],"connections":[{"id":"edge","fromNodeId":"old","toNodeId":"prompt"}]}`)
	if _, err := svc.UpsertUserCanvasProject(user, seed); err != nil {
		t.Fatal(err)
	}
	apply := func(ops ...map[string]any) (map[string]any, error) {
		return svc.BridgeMCPApplyCanvasOps(dev, id, BridgeMCPCanvasOpRequest{Ops: ops})
	}
	add := func(name, kind, res string) map[string]any {
		return map[string]any{"type": "add_node", "nodeId": name, "nodeType": kind, "resourceId": res, "content": "media prompt"}
	}
	link := map[string]any{"type": "connect_nodes", "fromNodeId": "old", "toNodeId": "prompt"}
	for _, res := range []string{"missing", "foreign", "audio"} {
		if _, err := apply(link, add("bad", "video", res)); err == nil {
			t.Fatalf("accepted invalid resource %s", res)
		}
		if assets, err := svc.repo.Assets(user); err != nil || len(assets) != 0 {
			t.Fatalf("partial asset saved: %v %v", assets, err)
		}
	}
	result, err := apply(link, link, add("same", "image", "image"), add("v", "video", "video"), add("a", "audio", "audio"))
	if err != nil || result["applied"] != 4 || result["revision"] != int64(2) {
		t.Fatalf("repair and bind: %v %v", result, err)
	}
	if retry, err := apply(link); err != nil || retry["applied"] != 0 || retry["revision"] != result["revision"] {
		t.Fatalf("retry: %v %v", retry, err)
	}
	if assets, err := svc.repo.Assets(user); err != nil || len(assets) != 3 {
		t.Fatalf("expected one asset per resource: %v %v", len(assets), err)
	}
	if _, err := apply(map[string]any{"type": "update_node", "nodeId": "same", "patch": map[string]any{"content": "new prompt"}}); err != nil {
		t.Fatal(err)
	}
	raw, err := svc.UserCanvasProject(user, id)
	if err != nil {
		t.Fatal(err)
	}
	var doc bridgeCanvasDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Connections) != 1 || len(doc.Nodes) != 5 || doc.Nodes[1]["metadata"].(map[string]any)["content"] != "web prompt" {
		t.Fatalf("broken web document: %s", raw)
	}
	for _, node := range doc.Nodes {
		if node["type"] == "text" {
			continue
		}
		meta := node["metadata"].(map[string]any)
		kind := stringValue(node["type"])
		if meta["storageKey"] != "resource:"+kind || meta["content"] != resourceFileURL(kind) || stringValue(meta["assetId"]) == "" || meta["naturalWidth"] != float64(640) {
			t.Fatalf("missing web binding: %+v", meta)
		}
	}
	read, err := svc.BridgeGetCanvasWithOptions(dev, id, BridgeGetCanvasOptions{NodeID: "same"})
	if err != nil || read["node"].(map[string]any)["resourceId"] != "image" || read["node"].(map[string]any)["content"] != "new prompt" {
		t.Fatalf("media prompt update changed reference: %v %v", read, err)
	}
	if _, err := apply(map[string]any{"type": "add_node", "nodeId": "inferred", "resourceId": "image"}); err != nil {
		t.Fatal(err)
	}
	raw, err = svc.UserCanvasProject(user, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	inferred := bridgeNodeByID(doc.Nodes, "inferred")
	if inferred["type"] != "image" || inferred["metadata"].(map[string]any)["assetId"] != doc.Nodes[0]["metadata"].(map[string]any)["assetId"] {
		t.Fatalf("missing media type or binding when nodeType omitted: %v", inferred)
	}
}
