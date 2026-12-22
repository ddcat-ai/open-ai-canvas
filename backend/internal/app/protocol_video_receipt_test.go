package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
)

func TestVideoProtocolSelectedTaskUsage(t *testing.T) {
	adapter := loadOfficialProtocolAdapterForTest(t, "seedance-v2-gateway.yingce-plugin")
	const detail = `,"usage":{"input_video_tokens":10,"output_video_tokens":30}`
	for _, tc := range []struct {
		name, prefix, taskUsage string
		charge, cost            int64
	}{
		{"direct", "", detail, 700, 310},
		{"empty", `"usage":{},`, detail, 700, 310},
		{"envelope-total", `"usage":{"total_tokens":200},`, detail, 700, 310},
		{"http-status", `"status":200,`, detail, 700, 310},
		{"conflicting-detail", `"usage":{"input_video_tokens":22,"output_video_tokens":55},`, detail, 700, 310},
		{"missing-task-usage", `"usage":{"total_tokens":200},`, "", 1500, 650},
		{"metadata", `"usage":{"total_tokens":200},`, `,"metadata":{"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, 700, 310},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{` + tc.prefix + `"task":{"id":"T1","status":"succeeded","outputs":["https://example.org/video.mp4"]` + tc.taskUsage + `}}`)
			result, err := adapter.ParsePoll(t.Context(), protocol.PollContext{TaskID: "T1"}, body)
			if err != nil || result.Result == nil || result.Status != protocol.StatusSucceeded {
				t.Fatalf("status=%s err=%v", result.Status, err)
			}
			s, order, root := videoUsagePollFixture(t)
			poll := model.ApiCallLog{TaskID: root.TaskID, BillingOrderID: order.ID, RequestKind: "poll", ProviderRequestID: "T1", Capability: "video", Status: model.ApiCallStatusSucceeded, CreatedAt: time.Now()}
			s.enrichProviderCallLog(&poll, body, result.Result)
			poll.ProviderStatus = firstNonEmpty(poll.ProviderStatus, string(result.Status))
			if merged, err := s.mergeAsyncMediaAPICallLog(poll); !merged || err != nil {
				t.Fatalf("merged=%v err=%v", merged, err)
			}
			if err := s.SettleBilling(order.ID, "T1"); err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
		})
	}
}

func TestVideoProtocolSingleTaskTokenUsage(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	coordinator, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	const arkPath = "/api/v3/contents/generations/tasks/T1"
	const ark = "volcengine-ark-seedance"
	const nested = `{"data":{"id":"T1","status":"succeeded","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}}`
	for _, tc := range []struct {
		name, plugin, path, body string
		charge, cost             int64
	}{
		{"top", ark, arkPath, `{"id":"T1","status":"succeeded","content":{"video_url":"https://example.org/a.mp4"},"usage":{"completion_tokens":40}}`, 600, 260},
		{"nested", ark, arkPath, nested, 600, 260},
		{"nested-25", ark + "-25", arkPath, nested, 600, 260},
		{"empty-envelope", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{},"data":`, 1), 600, 260},
		{"metadata-envelope", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{"duration":4},"data":`, 1), 600, 260},
		{"mapped-zero", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{"input_video_tokens":0,"output_video_tokens":0},"data":`, 1), 0, 0},
		{"mapped-invalid", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{"completion_tokens":-1},"data":`, 1), 1500, 650},
		{"other-task", ark, arkPath, strings.Replace(nested, "T1", "other", 1), 0, 0},
		{"other-nested-task", ark, arkPath, `{"id":"T1","status":"succeeded","data":{"id":"other","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}}`, 1500, 650},
		{"pending-nested-task", ark, arkPath, `{"id":"T1","status":"succeeded","data":{"id":"T1","status":"processing","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}}`, 1500, 650},
		{"malformed", ark, arkPath, strings.Replace(nested, ":40", ":40.5", 1), 1500, 650},
		{"zero-detail", ark, arkPath, strings.Replace(nested, `"completion_tokens":40`, `"input_video_tokens":0,"output_video_tokens":0`, 1), 0, 0},
		{"duration-only-mapping", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, 700, 310},
		{"dimensions-only-mapping", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","width":1280,"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, 700, 310},
		{"happywan", "dashscope-happywan-video", "/api/v1/tasks/T1", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"https://example.org/a.mp4"},"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}}`, 700, 310},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := loadOfficialProtocolAdapterForTest(t, tc.plugin+".yingce-plugin")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != tc.path {
					t.Errorf("unexpected path %s", req.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			s, db := newMediaRecoveryTestService(t)
			s.coordinator = coordinator
			order := videoPollOrder()
			order.TaskID = "task"
			seedVideoSettlement(t, db, order)
			task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", BillingOrderID: order.ID, Status: model.TaskStatusRunning}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			root := model.ApiCallLog{ID: "log", TaskID: task.ID, UserID: task.UserID, BillingOrderID: order.ID, ProviderRequestID: "T1", RequestKind: "create", Capability: "video", Status: model.ApiCallStatusSucceeded}
			if err := db.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			input := canvasGenerationInput{Mode: "video", Config: providerConfig{BaseURL: server.URL, APIKey: "test", Model: tc.plugin, InterfaceType: tc.plugin}}
			result, err := pollProtocolTask(withProviderAnalytics(t.Context(), s, task), input.Config, adapter, protocolRequestFromInput(input), "T1")
			if err := db.First(&root, "id = ?", root.ID).Error; err != nil || root.PollCount != 1 {
				t.Fatalf("polls=%d err=%v", root.PollCount, err)
			}
			if tc.name == "other-task" {
				if err == nil || root.UsageAvailable {
					t.Fatalf("mismatched task accepted: usage=%v err=%v", root.UsageAvailable, err)
				}
				return
			}
			if err != nil || result.Result == nil || result.Status != protocol.StatusSucceeded {
				t.Fatalf("status=%s err=%v", result.Status, err)
			}
			if err := s.SettleBilling(order.ID, "T1"); err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
		})
	}
}

func TestKlingDetachedPollingKeepsCreationReceipt(t *testing.T) {
	for _, withUsage := range []bool{false, true} {
		t.Run(map[bool]string{false: "no-usage", true: "selected-usage"}[withUsage], func(t *testing.T) { testKlingDetachedReceipt(t, withUsage) })
	}
}

func testKlingDetachedReceipt(t *testing.T, withUsage bool) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	service, db := newMediaRecoveryTestService(t)
	coordinator, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	service.coordinator = coordinator
	adapter := loadOfficialProtocolAdapterForTest(t, "kling-v4-official.yingce-plugin")
	const id = "upstream-generation"
	const created = `{"code":0,"request_id":"trace-create","data":{"id":"upstream-generation","status":"submitted"}}`
	posts, gets := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == "POST" && req.URL.Path == "/text-to-video/kling-4.0":
			posts++
			_, _ = w.Write([]byte(created))
		case req.Method == "GET" && req.URL.Path == "/tasks" && req.URL.Query().Get("task_ids") == id:
			gets++
			if gets == 1 {
				_, _ = w.Write([]byte(`{"code":0,"request_id":"trace-poll-a","data":[{"id":"other","status":"failed"},{"id":"upstream-generation","status":"processing"}],"usage":{"total_tokens":123}}`))
				return
			}
			usage := ""
			if withUsage {
				usage = `"usage":{"input_video_tokens":10,"output_video_tokens":30},`
			}
			_, _ = w.Write([]byte(`{"code":0,"request_id":"trace-poll-b","usage":{"total_tokens":999},"data":[{"id":"other","status":"succeeded","usage":{"total_tokens":888}},{"id":"upstream-generation","status":"succeeded",` + usage + `"outputs":[{"type":"video","url":"https://cdn.example.org/video.mp4"}]}]}`))
		default:
			t.Errorf("unexpected %s %s", req.Method, req.URL)
			http.NotFound(w, req)
		}
	}))
	defer server.Close()
	input := canvasGenerationInput{Mode: "video", Prompt: "街道全景", Config: providerConfig{BaseURL: server.URL, APIKey: "test", Model: "kling-4.0", InterfaceType: "kling-v4-official"}}
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	task := model.Task{ID: newID(), UserID: "local-user", Type: "canvas_video", StartedAt: &start, Status: model.TaskStatusRunning, InputJSON: string(encoded), BillingOrderID: newID()}
	order := videoPollOrder()
	order.ID, order.UserID, order.TaskID = task.BillingOrderID, task.UserID, task.ID
	seedVideoSettlement(t, db, order)
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		stored, err := service.repo.Task(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, runErr := runProtocolAdapterTaskWithPolicy(withProviderAnalytics(t.Context(), service, *stored), input, adapter, fastVideoPollPolicy())
		var pending providerStatePendingError
		if !errors.As(runErr, &pending) || !pending.Detached || pending.TaskID != id {
			t.Fatalf("pending: %v", runErr)
		}
		stored, err = service.repo.Task(task.ID)
		if err != nil || stored.ProviderRequestID != id || !service.shouldDeferProviderTask(*stored, string(encoded), runErr) {
			t.Fatalf("cannot resume original receipt: %v; stored=%+v", err, stored)
		}
	}
	stored, err := service.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := pollProtocolTask(withProviderAnalytics(t.Context(), service, *stored), input.Config, adapter, protocolRequestFromInput(input), stored.ProviderRequestID)
	if err != nil || state.Status != protocol.StatusSucceeded || state.Result == nil || len(state.Result.Videos) != 1 || posts != 1 || gets != 2 {
		t.Fatalf("result=%v err=%v, POST=%d GET=%d", state, err, posts, gets)
	}
	updated, err := service.repo.BillingOrder(order.ID)
	if err != nil || updated.ProviderRequestID != id {
		t.Fatalf("order=%+v err=%v", updated, err)
	}
	var root model.ApiCallLog
	if err := db.First(&root, "task_id = ? AND request_kind = 'create'", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if withUsage {
		if !root.UsageAvailable || root.InputTokens != 10 || root.OutputTokens != 30 || root.VideoTokenKind != model.VideoTokensDetail {
			t.Fatalf("wrong selected usage: %s %d/%d", root.VideoTokenKind, root.InputTokens, root.OutputTokens)
		}
	} else if root.UsageAvailable || root.OutputTokens != 0 || root.VideoTokenKind != "" {
		t.Fatalf("processing usage leaked into final log: %s %d", root.VideoTokenKind, root.OutputTokens)
	}
	if root.ProviderRequestID != id || root.PollCount != 2 || root.ProviderStatus != "succeeded" || !strings.Contains(root.ResponseBody, "trace-create") || strings.Contains(root.ResponseBody, "trace-poll") {
		t.Fatalf("root=%+v", root)
	}
	if err := service.SettleBilling(order.ID, id); err != nil {
		t.Fatal(err)
	}
	settled, err := service.repo.BillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	charge, cost := int64(1500), int64(650)
	if withUsage {
		charge, cost = 700, 310
	}
	expense, err := billingCreditCost(*settled)
	if err != nil || expense == nil || *expense != cost || settled.ActualAmountMicrocredits != charge {
		t.Fatalf("settled charge=%d cost tokens=%d/%d want=%d/%d err=%v", settled.ActualAmountMicrocredits, settled.CostVideoInputTokens, settled.CostVideoOutputTokens, charge, cost, err)
	}
}

func TestProtocolCreateIDUsesDeclaredMeaningOfRequestID(t *testing.T) {
	allowLoopbackProviderTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"request_id":"upstream-id"}`))
	}))
	defer server.Close()
	for _, tc := range []struct{ plugin, model, expected string }{{"fal-queue-video", "model", "upstream-id"}, {"kling-v4-official", "kling-4.0", ""}} {
		adapter := loadOfficialProtocolAdapterForTest(t, tc.plugin+".yingce-plugin")
		input := canvasGenerationInput{Mode: "video", Prompt: "全景", Config: providerConfig{BaseURL: server.URL, APIKey: "test", Model: tc.model, InterfaceType: tc.plugin}}
		request := protocolRequestFromInput(input)
		spec, err := adapter.BuildCreate(t.Context(), protocol.RequestContext{Request: request})
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := submitProtocolMediaTask(t.Context(), input, adapter, request, spec)
		if err != nil || receipt.TaskID != tc.expected || (tc.expected == "" && receipt.Status != protocol.StatusFailed) {
			t.Fatalf("%s: %+v err=%v", tc.plugin, receipt, err)
		}
	}
}

func TestKlingSingleImageFollowsDeclaredCanvasMode(t *testing.T) {
	adapter := loadOfficialProtocolAdapterForTest(t, "kling-v4-official.yingce-plugin")
	for _, tc := range []struct{ operation, role, want string }{
		{"image_to_video", "", "/image-to-video/kling-4.0"},
		{"reference_to_video", "", "/omni-video/kling-4.0"},
		{"reference_to_video", "reference", "/omni-video/kling-4.0"},
		{"", "reference_image", "/omni-video/kling-4.0"},
	} {
		input := canvasGenerationInput{Mode: "video", Prompt: "全景", Config: providerConfig{Model: "kling-4.0"}, Metadata: map[string]any{"videoOperation": tc.operation}, ReferenceImages: []providerMedia{{ID: "image", Role: tc.role, URL: "https://media.example.org/frame.jpg", MimeType: "image/jpeg", Bytes: 10000, Width: 1280, Height: 720}}}
		spec, err := adapter.BuildCreate(t.Context(), protocol.RequestContext{Request: protocolRequestFromInput(input)})
		if err != nil || spec.Path != tc.want {
			t.Fatalf("mode=%q role=%q: %s, %v", tc.operation, tc.role, spec.Path, err)
		}
	}
}

func TestWanWorkbenchReferencesReachOfficialAdapter(t *testing.T) {
	adapter := loadOfficialProtocolAdapterForTest(t, "dashscope-wan3-video.yingce-plugin")
	input := canvasGenerationInput{
		Mode: "video", Prompt: "全景", Config: providerConfig{Model: "wan3.0-video"},
		Metadata:        map[string]any{"videoEditOperation": "reference_to_video"},
		ReferenceImages: []providerMedia{{URL: "https://media.example.org/image.jpg", Role: "reference"}},
		ReferenceVideos: []providerMedia{{URL: "https://media.example.org/video.mp4", Role: "reference"}},
		ReferenceAudios: []providerMedia{{URL: "https://media.example.org/audio.mp3", Role: "reference"}},
	}
	request := protocolRequestFromInput(input)
	if _, err := adapter.BuildCreate(t.Context(), protocol.RequestContext{Request: request}); err != nil {
		t.Fatal(err)
	}
	if request.Images[0].Role != "reference_image" || request.Videos[0].Role != "reference_video" || request.Audios[0].Role != "reference_audio" {
		t.Fatalf("roles: %s, %s, %s", request.Images[0].Role, request.Videos[0].Role, request.Audios[0].Role)
	}
}

func TestProviderTaskWaitBoundary(t *testing.T) {
	start := time.Now()
	task := model.Task{StartedAt: &start}
	if providerTaskWaitExpired(task, start.Add(15*time.Second)) || providerTaskWaitExpired(task, start.Add(detachedProviderTaskMaxAge-time.Nanosecond)) || !providerTaskWaitExpired(task, start.Add(detachedProviderTaskMaxAge)) {
		t.Fatal("wrong 48h deadline")
	}
}

func TestKlingChannelExampleImportsDisabled(t *testing.T) {
	service, _ := newChannelModelTestService(t)
	service.dataDir = channelTestDataDir(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "kling-v4-official", "config", "kling-v4-channels-CN.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload SystemChannelExport
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	result, err := service.ImportSystemChannels(&model.User{ID: "admin", Role: model.UserRoleAdmin}, payload)
	if err != nil || result.SavedModels != 2 || len(result.CreatedChannels) != 1 || len(result.Errors) != 0 {
		t.Fatalf("import=%+v err=%v", result, err)
	}
	channels, err := service.repo.SystemChannels(true)
	if err != nil || len(channels) != 1 || channels[0].Enabled || channels[0].APIKey != "" {
		t.Fatalf("expected one unconfigured disabled channel, err=%v", err)
	}
}
