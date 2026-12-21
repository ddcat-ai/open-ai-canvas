package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"yingce/bridge/internal/gate"
	"yingce/bridge/internal/identity"
	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/transport"
)

func TestIPCAuthAndRejectsBrowserOrigin(t *testing.T) {
	dir := t.TempDir()
	store, err := identity.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	g := gate.New(dir, l, "b1", "d1", "test", nil)
	tr := transport.NewClient(store, l, g, "b1", "d1")
	srv := NewServer(store, l, g, tr, "secret-123", func(string) (map[string]any, error) {
		return map[string]any{"userCode": "ABCD-EFGH"}, nil
	})
	handler := srv.routes()

	// Missing secret -> 401.
	req, _ := http.NewRequest(http.MethodGet, "http://localhost/status", nil)
	rw := newRec()
	handler.ServeHTTP(rw, req)
	if rw.code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rw.code)
	}

	// Browser Origin header -> 403 even with valid secret.
	req, _ = http.NewRequest(http.MethodGet, "http://localhost/status", nil)
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	req.Header.Set("Origin", "https://evil.example")
	rw = newRec()
	handler.ServeHTTP(rw, req)
	if rw.code != http.StatusForbidden {
		t.Fatalf("expected 403 for browser origin, got %d", rw.code)
	}

	// Valid IPC request -> 200 with valid JSON.
	req, _ = http.NewRequest(http.MethodGet, "http://localhost/grant", nil)
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	rw = newRec()
	handler.ServeHTTP(rw, req)
	if rw.code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rw.code)
	}
	var grant ledger.LocalTrustProfile
	if err := json.Unmarshal(rw.body.Bytes(), &grant); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = ctx
}

type memRec struct {
	hdr  http.Header
	body bytes.Buffer
	code int
}

func newRec() *memRec                         { return &memRec{hdr: make(http.Header), code: 200} }
func (m *memRec) Header() http.Header         { return m.hdr }
func (m *memRec) Write(p []byte) (int, error) { return m.body.Write(p) }
func (m *memRec) WriteHeader(c int)           { m.code = c }
