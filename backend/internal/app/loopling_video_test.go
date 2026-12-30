package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLooplingVideoUploadsThenPollsDetachedAndDownloads(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter := loadOfficialProtocolAdapterForTest(t, "loopling-video.yingce-plugin")
	calls := map[string]int{}
	var body map[string]any
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := r.Method + " " + r.URL.Path
		calls[call]++
		if r.URL.Path != "/clip.mp4" && r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("%s Authorization = %q", call, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch call {
		case "POST /v1/files":
			if _, _, err := r.FormFile("file"); err != nil {
				t.Errorf("upload part: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"file_first","object":"file","kind":"image"}`))
		case "POST /v1/video/generations":
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("create: headers=%v err=%v", r.Header, err)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"vgen_1","object":"video.generation","status":"queued"}`))
		case "GET /v1/video/generations/vgen_1":
			if calls[call] == 1 {
				_, _ = w.Write([]byte(`{"id":"vgen_1","status":"running","progress":40}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"vgen_1","status":"succeeded","video":{"url":"` + server.URL + `/clip.mp4","content_type":"video/mp4"}}`))
		case "GET /clip.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			t.Errorf("unexpected %s", call)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	input := canvasGenerationInput{
		Mode: "video", Prompt: "镜头缓慢推进",
		Config:          providerConfig{BaseURL: server.URL, APIKey: "test-key", Model: "pixverse-v7", InterfaceType: "loopling-video", Size: "16:9", VideoSeconds: "4", VQuality: "480p", VideoGenerateAudio: "true"},
		ReferenceImages: []providerMedia{{DataURL: "data:image/png;base64,aW1hZ2U=", Role: "first_frame"}},
	}
	// 提交后与每次未完成的回查都退回调度，不占用 worker，也不重复提交。
	ctx := context.Background()
	for range 2 {
		_, err := runProtocolAdapterTaskWithPolicy(ctx, input, adapter, fastVideoPollPolicy())
		var pending providerStatePendingError
		if !errors.As(err, &pending) || !pending.Detached || pending.TaskID != "vgen_1" {
			t.Fatalf("pending = %v, calls=%v", err, calls)
		}
		ctx = context.WithValue(ctx, providerAnalyticsKey{}, providerAnalyticsContext{ProviderRequestID: pending.TaskID})
	}
	result, err := runProtocolAdapterTaskWithPolicy(ctx, input, adapter, fastVideoPollPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if video, _ := result["video"].(map[string]interface{}); video["dataUrl"] != "data:video/mp4;base64,dmlkZW8=" {
		t.Fatalf("downloaded video = %#v", result)
	}
	if body["first_frame_url"] != "file_first" || body["generate_audio"] != true || calls["POST /v1/files"] != 1 || calls["POST /v1/video/generations"] != 1 {
		t.Fatalf("body=%v calls=%v", body, calls)
	}
}

func TestLooplingVideoKeepsUpstreamRefusal(t *testing.T) {
	allowLoopbackProviderTest(t)
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		creates++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","code":"unsupported_aspect_ratio","message":"adaptive needs a first frame.","param":"aspect_ratio"}}`))
	}))
	defer server.Close()
	_, err := runProtocolAdapterTaskWithPolicy(context.Background(), canvasGenerationInput{
		Mode: "video", Prompt: "镜头缓慢推进",
		Config: providerConfig{BaseURL: server.URL, APIKey: "test-key", Model: "seedance-2.6", InterfaceType: "loopling-video", Size: "adaptive", VideoSeconds: "5"},
	}, loadOfficialProtocolAdapterForTest(t, "loopling-video.yingce-plugin"), fastVideoPollPolicy())
	if err == nil || !strings.Contains(err.Error(), "adaptive needs a first frame.") || creates != 1 {
		t.Fatalf("err=%v creates=%d", err, creates)
	}
}

// 成片链接在另一个主机上：下载时不能带上渠道密钥。
func TestLooplingVideoClipHostGetsNoKey(t *testing.T) {
	allowLoopbackProviderTest(t)
	downloads := 0
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads++
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("clip host got Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("video"))
	}))
	defer storage.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"vgen_1","status":"succeeded","video":{"url":"` + storage.URL + `/clip.mp4"}}`))
	}))
	defer server.Close()
	ctx := context.WithValue(context.Background(), providerAnalyticsKey{}, providerAnalyticsContext{ProviderRequestID: "vgen_1"})
	_, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{
		Mode: "video", Prompt: "镜头缓慢推进",
		Config: providerConfig{BaseURL: server.URL, APIKey: "test-key", Model: "pixverse-v7", InterfaceType: "loopling-video", VideoSeconds: "4"},
	}, loadOfficialProtocolAdapterForTest(t, "loopling-video.yingce-plugin"), fastVideoPollPolicy())
	if err != nil || downloads != 1 {
		t.Fatalf("err=%v downloads=%d", err, downloads)
	}
}
