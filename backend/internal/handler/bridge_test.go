package handler

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestBridgeEndToEndHTTPWebSocketAndMCP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "handler-bridge.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	svc := service.New(repo, tmp)
	defer svc.Close()

	admin := &model.User{ID: "u-admin", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "u-alice", Username: "alice", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	features := platform.DefaultFeatureAvailability()
	features.LocalBridgeEnabled = true
	if _, err := svc.UpdateFeatureAvailability(admin, features); err != nil {
		t.Fatal(err)
	}

	// Create a valid login session cookie for Alice via direct repo session.
	sessionToken := "test-alice-session-token"
	sessRow := &model.AuthSession{
		ID:        "sess-alice",
		UserID:    user.ID,
		TokenHash: auth.HashToken(sessionToken),
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		CreatedAt: time.Now().UTC(),
	}
	if err := db.Create(sessRow).Error; err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	RegisterBridgeRoutes(r.Group("/api"), svc)
	ts := httptest.NewServer(r)
	defer ts.Close()

	// 1. Pair device via HTTP endpoints.
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	pairReq, _ := json.Marshal(map[string]any{
		"deviceInstanceId": "inst-e2e-0001",
		"deviceName":       "E2E Mac",
		"platform":         "darwin",
		"arch":             "arm64",
		"clientVersion":    "2.0.0-alpha.1",
		"publicKey":        pubB64,
		"serverInstance":   ts.URL,
	})
	resp, err := http.Post(ts.URL+"/api/bridge/device-authorizations", "application/json", bytes.NewReader(pairReq))
	if err != nil {
		t.Fatal(err)
	}
	var pairEnv struct {
		Code int `json:"code"`
		Data struct {
			DeviceCode string `json:"deviceCode"`
			UserCode   string `json:"userCode"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&pairEnv)
	_ = resp.Body.Close()
	if pairEnv.Code != 0 || pairEnv.Data.UserCode == "" {
		t.Fatalf("pair failed: %#v", pairEnv)
	}

	// 2. Approve pairing as signed-in Alice.
	approveBody, _ := json.Marshal(map[string]any{"userCode": pairEnv.Data.UserCode, "decision": "approve", "deviceName": "E2E主力机"})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/bridge/device-authorizations/approve", bytes.NewReader(approveBody))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "sess-alice." + sessionToken})
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var appEnv struct {
		Code int `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&appEnv)
	_ = resp.Body.Close()
	if appEnv.Code != 0 {
		t.Fatalf("approve failed: status=%d env=%#v", resp.StatusCode, appEnv)
	}

	// 3. Exchange device code with Ed25519 signature.
	nowUnix := time.Now().UTC().Unix()
	sig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridge.PairingExchangeMessage(pairEnv.Data.DeviceCode, ts.URL, nowUnix)))
	tokBody, _ := json.Marshal(map[string]any{"deviceCode": pairEnv.Data.DeviceCode, "publicKey": pubB64, "timestamp": nowUnix, "signature": sig})
	resp, err = http.Post(ts.URL+"/api/bridge/device-authorizations/token", "application/json", bytes.NewReader(tokBody))
	if err != nil {
		t.Fatal(err)
	}
	var tokEnv struct {
		Code int `json:"code"`
		Data struct {
			DeviceID    string `json:"deviceId"`
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tokEnv)
	_ = resp.Body.Close()
	if tokEnv.Code != 0 || tokEnv.Data.AccessToken == "" {
		t.Fatalf("token exchange failed: %#v", tokEnv)
	}

	// 4. Dial real WSS control endpoint with Ed25519 connect proof.
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/bridge/v1/connect"
	cSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridge.ConnectProofMessage(tokEnv.Data.DeviceID, bridge.HashToken(tokEnv.Data.AccessToken), nowUnix)))
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+tokEnv.Data.AccessToken)
	headers.Set("X-Bridge-Timestamp", strconv.FormatInt(nowUnix, 10))
	headers.Set("X-Bridge-Signature", cSig)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer conn.CloseNow()
	var hello bridge.Envelope
	if err := wsjson.Read(ctx, conn, &hello); err != nil {
		t.Fatalf("read hello failed: %v", err)
	}
	if hello.Type != bridge.MsgServerHello {
		t.Fatalf("expected server.hello, got %s", hello.Type)
	}

	// 5. Bidirectional MCP proxy endpoint returns 200 with empty canvases list using the same device token.
	mcpReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/bridge/v1/mcp/canvases", nil)
	mcpReq.Header.Set("Authorization", "Bearer "+tokEnv.Data.AccessToken)
	resp, err = http.DefaultClient.Do(mcpReq)
	if err != nil {
		t.Fatal(err)
	}
	var mcpEnv struct {
		Code int `json:"code"`
		Data struct {
			Canvases []any `json:"canvases"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&mcpEnv)
	_ = resp.Body.Close()
	if mcpEnv.Code != 0 {
		t.Fatalf("bidirectional mcp canvases failed: status=%d env=%#v", resp.StatusCode, mcpEnv)
	}

	// 6. Public SKILL.md download endpoint returns real markdown containing the server origin.
	skillResp, err := http.Get(ts.URL + "/api/bridge/download/skill.md")
	if err != nil {
		t.Fatal(err)
	}
	defer skillResp.Body.Close()
	if skillResp.StatusCode != http.StatusOK || !strings.Contains(skillResp.Header.Get("Content-Type"), "text/markdown") {
		t.Fatalf("unexpected skill.md response: status=%d ct=%s", skillResp.StatusCode, skillResp.Header.Get("Content-Type"))
	}
	var skillBuf bytes.Buffer
	_, _ = skillBuf.ReadFrom(skillResp.Body)
	if !strings.Contains(skillBuf.String(), "name: yingpix-bridge") || !strings.Contains(skillBuf.String(), ts.URL) {
		t.Fatalf("skill.md missing expected frontmatter or origin")
	}
}
