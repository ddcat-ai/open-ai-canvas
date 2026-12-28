package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/bridge"
	"yingce/backend/internal/model"
)

func pairTestBridgeDevice(t *testing.T, svc *Service, userID string) *model.BridgeDevice {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	authRes, err := svc.CreateBridgeDeviceAuth(BridgeDeviceAuthRequest{
		DeviceInstanceID: "inst-v1-test-" + time.Now().Format("150405.000"),
		DeviceName:       "CLI Workstation",
		Platform:         "darwin",
		Arch:             "arm64",
		ClientVersion:    "2.1.0",
		PublicKey:        pubB64,
		ServerInstance:   "https://yingce.example",
	}, "127.0.0.1", "https://yingce.example")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DecideBridgePairing(userID, authRes.UserCode, "approve", "CLI Workstation"); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Unix()
	sig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridge.PairingExchangeMessage(authRes.DeviceCode, "https://yingce.example", ts)))
	tok, err := svc.ExchangeBridgeDeviceToken(BridgeTokenExchangeRequest{
		DeviceCode: authRes.DeviceCode,
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  sig,
	})
	if err != nil {
		t.Fatal(err)
	}
	dev, err := svc.AuthenticateBridgeDevice(tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	return dev
}

func TestBridgeV1WhoAmIAndWalletBalance(t *testing.T) {
	svc, userID := newBridgeTestService(t, true)
	dev := pairTestBridgeDevice(t, svc, userID)

	whoami, err := svc.GetBridgeDeviceWhoAmI(dev)
	if err != nil {
		t.Fatalf("whoami failed: %v", err)
	}
	if whoami.UserID != userID || whoami.Username != "alice" || whoami.Role != string(model.UserRoleUser) {
		t.Fatalf("unexpected whoami: %#v", whoami)
	}
	if whoami.Wallet == nil {
		t.Fatalf("expected wallet in whoami response")
	}
	if !whoami.Features["localBridge"] {
		t.Fatalf("expected localBridge feature true, got %#v", whoami.Features)
	}

	bal, err := svc.GetBridgeWalletBalance(dev)
	if err != nil {
		t.Fatalf("wallet balance failed: %v", err)
	}
	if bal == nil || bal.BalanceCredits < 0 {
		t.Fatalf("unexpected wallet balance: %#v", bal)
	}
}

func TestBridgeV1CanvasLifecycleAndAutoLayoutOps(t *testing.T) {
	svc, userID := newBridgeTestService(t, true)
	dev := pairTestBridgeDevice(t, svc, userID)

	created, err := svc.BridgeCreateCanvas(dev, BridgeCreateCanvasRequest{
		Title:       "测试分镜画布",
		Description: "CLI 创建的画布",
	})
	if err != nil {
		t.Fatalf("create canvas failed: %v", err)
	}
	canvasID := stringValue(created["id"])
	if canvasID == "" {
		t.Fatalf("expected non-empty canvas id: %#v", created)
	}

	listRes, err := svc.BridgeListCanvasesWithQuery(dev, 1, 10, "分镜")
	if err != nil {
		t.Fatalf("list canvases failed: %v", err)
	}
	items, _ := listRes["canvases"].([]BridgeMCPCanvasSummary)
	if len(items) != 1 || items[0].ID != canvasID {
		t.Fatalf("expected created canvas in search result, got %#v", listRes)
	}

	longContent := strings.Repeat("暴雨夜退婚分镜描述。", 40)
	applied, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{
		ExpectedRevision: 1,
		Ops: []map[string]any{
			{
				"type":     "add_node",
				"nodeId":   "n_script",
				"nodeType": "text",
				"title":    "第1集剧本",
				"content":  longContent,
			},
			{
				"type":        "add_node",
				"nodeId":      "n_shot_1",
				"nodeType":    "image",
				"title":       "镜头01起幅",
				"afterNodeId": "n_script",
				"connectFrom": "n_script",
				"metadata":    map[string]any{"shotNumber": 1},
			},
		},
	})
	if err != nil {
		t.Fatalf("apply canvas ops failed: %v", err)
	}
	if rev, _ := applied["revision"].(int64); rev != 2 {
		t.Fatalf("expected revision 2, got %#v", applied)
	}

	// Summary mode truncates long content.
	summaryRes, err := svc.BridgeGetCanvasWithOptions(dev, canvasID, BridgeGetCanvasOptions{Mode: "summary"})
	if err != nil {
		t.Fatalf("get canvas summary failed: %v", err)
	}
	if connCount, _ := summaryRes["connectionCount"].(int); connCount != 1 {
		t.Fatalf("expected 1 auto-created connection from connectFrom, got %#v", summaryRes)
	}

	// Single node mode returns full untruncated content.
	nodeRes, err := svc.BridgeGetCanvasWithOptions(dev, canvasID, BridgeGetCanvasOptions{NodeID: "n_script"})
	if err != nil {
		t.Fatalf("get single node failed: %v", err)
	}
	nodeObj, _ := nodeRes["node"].(map[string]any)
	if stringValue(nodeObj["content"]) != longContent {
		t.Fatalf("expected full untruncated node content")
	}

	// Full mode returns nodes and connections.
	fullRes, err := svc.BridgeGetCanvasWithOptions(dev, canvasID, BridgeGetCanvasOptions{Mode: "full"})
	if err != nil {
		t.Fatalf("get canvas full failed: %v", err)
	}
	if stringValue(fullRes["mode"]) != "full" {
		t.Fatalf("expected full mode, got %#v", fullRes["mode"])
	}
	fullConns, _ := fullRes["connections"].([]map[string]any)
	if len(fullConns) != 1 {
		t.Fatalf("expected 1 connection, got %#v", fullConns)
	}
	if stringValue(fullConns[0]["fromNodeId"]) != "n_script" || stringValue(fullConns[0]["toNodeId"]) != "n_shot_1" {
		t.Fatalf("expected canonical connection fields fromNodeId/toNodeId, got %#v", fullConns[0])
	}
	if _, legacy := fullConns[0]["from"]; legacy {
		t.Fatalf("connection must not keep legacy from/to fields: %#v", fullConns[0])
	}

	// connect_nodes 写入标准端点字段并去重，删除节点时同步清理关联连线。
	if _, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{
		ExpectedRevision: 2,
		Ops: []map[string]any{
			{"type": "add_node", "nodeId": "n_img_2", "nodeType": "image", "title": "镜头02"},
			{"type": "connect_nodes", "fromNodeId": "n_img_2", "toNodeId": "n_script"},
			{"type": "connect_nodes", "fromNodeId": "n_img_2", "toNodeId": "n_script"},
		},
	}); err != nil {
		t.Fatalf("connect_nodes failed: %v", err)
	}
	fullRes, err = svc.BridgeGetCanvasWithOptions(dev, canvasID, BridgeGetCanvasOptions{Mode: "full"})
	if err != nil {
		t.Fatalf("get canvas full failed: %v", err)
	}
	connsAfterConnect, _ := fullRes["connections"].([]map[string]any)
	if len(connsAfterConnect) != 2 {
		t.Fatalf("expected duplicate connect_nodes to be skipped, got %#v", connsAfterConnect)
	}
	foundNewEdge := false
	for _, edge := range connsAfterConnect {
		if stringValue(edge["fromNodeId"]) == "n_img_2" && stringValue(edge["toNodeId"]) == "n_script" {
			foundNewEdge = true
		}
	}
	if !foundNewEdge {
		t.Fatalf("expected canonical edge n_img_2 -> n_script, got %#v", connsAfterConnect)
	}
	if _, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{
		ExpectedRevision: 3,
		Ops:              []map[string]any{{"type": "delete_node", "nodeId": "n_img_2"}},
	}); err != nil {
		t.Fatalf("delete_node failed: %v", err)
	}
	fullRes, err = svc.BridgeGetCanvasWithOptions(dev, canvasID, BridgeGetCanvasOptions{Mode: "full"})
	if err != nil {
		t.Fatalf("get canvas full failed: %v", err)
	}
	if connsAfterDelete, _ := fullRes["connections"].([]map[string]any); len(connsAfterDelete) != 1 {
		t.Fatalf("expected connection touching deleted node to be removed, got %#v", connsAfterDelete)
	}
}

func TestBridgeCanvasReconnectSurvivesWebSync(t *testing.T) {
	svc, userID := newBridgeTestService(t, true)
	defer svc.Close()
	dev := pairTestBridgeDevice(t, svc, userID)
	const canvasID = "bridge-reconnect"
	// 旧版桥接把端点写在 from/to 和 source/target。四张图共用同一提示词节点。
	raw := json.RawMessage(`{"id":"` + canvasID + `","revision":0,"nodes":[
		{"id":"prompt","type":"text"},{"id":"a","type":"image"},{"id":"b","type":"image"},
		{"id":"c","type":"image"},{"id":"d","type":"image"}],"connections":[
		{"id":"e-a","from":"a","to":"prompt","source":"a","target":"prompt"},
		{"id":"e-b","from":"b","to":"prompt","fromAnchorRatio":0,"toAnchorRatio":0.8},
		{"id":"e-c","source":"c","target":"prompt","toHandleId":"input"},
		{"id":"e-d","fromNodeId":"d","to":"prompt","source":"wrong"}]}`)
	saved, err := svc.UpsertUserCanvasProject(userID, raw)
	if err != nil {
		t.Fatal(err)
	}
	original, err := svc.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	sources := []string{"a", "b", "c", "d"}
	checkLinks := func(t *testing.T, edges []map[string]any) {
		t.Helper()
		if len(edges) != len(sources) {
			t.Fatalf("expected four links, got %v", edges)
		}
		for i, from := range sources {
			edge := edges[i]
			if edge["id"] != "e-"+from || edge["fromNodeId"] != from || edge["toNodeId"] != "prompt" {
				t.Fatalf("lost link identity, order or endpoint: %v", edge)
			}
			for _, key := range []string{"from", "to", "source", "target"} {
				if _, ok := edge[key]; ok {
					t.Fatalf("legacy field %s survived: %v", key, edge)
				}
			}
		}
		if edges[1]["fromAnchorRatio"] != float64(0) || edges[1]["toAnchorRatio"] != 0.8 || edges[2]["toHandleId"] != "input" {
			t.Fatalf("lost endpoint details: %v", edges)
		}
	}
	checkDocument := func(t *testing.T, data []byte) {
		t.Helper()
		var doc struct {
			Nodes       []map[string]any
			Connections []map[string]any
		}
		if err := json.Unmarshal(data, &doc); err != nil || len(doc.Nodes) != 5 {
			t.Fatalf("invalid canvas: %v, nodes=%d", err, len(doc.Nodes))
		}
		checkLinks(t, doc.Connections)
	}
	t.Run("read before reconnect", func(t *testing.T) {
		web, err := svc.UserCanvasProject(userID, canvasID)
		if err != nil {
			t.Fatal(err)
		}
		checkDocument(t, web)
		mcp, err := svc.BridgeMCPGetCanvas(dev, canvasID)
		if err != nil {
			t.Fatal(err)
		}
		checkLinks(t, mcp["connections"].([]map[string]any))
		for _, mode := range []string{"full", "summary"} {
			result, err := svc.BridgeGetCanvasWithOptions(dev, canvasID, BridgeGetCanvasOptions{Mode: mode})
			if err != nil || result["revision"] != saved.Revision {
				t.Fatalf("read %s: %v %v", mode, result, err)
			}
			checkLinks(t, result["connections"].([]map[string]any))
		}
	})
	var ops []map[string]any
	for _, from := range sources {
		ops = append(ops, map[string]any{"type": "connect_nodes", "fromNodeId": from, "toNodeId": "prompt"})
	}
	ops = append(ops, map[string]any{"type": "connect_nodes", "from": "a", "to": "prompt"})
	t.Run("invalid batch leaves legacy data untouched", func(t *testing.T) {
		invalid := []map[string]any{ops[0], {"type": "connect_nodes", "fromNodeId": "b", "toNodeId": "missing"}}
		if _, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{Ops: invalid}); err == nil {
			t.Fatal("missing endpoint accepted")
		}
		row, err := svc.repo.CanvasProjectForUser(userID, canvasID)
		if err != nil || row.Revision != saved.Revision || row.PayloadJSON != original.PayloadJSON {
			t.Fatalf("read or rejected batch modified storage: %v %v", row, err)
		}
	})
	result, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{ExpectedRevision: saved.Revision, Ops: ops})
	if err != nil || result["applied"] != len(sources) || result["revision"] != saved.Revision+1 {
		t.Fatalf("repair with duplicate: %v %v", result, err)
	}
	row, err := svc.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	checkDocument(t, []byte(row.PayloadJSON))
	if _, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{ExpectedRevision: saved.Revision, Ops: ops}); err == nil {
		t.Fatal("stale revision accepted")
	}
	for _, batch := range [][]map[string]any{ops[:1], ops} {
		retry, err := svc.BridgeMCPApplyCanvasOps(dev, canvasID, BridgeMCPCanvasOpRequest{ExpectedRevision: row.Revision, Ops: batch})
		if err != nil || retry["applied"] != 0 || retry["revision"] != row.Revision {
			t.Fatalf("duplicate write changed canvas: %v %v", retry, err)
		}
	}
	// 网页端以读取的版本为基线保存本地编辑，连线必须完整保留。
	edited, err := svc.ApplyUserCanvasOperations(userID, canvasID, CanvasOperationsRequest{
		BaseRevision: &row.Revision, MutationID: "web-rename",
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", BeforeValue: json.RawMessage(`""`), Value: json.RawMessage(`"已同步"`)}},
	})
	if err != nil || edited.Title != "已同步" || edited.Revision != row.Revision+1 {
		t.Fatalf("web edit: %v %v", edited, err)
	}
	web, err := svc.UserCanvasProject(userID, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	checkDocument(t, web)
}

func TestBridgeV1DramasResourcesModelsAndSkillBundle(t *testing.T) {
	svc, userID := newBridgeTestService(t, true)
	dev := pairTestBridgeDevice(t, svc, userID)

	if _, err := svc.BridgeListDramas(dev, "", 1, 10); err != nil {
		t.Fatalf("list dramas failed: %v", err)
	}
	if _, err := svc.BridgeListResources(dev, "", 10); err != nil {
		t.Fatalf("list resources failed: %v", err)
	}
	if _, err := svc.BridgeListModels(dev, "", ""); err != nil {
		t.Fatalf("list models failed: %v", err)
	}

	bundle := BridgeSkillBundle("https://yingce.example")
	if bundle.Version == "" || len(bundle.Files) < 5 {
		t.Fatalf("expected modular skill bundle with >=5 files, got %#v", bundle)
	}
	foundMain := false
	foundCLI := false
	for _, f := range bundle.Files {
		if f.Path == "SKILL.md" && strings.Contains(f.Content, "https://yingce.example") {
			foundMain = true
		}
		if f.Path == "references/cli-reference.md" {
			foundCLI = true
		}
	}
	if !foundMain || !foundCLI {
		t.Fatalf("skill bundle missing expected files: %#v", bundle.Files)
	}
}
