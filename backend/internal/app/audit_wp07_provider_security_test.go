package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProviderRedirectStripsAuthHeadersAcrossOrigins(t *testing.T) {
	allowLoopbackProviderTest(t)
	var received http.Header
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/next", http.StatusFound)
	}))
	defer source.Close()

	req, err := http.NewRequest(http.MethodGet, source.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-goog-api-key", "secret-google-key")
	req.Header.Set("x-api-key", "secret-api-key")
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-Custom-Channel", "custom-value")

	resp, err := providerRequestClient(5*time.Second, "", "json").Do(req)
	if err != nil {
		t.Fatalf("redirect request error = %v", err)
	}
	defer resp.Body.Close()
	if received == nil {
		t.Fatal("target origin did not receive the redirected request")
	}
	for _, key := range []string{"x-goog-api-key", "x-api-key", "Authorization", "X-Custom-Channel"} {
		if value := received.Get(key); value != "" {
			t.Fatalf("cross-origin redirect leaked %s=%q", key, value)
		}
	}
	if received.Get("User-Agent") == "" {
		t.Fatal("default outbound User-Agent must still be applied")
	}
}

func TestProviderRedirectKeepsAuthHeadersOnSameOrigin(t *testing.T) {
	allowLoopbackProviderTest(t)
	var gotAuth string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, server.URL+"/next", http.StatusFound)
			return
		}
		gotAuth = r.Header.Get("x-goog-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	req, err := http.NewRequest(http.MethodGet, server.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-goog-api-key", "same-origin-key")
	resp, err := providerRequestClient(5*time.Second, "", "json").Do(req)
	if err != nil {
		t.Fatalf("same-origin redirect error = %v", err)
	}
	defer resp.Body.Close()
	if gotAuth != "same-origin-key" {
		t.Fatalf("same-origin redirect lost auth header: %q", gotAuth)
	}
}

func TestSeedanceErrorMessageHidesSensitiveDetail(t *testing.T) {
	state := map[string]any{"error": map[string]any{"code": "InvalidParameter", "message": "tenant quota exceeded for sk-abc123"}}
	if got := seedanceErrorMessage(state); got != "" {
		t.Fatalf("sensitive Seedance error detail leaked: %q", got)
	}
	plain := map[string]any{"error": map[string]any{"code": "InvalidParameter", "message": "video size is invalid"}}
	if got := seedanceErrorMessage(plain); !strings.Contains(got, "video size is invalid") || strings.Contains(got, "sk-") {
		t.Fatalf("non-sensitive Seedance detail = %q", got)
	}
}

func TestAsyncAudioErrorMessageHidesSensitiveUpstreamText(t *testing.T) {
	state := map[string]any{"status": "failed", "error": map[string]any{"message": "invalid api key sk-abc123 quota exhausted"}}
	got := asyncAudioErrorMessage(state)
	if strings.Contains(got, "sk-abc123") || strings.Contains(got, "quota") {
		t.Fatalf("sensitive async audio error leaked: %q", got)
	}
	plain := asyncAudioErrorMessage(map[string]any{"status": "failed", "error": map[string]any{"message": "voice not found"}})
	if !strings.Contains(plain, "voice not found") {
		t.Fatalf("plain async audio error = %q", plain)
	}
}

func TestMediaReferenceURLRejectsNonDataDataURL(t *testing.T) {
	for _, dataURL := range []string{"http://169.254.169.254/x", "not a url", "asset://x"} {
		if _, err := mediaReferenceURL(providerMedia{DataURL: dataURL}); err == nil {
			t.Fatalf("mediaReferenceURL(DataURL=%q) accepted a non-data URL", dataURL)
		}
	}
	value, err := mediaReferenceURL(providerMedia{DataURL: "data:image/png;base64,aW1hZ2U="})
	if err != nil || !strings.HasPrefix(value, "data:") {
		t.Fatalf("valid data URL rejected: %q, %v", value, err)
	}
	if value, err := mediaReferenceURL(providerMedia{URL: "https://media.example/frame.png"}); err != nil || value == "" {
		t.Fatalf("public URL rejected: %q, %v", value, err)
	}
}
