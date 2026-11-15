package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// Parse the shipped plugin before persisting the checkpoint, then replay it
// through the real worker. The gateway URL must win over an inaccessible CDN.
func TestNewAPIMediaRecoveryWorkerUsesGatewayContentURL(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	manifest, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "newapi-media-task-v1", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	s, db := newMediaRecoveryTestService(t)
	var gatewayGets, cdnRequests atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnRequests.Add(1)
		http.Error(w, "CDN unavailable", http.StatusServiceUnavailable)
	}))
	defer cdn.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gatewayGets.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/videos/original-task/content" || r.Header.Get("Authorization") != "Bearer fixture-api-key" {
			t.Errorf("unexpected gateway request: method=%s path=%s authenticated=%t", r.Method, r.URL.Path, r.Header.Get("Authorization") == "Bearer fixture-api-key")
			http.Error(w, "unexpected request", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"))
	}))
	defer gateway.Close()
	contentURL, cdnURL := gateway.URL+"/v1/videos/original-task/content", cdn.URL+"/unreachable.mp4"
	body, err := json.Marshal(map[string]any{
		"id": "original-task", "status": "completed", "content_url": contentURL,
		"video_url": cdnURL, "result_url": cdnURL, "download_url": cdnURL,
		"files": []any{map[string]any{"url": cdnURL}},
	})
	if err != nil {
		t.Fatal(err)
	}
	state, err := adapter.ParsePoll(context.Background(), protocol.PollContext{TaskID: "original-task"}, body)
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != protocol.StatusSucceeded || state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].URL != contentURL {
		t.Fatalf("plugin did not prefer gateway content URL: status=%s result=%+v", state.Status, state.Result)
	}
	config := providerConfig{BaseURL: gateway.URL, APIKey: "fixture-api-key", InterfaceType: "newapi-channel-1", Model: "fixture-video"}
	task := seedMediaTask(t, db, config)
	input, err := json.Marshal(canvasGenerationInput{Mode: "video", Config: config, Prompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	task.Type, task.InputJSON, task.ProviderRequestID = "canvas_video", string(input), "original-task"
	if err := db.Save(task).Error; err != nil {
		t.Fatal(err)
	}
	checkpoint := &mediaCheckpoint{Mode: "video", StartedAt: time.Now(), Items: []mediaCheckpointItem{{Reference: state.Result.Videos[0]}}}
	if err := s.saveMediaCheckpoint(task, checkpoint, "download"); err != nil {
		t.Fatal(err)
	}
	if err := s.taskWorker().processClaimedTask(task, nil); err != nil {
		t.Fatal(err)
	}
	stored, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.TaskStatusSucceeded || stored.MediaStage != "completed" || stored.ProviderRequestID != "original-task" {
		t.Fatalf("original task not delivered: status=%s media=%s provider=%s", stored.Status, stored.MediaStage, stored.ProviderRequestID)
	}
	if gatewayGets.Load() != 1 || cdnRequests.Load() != 0 {
		t.Fatalf("gateway requests=%d CDN requests=%d", gatewayGets.Load(), cdnRequests.Load())
	}
	if err := s.RegisterTaskOutputFromTask(*stored); err != nil {
		t.Fatal(err)
	}
	for _, table := range []struct {
		value any
		want  int64
	}{
		{&model.Task{}, 1}, {&model.Resource{}, 1}, {&model.Asset{}, 1}, {&model.BillingOrder{}, 0},
	} {
		var count int64
		if err := db.Model(table.value).Count(&count).Error; err != nil || count != table.want {
			t.Fatalf("%T count=%d want=%d err=%v", table.value, count, table.want, err)
		}
	}
}

// Exercise the actual reclaimed worker, analytics context and outbound client:
// the transport's 15-second connection budget must not cap response-header wait.
func TestMediaRecoveryWorkerWaitsForHeadersBeyondConnectionTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("requires a response-header delay longer than the 15-second dial timeout")
	}
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	s, db := newMediaRecoveryTestService(t)
	picture := mediaTestPNG(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("recovery submitted generation: %s", r.Method)
		}
		select {
		case <-time.After(16 * time.Second):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer server.Close()
	task := seedMediaTask(t, db, providerConfig{BaseURL: server.URL})
	task.ProviderRequestID = "already-generated"
	if err := db.Model(task).Update("provider_request_id", task.ProviderRequestID).Error; err != nil {
		t.Fatal(err)
	}
	checkpoint := &mediaCheckpoint{Mode: "image", StartedAt: time.Now(), Items: []mediaCheckpointItem{{Reference: protocol.MediaReference{URL: server.URL + "/result.png"}}}}
	if err := s.saveMediaCheckpoint(task, checkpoint, "download"); err != nil {
		t.Fatal(err)
	}
	if err := s.taskWorker().processClaimedTask(task, nil); err != nil {
		t.Fatal(err)
	}
	stored, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.TaskStatusSucceeded || stored.MediaStage != "completed" || stored.ProviderRequestID != "already-generated" {
		t.Fatalf("recovery did not deliver original task: status=%s media=%s provider=%s", stored.Status, stored.MediaStage, stored.ProviderRequestID)
	}
	if requests.Load() != 1 {
		t.Fatalf("recovery issued %d requests, want one media GET", requests.Load())
	}
	var orders int64
	if err := db.Model(&model.BillingOrder{}).Count(&orders).Error; err != nil || orders != 0 {
		t.Fatalf("recovery created billing order: count=%d err=%v", orders, err)
	}
}
