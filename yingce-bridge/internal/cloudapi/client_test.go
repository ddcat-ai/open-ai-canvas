package cloudapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"yingce/bridge/internal/identity"
	"yingce/bridge/internal/protocol"
)

func TestClientAutoRefreshOn401(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	privB64 := base64.RawStdEncoding.EncodeToString(priv)

	refreshCalled := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/v1/whoami":
			if r.Header.Get("Authorization") == "Bearer expired-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "msg": "token expired"})
				return
			}
			if r.Header.Get("Authorization") != "Bearer fresh-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"userId": "u_1", "username": "alice"},
			})
		case "/api/bridge/device-tokens/refresh":
			refreshCalled++
			var req struct {
				DeviceID     string `json:"deviceId"`
				RefreshToken string `json:"refreshToken"`
				Timestamp    int64  `json:"timestamp"`
				Signature    string `json:"signature"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("bad refresh body: %v", err)
			}
			msg := protocol.TokenRefreshMessage(req.DeviceID, protocol.HashToken(req.RefreshToken), req.Timestamp)
			if err := protocol.VerifySignature(pubB64, msg, req.Signature); err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "msg": "bad sig"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"accessToken":  "fresh-token",
					"refreshToken": "rotated-refresh-token",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store, err := identity.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBinding(&identity.ServerBinding{
		ServerOrigin: srv.URL,
		DeviceID:     "dev_1",
		PublicKey:    pubB64,
		PairedAt:     time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveSecrets(srv.URL, &identity.SecretBundle{
		PrivateKeyB64: privB64,
		AccessToken:   "expired-token",
		RefreshToken:  "initial-refresh-token",
	}); err != nil {
		t.Fatal(err)
	}

	c := New(store)
	var out struct {
		UserID   string `json:"userId"`
		Username string `json:"username"`
	}
	if err := c.DoJSON(context.Background(), http.MethodGet, "/whoami", nil, &out); err != nil {
		t.Fatalf("DoJSON failed after refresh: %v", err)
	}
	if out.Username != "alice" || refreshCalled != 1 {
		t.Fatalf("unexpected out=%#v refreshCalled=%d", out, refreshCalled)
	}
	sec, _, err := store.LoadSecrets(srv.URL)
	if err != nil || sec.AccessToken != "fresh-token" || sec.RefreshToken != "rotated-refresh-token" {
		t.Fatalf("expected rotated secrets persisted, got %#v %v", sec, err)
	}
}

func TestWorkingContextPersistence(t *testing.T) {
	dir := t.TempDir()
	if err := SaveContext(dir, WorkingContext{DefaultCanvasID: "c_1", DefaultDramaID: "d_2"}); err != nil {
		t.Fatal(err)
	}
	if got := ResolveCanvasID(dir, ""); got != "c_1" {
		t.Fatalf("got %q want c_1", got)
	}
	if got := ResolveCanvasID(dir, "c_explicit"); got != "c_explicit" {
		t.Fatalf("got %q want c_explicit", got)
	}
	if got := ResolveDramaID(dir, ""); got != "d_2" {
		t.Fatalf("got %q want d_2", got)
	}
}
