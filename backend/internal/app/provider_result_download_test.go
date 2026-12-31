package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProviderResultDownloadRedirects(t *testing.T) {
	allowLoopbackProviderTest(t)
	cdn := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		for _, name := range []string{"Authorization", "X-Channel-Secret", "Referer"} {
			if request.Header.Get(name) != "" {
				t.Errorf("redirect forwarded %s to CDN", name)
			}
		}
		_, _ = writer.Write([]byte("video content"))
	}))
	defer cdn.Close()
	plaintext := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		t.Error("download followed HTTP redirect")
	}))
	defer plaintext.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer fixture-token" || request.Header.Get("X-Channel-Secret") != "fixture-header" {
			t.Error("download lost origin headers")
		}
		switch request.URL.Path {
		case "/content":
			http.Redirect(writer, request, "/handoff", http.StatusTemporaryRedirect)
		case "/handoff":
			http.Redirect(writer, request, cdn.URL+"/file", http.StatusTemporaryRedirect)
		case "/plaintext":
			http.Redirect(writer, request, plaintext.URL, http.StatusFound)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer origin.Close()
	client := providerRequestClient(5*time.Second, "", "download")
	transport := client.Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = origin.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	client.Transport = transport
	defer client.CloseIdleConnections()
	for _, path := range []string{"/content", "/plaintext"} {
		request, err := http.NewRequest(http.MethodGet, origin.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer fixture-token")
		request.Header.Set("X-Channel-Secret", "fixture-header")
		response, err := client.Do(request)
		if path == "/plaintext" {
			if err == nil || !strings.Contains(err.Error(), "HTTPS") {
				t.Fatalf("plaintext redirect error = %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || string(body) != "video content" {
			t.Fatalf("downloaded content %q, error %v", body, err)
		}
	}
}

func TestVideoOrderResumesOriginalContentAfterRetryAfter(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter := loadOfficialProtocolAdapterForTest(t, "video-order-v1.yingce-plugin")
	var pollCalls, downloadCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("expected authenticated GET, received %s %s", request.Method, request.URL.Path)
		}
		switch request.URL.Path {
		case "/v1/videos/original-order":
			writer.Header().Set("Content-Type", "application/json")
			if pollCalls.Add(1) == 1 {
				writer.Header().Set("Retry-After", "11")
				writer.WriteHeader(http.StatusAccepted)
				_, _ = writer.Write([]byte(`{"id":"original-order","status":"in_progress"}`))
				return
			}
			_, _ = writer.Write([]byte(`{"id":"original-order","status":"completed"}`))
		case "/v1/videos/original-order/content":
			if downloadCalls.Add(1) == 1 {
				writer.Header().Set("Retry-After", "7")
				writer.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			writer.Header().Set("Content-Type", "video/mp4")
			_, _ = writer.Write([]byte("video"))
		default:
			t.Errorf("unexpected request to %s", request.URL.Path)
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	config := providerConfig{BaseURL: server.URL, APIKey: "fixture-token", Model: "rotated-ID"}
	ctx := context.WithValue(context.Background(), providerAnalyticsKey{}, providerAnalyticsContext{ProviderRequestID: "original-order"})
	var delays []time.Duration
	policy := fastVideoPollPolicy()
	policy.InitialDelay = 0
	policy.Sleep = func(_ context.Context, duration time.Duration) error {
		delays = append(delays, duration)
		return nil
	}
	result, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Config: config}, adapter, policy)
	if err != nil {
		t.Fatal(err)
	}
	video, _ := result["video"].(map[string]interface{})
	if video["dataUrl"] != "data:video/mp4;base64,dmlkZW8=" || pollCalls.Load() != 2 || downloadCalls.Load() != 2 || !reflect.DeepEqual(delays, []time.Duration{11 * time.Second, 7 * time.Second}) {
		t.Fatalf("result=%v, polls=%d, downloads=%d, delays=%v", result, pollCalls.Load(), downloadCalls.Load(), delays)
	}
}
