package app

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestRecoverCanvasImageResultUsesOriginalTaskAndHonorsPurge(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", t.TempDir())
	svc, db := newMediaRecoveryTestService(t)
	var err error
	svc.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	svc.pluginRuntime, err = newPluginRuntime(svc.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	png := mediaTestPNG(t)
	var polls, downloads atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/v1/jobs/original":
				polls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"original","status":"completed","images":[{"url":"/original.png"}]}`))
				return
			case "/original.png":
				downloads.Add(1)
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(png)
				return
			}
		}
		t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	const manifest = `{"apiVersion":"yingce.plugin/v2","id":"test-image-recovery","version":"1.0.0","name":"Test","author":"Test","documentation":"# Test","contributes":{"providers":[{"id":"test-image-recovery","label":"Test","capabilities":["image"],"scopes":["admin.system-channel","canvas"],"create":{"method":"POST","path":"/jobs"},"poll":{"method":"GET","path":"/jobs/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"images":{"$ref":"response.images"}}}]}}`
	installed, err := svc.InstallPlugin(testPluginPackage(t, []byte(manifest)), "image.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	user := testGroupUserID(svc)
	channel := model.ModelChannel{ID: "image-recovery-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL}
	canvas := model.CanvasProject{ID: "canvas", UserID: user, PayloadJSON: `{"id":"canvas","nodes":[{"id":"old-empty","type":"image","metadata":{"status":"idle"}},{"id":"plain-empty","type":"image","metadata":{"status":"idle"}}],"connections":[]}`}
	for _, row := range []any{&channel, &canvas} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const provider = "test-image-recovery"
	sku, err := svc.SaveAdminChannelModel(&model.User{ID: "admin", Role: model.UserRoleAdmin}, channel.ID, "", ChannelModelRequest{
		ModelKey: "image", Protocol: provider, ProtocolRelease: installed.SHA256, Capability: "image", CapabilityConfig: DefaultModelCapabilityConfigForModel(provider, "image"),
		PriceTiers: []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := svc.CreateTask(user, CreateTaskRequest{ProjectID: canvas.ID, Type: "canvas_image", Prompt: "image", Input: map[string]any{
		"mode": "image", "metadata": map[string]any{"nodeId": "old-empty"}, "config": map[string]any{"channelId": channel.ID, "model": sku.ModelKey},
	}})
	if err != nil {
		t.Fatal(err)
	}
	const resourceID = "original-resource"
	original := fmt.Sprintf(`{"mode":"image","images":[{"resourceId":%q,"storageKey":"resource:%s","url":%q,"mimeType":"image/png","bytes":%d,"width":2,"height":3}]}`, resourceID, resourceID, resourceFileURL(resourceID), len(png))
	if err := db.Model(task).Updates(map[string]any{"status": model.TaskStatusSucceeded, "provider_request_id": "original", "result_json": original, "input_json": `{"mode":"image","metadata":{"nodeId":"old-empty"}}`}).Error; err != nil {
		t.Fatal(err)
	}
	options, err := svc.CanvasImageResultRecoveries(user, canvas.ID)
	if err != nil || len(options) != 1 || options[0].NodeID != "old-empty" || options[0].State != canvasImageRecoverable || polls.Load() != 0 {
		t.Fatalf("discovery = %+v, %v, polls = %d", options, err, polls.Load())
	}
	if _, err := svc.RecoverCanvasImageResult(t.Context(), user, canvas.ID, "plain-empty", task.ID); err == nil {
		t.Fatal("unrelated node accepted the original task")
	}
	for range 2 {
		result, err := svc.RecoverCanvasImageResult(t.Context(), user, canvas.ID, "old-empty", task.ID)
		if err != nil || result.Task == nil || result.Task.ID != task.ID || result.Task.Status != model.TaskStatusSucceeded || result.Task.ResultJSON != original || result.Task.BillingOrderID != task.BillingOrderID {
			t.Fatalf("recovery = %+v, %v", result, err)
		}
	}
	resource, err := svc.repo.Resource(resourceID)
	if err != nil || resource.Status != model.ResourceStatusReady {
		t.Fatalf("original resource = %+v, %v", resource, err)
	}
	data, err := os.ReadFile(svc.resourceObjectPath(resource.ObjectKey))
	if err != nil || !bytes.Equal(data, png) || polls.Load() != 1 || downloads.Load() != 1 {
		t.Fatalf("restored bytes or upstream idempotency failed: %v, polls=%d, downloads=%d", err, polls.Load(), downloads.Load())
	}
	if err := os.Remove(svc.resourceObjectPath(resource.ObjectKey)); err != nil {
		t.Fatal(err)
	}
	if result, err := svc.RecoverCanvasImageResult(t.Context(), user, canvas.ID, "old-empty", task.ID); err != nil || result.Task == nil {
		t.Fatalf("existing row with missing file could not be repaired: %+v, %v", result, err)
	}
	data, err = os.ReadFile(svc.resourceObjectPath(resource.ObjectKey))
	if err != nil || !bytes.Equal(data, png) || polls.Load() != 2 || downloads.Load() != 2 {
		t.Fatalf("existing object key was not repaired: %v, polls=%d, downloads=%d", err, polls.Load(), downloads.Load())
	}
	asset := model.Asset{ID: generationMediaAssetID(task.ID, 0), UserID: user, Kind: "image", PayloadJSON: `{"data":{"storageKey":"resource:original-resource"}}`}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.DeleteAssetAndResources(user, asset.ID, []string{resourceID}, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.UpsertAsset(&asset); !errors.Is(err, repository.ErrOriginalMediaDeleted) {
		t.Fatalf("late asset upsert should honor permanent deletion, got %v", err)
	}
	deleted, err := svc.RecoverCanvasImageResult(t.Context(), user, canvas.ID, "old-empty", task.ID)
	if err != nil || deleted.State != canvasImageDeleted || deleted.Task != nil || polls.Load() != 2 || downloads.Load() != 2 {
		t.Fatalf("permanent deletion allowed recovery: %+v, %v", deleted, err)
	}
}
