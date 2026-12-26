package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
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
