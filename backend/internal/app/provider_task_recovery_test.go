package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
)

func TestVideoResultParserRequiresSameCompletedTask(t *testing.T) {
	adapter := loadOfficialProtocolAdapterForTest(t, "seedance-videos-compatible.yingce-plugin")
	poll := protocol.PollContext{TaskID: "original"}
	for _, test := range []struct {
		name, response, reparsedID string
		reparsedStatus             protocol.Status
		wantReparse, wantError     bool
	}{
		{name: "existing video", response: `{"id":"original","status":"completed","video_url":"https://media.example/original.mp4"}`},
		{name: "still processing", response: `{"id":"original","status":"processing"}`},
		{name: "upstream failed", response: `{"id":"original","status":"failed"}`},
		{name: "original ID mismatch", response: `{"id":"other","status":"completed"}`, wantError: true},
		{name: "new ID mismatch", response: `{"id":"original","status":"completed"}`, reparsedID: "other", reparsedStatus: protocol.StatusSucceeded, wantReparse: true, wantError: true},
		{name: "new parser reports failure", response: `{"id":"original","status":"completed"}`, reparsedID: "original", reparsedStatus: protocol.StatusFailed, wantReparse: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			state, err := parseProtocolPoll(t.Context(), poll, []byte(test.response), adapter, func(context.Context, protocol.PollContext, []byte) (protocol.PollResult, error) {
				called = true
				return protocol.PollResult{TaskID: test.reparsedID, Status: test.reparsedStatus, Result: &protocol.Result{Videos: []protocol.MediaReference{{URL: "https://media.example/reparsed.mp4"}}}}, nil
			})
			if called != test.wantReparse || (err != nil) != test.wantError || (called && protocolResultHasOutput("video", state.Result)) {
				t.Fatalf("reparsed=%t, state=%+v, err=%v", called, state, err)
			}
		})
	}
}

func TestVideoRecoveryReadsUpdatedResultFromOriginalPoll(t *testing.T) {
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
	var polls, downloads, workerPolls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, "/v1/original/"):
			polls.Add(1)
			writer.Header().Set("Content-Type", "application/json")
			id := strings.TrimPrefix(req.URL.Path, "/v1/original/")
			if id == "failed-drama-job" {
				fmt.Fprintf(writer, `{"id":%q,"status":"failed","error":"upstream failure"}`, id)
				return
			}
			if id == "drama-job" && workerPolls.Add(1) == 1 {
				fmt.Fprintf(writer, `{"id":%q,"status":"processing"}`, id)
				return
			}
			fmt.Fprintf(writer, `{"id":%q,"status":"completed","metadata":{"url":"http://%s/clip.mp4"}}`, id, req.Host)
		case req.Method == http.MethodGet && req.URL.Path == "/clip.mp4":
			downloads.Add(1)
			writer.Header().Set("Content-Type", "video/mp4")
			_, _ = writer.Write([]byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom"))
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			http.NotFound(writer, req)
		}
	}))
	defer server.Close()
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	userID := testGroupUserID(svc)
	channel := model.ModelChannel{ID: "test-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: server.URL}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	const provider = "recovery-video"
	install := func(version, path, videoField string) PluginView {
		t.Helper()
		manifest := fmt.Sprintf(`{"apiVersion":"yingce.plugin/v2","id":"recovery-plugin","version":%q,"name":"Video","author":"Test","documentation":"# Video","contributes":{"providers":[{"id":"recovery-video","label":"Video","capabilities":["video"],"scopes":["admin.system-channel","canvas"],"create":{"method":"POST","path":"/create"},"poll":{"method":"GET","path":%q},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"videos":{"$ref":%q}}}]}}`, version, path, videoField)
		installed, err := svc.InstallPlugin(testPluginPackage(t, []byte(manifest)), "video.yingce-plugin")
		if err != nil {
			t.Fatal(err)
		}
		return installed
	}
	old := install("2.0.1", "/original/{{taskId}}", "response.video_url")
	modelRequest := ChannelModelRequest{ModelKey: "video", Protocol: provider, ProtocolRelease: old.SHA256, Capability: "video", CapabilityConfig: DefaultModelCapabilityConfigForModel(provider, "video"), PriceTiers: []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true}}}
	sku, err := svc.SaveAdminChannelModel(admin, channel.ID, "", modelRequest)
	if err != nil {
		t.Fatal(err)
	}
	var logIDs, taskIDs []string
	var workerID, failedWorkerID string
	for _, providerID := range []string{"user-job", "admin-job", "drama-job", "failed-drama-job"} {
		task, err := svc.CreateTask(userID, CreateTaskRequest{Type: "canvas_video", Prompt: providerID, Input: map[string]any{"mode": "video", "config": map[string]any{"channelId": channel.ID, "model": sku.ModelKey}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Model(task).Updates(map[string]any{"status": model.TaskStatusFailed, "provider_request_id": providerID, "error": "声明式协议已完成但没有返回结果"}).Error; err != nil {
			t.Fatal(err)
		}
		log := model.ApiCallLog{ID: newID(), TaskID: task.ID, ChannelID: channel.ID, UserID: userID, Capability: "video", RequestKind: "create", Method: "POST", ProviderRequestID: providerID}
		if err := db.Create(&log).Error; err != nil {
			t.Fatal(err)
		}
		if providerID == "failed-drama-job" {
			failedWorkerID = task.ID
			continue
		}
		if providerID == "drama-job" {
			workerID = task.ID
			continue
		}
		logIDs, taskIDs = append(logIDs, log.ID), append(taskIDs, task.ID)
	}
	updated := install("2.0.2", "/changed/{{taskId}}", "response.metadata.url")
	modelRequest.ProtocolRelease, modelRequest.ExpectedUpdatedAt, modelRequest.ExpectedPriceVersion = updated.SHA256, sku.UpdatedAt, sku.PriceVersion
	if _, err := svc.SaveAdminChannelModel(admin, channel.ID, sku.ID, modelRequest); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueryFailedVideoTask(t.Context(), "different-owner", taskIDs[0]); err == nil {
		t.Fatal("another owner recovered the task")
	}
	for range 2 {
		result, err := svc.QueryFailedVideoTask(t.Context(), userID, taskIDs[0])
		if err != nil || !result.Recovered || !result.BillingSettled {
			t.Fatalf("user recovery: %+v, %v", result, err)
		}
	}
	duplicate := model.ApiCallLog{ID: newID(), TaskID: taskIDs[1], ChannelID: channel.ID, UserID: userID, Capability: "video", RequestKind: "create", Method: "INTERNAL", ProviderRequestID: "admin-job"}
	if err := db.Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	logIDs = append(logIDs, duplicate.ID)
	batch, err := svc.AdminBatchQueryFailedVideoTasks(t.Context(), admin, logIDs)
	if err != nil || batch.Success != len(taskIDs) || batch.Skipped != 1 {
		t.Fatalf("batch recovery: %+v, %v", batch, err)
	}
	for _, id := range taskIDs {
		stored, err := svc.repo.Task(id)
		if err != nil {
			t.Fatal(err)
		}
		var output struct{ Video struct{ ResourceID string } }
		if err := json.Unmarshal([]byte(stored.ResultJSON), &output); err != nil || output.Video.ResourceID == "" || stored.Status != model.TaskStatusSucceeded || !strings.Contains(stored.ProtocolBindingJSON, old.SHA256) {
			t.Fatalf("expected a stored video on the original task %s: %v", id, err)
		}
	}
	worker, err := svc.repo.Task(workerID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.requeueDramaSegmentRecovery(svc.repo, worker, false); err != nil || !ok {
		t.Fatalf("queue lookup: %v, %v", ok, err)
	}
	for i := range 2 {
		claimed, err := svc.repo.ClaimNextTask("lookup", time.Minute)
		if err != nil || claimed == nil || claimed.ID != workerID {
			t.Fatalf("claim %d: %+v %v", i, claimed, err)
		}
		if err = svc.taskWorker().processClaimedTask(claimed, nil); err != nil {
			t.Fatal(err)
		}
		worker, err = svc.repo.Task(workerID)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			b, ok := lookupBudget(worker)
			if !ok || b.reads != 1 || worker.NextPollAt == nil {
				t.Fatalf("lost lookup budget or schedule: %+v", worker)
			}
			if err = db.Model(worker).Update("next_poll_at", nil).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if worker.Status != model.TaskStatusSucceeded || !strings.Contains(worker.ResultJSON, "resourceId") || polls.Load() != 4 || downloads.Load() != 3 {
		t.Fatalf("worker delivery %s %s, %d polls, %d downloads", worker.Status, worker.ResultJSON, polls.Load(), downloads.Load())
	}
	failed, err := svc.repo.Task(failedWorkerID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.requeueDramaSegmentRecovery(svc.repo, failed, false); err != nil || !ok {
		t.Fatalf("queue expected upstream failure: %v %v", ok, err)
	}
	claimed, err := svc.repo.ClaimNextTask("terminal", time.Minute)
	if err != nil || claimed == nil || claimed.ID != failedWorkerID {
		t.Fatalf("claim terminal: %+v %v", claimed, err)
	}
	_ = svc.taskWorker().processClaimedTask(claimed, nil)
	failed, err = svc.repo.Task(failedWorkerID)
	if err != nil {
		t.Fatal(err)
	}
	known, err := svc.dramaSegmentHasOriginalRecord(svc.repo, failed)
	if err != nil || known || failed.Status != model.TaskStatusFailed || svc.canRecoverDramaSegmentTask(failed, true) || polls.Load() != 5 || downloads.Load() != 3 {
		t.Fatalf("terminal task %+v, known %t, err %v", failed, known, err)
	}
}

func TestProviderTaskRecoveryContextSurvivesClientCancellation(t *testing.T) {
	type contextKey string
	parent, cancelParent := context.WithCancel(context.WithValue(context.Background(), contextKey("trace"), "trace-1"))
	cancelParent()

	recovery, cancelRecovery := providerTaskRecoveryContext(parent)
	defer cancelRecovery()
	if recovery.Err() != nil {
		t.Fatalf("recovery context inherited cancellation: %v", recovery.Err())
	}
	if recovery.Value(contextKey("trace")) != "trace-1" {
		t.Fatal("recovery context did not preserve request values")
	}
	if _, ok := recovery.Deadline(); !ok {
		t.Fatal("recovery context has no bounded deadline")
	}
}

func TestSettleRecoveredBillingIsIdempotent(t *testing.T) {
	tests := []struct {
		name        string
		status      model.BillingStatus
		wantSettle  int
		wantRestore int
	}{
		{name: "settled", status: model.BillingStatusSettled},
		{name: "running", status: model.BillingStatusRunning, wantSettle: 1},
		{name: "refunded", status: model.BillingStatusRefunded, wantRestore: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &taskBillingRepositoryStub{order: &model.BillingOrder{Status: tt.status}}
			svc := &Service{taskBillingCoordinator: newTaskBillingCoordinator(repo)}
			if err := svc.settleRecoveredBilling(&model.Task{BillingOrderID: "order-1"}, "provider-1"); err != nil {
				t.Fatalf("settleRecoveredBilling() error = %v", err)
			}
			if got := len(repo.settleCalls); got != tt.wantSettle {
				t.Fatalf("settle calls = %d, want %d", got, tt.wantSettle)
			}
			if got := len(repo.restoreCalls); got != tt.wantRestore {
				t.Fatalf("restore calls = %d, want %d", got, tt.wantRestore)
			}
		})
	}
}

func TestDownloadRemoteResourceEnforcesVideoImportBounds(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("ALL_PROXY", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("12345"))
			return
		}
		w.Header().Set("Content-Type", "video/mp4; charset=binary")
		_, _ = w.Write([]byte("video"))
	}))
	defer server.Close()

	payload, err := downloadRemoteResource(server.URL+"/video.mp4", 16)
	if err != nil {
		t.Fatalf("downloadRemoteResource() error = %v", err)
	}
	if payload.mimeType != "video/mp4" || string(payload.data) != "video" {
		t.Fatalf("payload = %#v, want video/mp4 body", payload)
	}
	if _, err := downloadRemoteResource(server.URL+"/large", 5); err == nil || !strings.Contains(err.Error(), "远程资源必须小于") {
		t.Fatalf("oversized download error = %v", err)
	}
	if _, err := downloadRemoteResource("file:///tmp/video.mp4", 16); err == nil {
		t.Fatal("downloadRemoteResource() accepted a non-http URL")
	}
}

func TestAdminVideoRecoveryRequiresAdmin(t *testing.T) {
	service := &Service{}
	methods := map[string]func(*model.User) error{
		"query": func(actor *model.User) error {
			_, err := service.AdminQueryFailedVideoTask(context.Background(), actor, "log-1", "provider-1")
			return err
		},
		"url": func(actor *model.User) error {
			_, err := service.AdminRecoverVideoByURL(context.Background(), actor, "log-1", "https://example.com/video.mp4", "provider-1")
			return err
		},
		"batch": func(actor *model.User) error {
			_, err := service.AdminBatchQueryFailedVideoTasks(context.Background(), actor, []string{"log-1"})
			return err
		},
	}
	actors := map[string]*model.User{
		"anonymous":     nil,
		"ordinary user": {Role: model.UserRoleUser},
	}
	for actorName, actor := range actors {
		for methodName, invoke := range methods {
			t.Run(actorName+"/"+methodName, func(t *testing.T) {
				if err := invoke(actor); err == nil {
					t.Fatalf("recovery method %q accepted %s actor", methodName, actorName)
				}
			})
		}
	}
}

func TestRetryableProtocolMediaDownload(t *testing.T) {
	for _, err := range []error{
		errors.New("net/http: TLS handshake timeout"),
		errors.New("read: connection reset by peer"),
		errors.New("unexpected EOF"),
	} {
		if !retryableProtocolMediaDownload(err) {
			t.Fatalf("retryableProtocolMediaDownload(%v) = false", err)
		}
	}
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, errors.New("HTTP 404")} {
		if retryableProtocolMediaDownload(err) {
			t.Fatalf("retryableProtocolMediaDownload(%v) = true", err)
		}
	}
}
