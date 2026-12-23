package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

func TestVideoRecoveryBindingRollsBackWithDelivery(t *testing.T) {
	s, db := newMediaRecoveryTestService(t)
	order := videoPollOrder()
	order.Status, order.TaskID = model.BillingStatusRefunded, "task"
	seedVideoSettlement(t, db, order)
	task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", Status: model.TaskStatusFailed, BillingOrderID: order.ID, ProviderRequestID: "old"}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	selectRecoveredVideoRequest(&task, "old", "new")
	task.Status = model.TaskStatusSucceeded
	failed := errors.New("registration failed")
	err := s.repo.SaveTaskCompletionWithRegistration(&task, model.TaskStatusFailed, nil, func(tx *repository.Repository) error {
		current, err := tx.BillingOrder(order.ID)
		if err != nil || current.RecoveredVideoRequestID != "new" {
			t.Fatalf("missing binding inside transaction: %+v %v", current, err)
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	got, err := s.repo.BillingOrder(order.ID)
	if err != nil || got.RecoveredVideoRequestID != "" || got.Status != model.BillingStatusRefunded {
		t.Fatalf("order not rolled back: %+v %v", got, err)
	}
	original, err := s.repo.Task(task.ID)
	if err != nil || original.Status != model.TaskStatusFailed || original.ProviderRequestID != "old" {
		t.Fatalf("task not rolled back: %+v %v", original, err)
	}
}

func TestVideoRecoveryRejectsConflictingReceiptBeforeDownload(t *testing.T) {
	allowLoopbackProviderTest(t)
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other.mp4" {
			downloads.Add(1)
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"T1","status":"succeeded","data":{"id":"other","video_url":"http://%s/other.mp4","usage":{"completion_tokens":40}}}`, r.Host)
	}))
	defer server.Close()
	for _, plugin := range []string{"volcengine-ark-seedance", "volcengine-ark-seedance-25"} {
		adapter := loadOfficialProtocolAdapterForTest(t, plugin+".yingce-plugin")
		input := canvasGenerationInput{Mode: "video", Config: providerConfig{BaseURL: server.URL, APIKey: "test", Model: plugin, InterfaceType: adapter.Metadata().ID}}
		output, _, err := queryProtocolAdapterVideoTask(t.Context(), input, adapter, "T1")
		if err == nil || !strings.Contains(err.Error(), "不匹配") || output != nil || downloads.Load() != 0 {
			t.Fatalf("%s downloaded mismatched media: %d, %v", plugin, downloads.Load(), err)
		}
	}
}

func TestVideoCorrectedReceiptManualRetry(t *testing.T) {
	for _, tc := range []struct {
		name, oldID  string
		exact        bool
		charge, cost int64
	}{
		{"blank", "", false, 1500, 650},
		{"old", "old", false, 1500, 650},
		{"new-usage", "old", true, 1100, 485},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := videoPollOrder()
			o.Status, o.TaskID, o.ProviderRequestID = model.BillingStatusUncertain, "task", tc.oldID
			o.RecoveredVideoRequestID = "new"
			s, db := newMediaRecoveryTestService(t)
			seedVideoSettlement(t, db, o)
			log := model.ApiCallLog{ID: "log", UserID: o.UserID, TaskID: o.TaskID, BillingOrderID: o.ID, ProviderRequestID: tc.oldID, RequestKind: "create", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded", UsageAvailable: true, InputTokens: 10, OutputTokens: 30, VideoTokenKind: model.VideoTokensDetail}
			if err := db.Create(&log).Error; err != nil {
				t.Fatal(err)
			}
			if tc.exact {
				log.ID, log.ProviderRequestID, log.InputTokens, log.OutputTokens = "new-log", "new", 20, 45
				if err := db.Create(&log).Error; err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.resolveBillingOrder(&model.User{ID: "admin"}, o.ID, "settle", "核对更正后的任务")
			if err != nil || got.ProviderRequestID != "new" {
				t.Fatalf("wrong receipt: %+v, %v", got, err)
			}
			assertVideoReceiptCharge(t, s, o.ID, tc.charge, tc.cost)
		})
	}
}

func TestVideoURLRecoveryReceiptIdentity(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	coordinator, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom"))
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, orderID, requested string
		exact                    bool
		charge, cost             int64
	}{
		{"changed", "", "new", false, 1500, 650},
		{"changed-named-order", "old", "new", false, 1500, 650},
		{"changed-exact", "", "new", true, 1100, 485},
		{"other-task", "", "new", false, 0, 0},
		{"same", "", "old", false, 700, 310},
		{"unchanged", "", "", false, 700, 310},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := newMediaRecoveryTestService(t)
			s.coordinator = coordinator
			order := videoPollOrder()
			order.Status, order.ProviderRequestID, order.TaskID, order.ChannelID = model.BillingStatusRefunded, tc.orderID, "task", "channel"
			order.UserID = testGroupUserID(s)
			seedVideoSettlement(t, db, order)
			root := model.ApiCallLog{ID: "log", UserID: order.UserID, ChannelID: order.ChannelID, TaskID: order.TaskID, BillingOrderID: order.ID, RequestKind: "create", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded", Billable: true, UsageAvailable: true, InputTokens: 10, OutputTokens: 30, VideoTokenKind: model.VideoTokensDetail}
			if err := db.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			if tc.exact {
				poll := root
				poll.ID, poll.RequestKind, poll.ProviderRequestID, poll.InputTokens, poll.OutputTokens = "poll", "poll", "new", 20, 45
				if err := db.Create(&poll).Error; err != nil {
					t.Fatal(err)
				}
			}
			task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", Status: model.TaskStatusFailed, BillingOrderID: order.ID, ProviderRequestID: "old", InputJSON: `{"mode":"video"}`, Error: "download failed"}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			if tc.name == "other-task" {
				if err := db.Model(&order).Update("task_id", "other").Error; err != nil {
					t.Fatal(err)
				}
				if _, err := s.AdminRecoverVideoByURL(t.Context(), &model.User{ID: "admin", Role: model.UserRoleAdmin}, root.ID, server.URL+"/clip.mp4", tc.requested); err == nil || !strings.Contains(err.Error(), "归属") {
					t.Fatalf("unrelated billing order error=%v", err)
				}
				got, err := s.repo.BillingOrder(order.ID)
				if err != nil || got.Status != model.BillingStatusRefunded {
					t.Fatalf("unrelated order changed: %+v err=%v", got, err)
				}
				return
			}
			for range 2 {
				result, err := s.AdminRecoverVideoByURL(t.Context(), &model.User{ID: "admin", Role: model.UserRoleAdmin}, root.ID, server.URL+"/clip.mp4", tc.requested)
				if err != nil || !result.Recovered || !result.BillingSettled {
					t.Fatalf("recovery=%+v err=%v", result, err)
				}
				assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
				stored, err := s.repo.BillingOrder(order.ID)
				if err != nil || (stored.RecoveredVideoRequestID == "new") != (tc.requested == "new") {
					t.Fatalf("recovery binding=%+v err=%v", stored, err)
				}
			}
		})
	}
}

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
			state, _, err := parseProtocolPoll(t.Context(), poll, []byte(test.response), adapter, func(context.Context, protocol.PollContext, []byte) (protocol.PollResult, error) {
				called = true
				return protocol.PollResult{TaskID: test.reparsedID, Status: test.reparsedStatus, Result: &protocol.Result{Videos: []protocol.MediaReference{{URL: "https://media.example/reparsed.mp4"}}}}, nil
			})
			if called != test.wantReparse || (err != nil) != test.wantError || (called && protocolResultHasOutput("video", state.Result)) {
				t.Fatalf("reparsed=%t, state=%+v, err=%v", called, state, err)
			}
		})
	}
}

func TestVideoResultParserKeepsSelectedDuration(t *testing.T) {
	original := loadOfficialProtocolAdapterForTest(t, "seedance-videos-compatible.yingce-plugin")
	poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
	const video = "https://media.example/clip.mp4"
	body := []byte(`{"id":"T1","status":"completed","data":{"url":"` + video + `","usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}}}`)
	called := false
	state, receipt, err := parseProtocolPoll(t.Context(), poll, body, original, func(context.Context, protocol.PollContext, []byte) (protocol.PollResult, error) {
		called = true
		return protocol.PollResult{TaskID: poll.TaskID, Status: protocol.StatusSucceeded, Result: &protocol.Result{Videos: []protocol.MediaReference{{URL: video}}}}, nil
	})
	if err != nil || !called || selectedVideoURL(state.Result) != video || generatedVideoOutputSeconds(state.Result.Usage) != 4 || receipt == nil || receipt.url != video {
		t.Fatalf("called=%v result=%+v err=%v", called, state.Result, err)
	}
	if input, output, _ := videoTokenUsage(receipt.usage, receipt.ark); input != 10 || output != 30 {
		t.Fatalf("recovered usage=%d/%d", input, output)
	}
}

// 经过个人订单真实回查入口，核对失败、错单和成功成片对退款余额的影响。
func TestVideoRecoveryFailedGatewayKeepsRefund(t *testing.T) {
	const gateway = `{"id":"T1","status":200,"url":"VIDEO","data":{"task_id":"T1","url":"VIDEO?preview=1","status":"failed"}}`
	const prefix = `{"id":"T1","status":"completed","url":"VIDEO","data":[{"task_id":"T1","url":"VIDEO","usage":{"task_id":"T2","output_video_tokens":30}}`
	const failedPreview = `,"file":{"url":"VIDEO?preview=1","status":"failed"}`
	const main = `"result":{"url":"VIDEO"}}`
	const nested = `{"id":"T1","data":{"id":"T1","status":"completed",` + main
	const happy = "dashscope-happywan-video"
	const output = `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"},`
	const task = `"task":{"id":"T1",`
	const wrong = `"usage":{"task_id":"T2","output_video_tokens":30}`
	const valid = `"usage":{"task_id":"T1","output_video_tokens":30}`
	const pkg, channel = "newapi-video-generations-v1", "newapi-channel-2"
	const list = `{"task_id":"T1","status":"succeeded","data":[{"url":"VIDEO",`
	const second = `},{"url":"VIDEO?second=1"}]}`
	const http = `{"id":"T1","status":200,"data":{"id":"T1","status":"completed",` + main
	for _, tc := range []struct {
		name, pkg, provider, body string
		downloads                 int32
	}{
		{"gateway", "openai-videos", "newapi", gateway, 0},
		{"wrong-task", "openai-videos", "newapi", prefix + `]}`, 0},
		{"wrong-task-tag", "openai-videos", "newapi", prefix + `,{"label":"alternate"}]}`, 0},
		{"nested", "muse2api-video", "muse2api-video", nested + `}`, 1},
		{"nested-preview", "muse2api-video", "muse2api-video", nested + failedPreview + `}`, 1},
		{"outer-preview", "muse2api-video", "muse2api-video", `{"id":"T1","status":"completed","data":{"id":"T1",` + main + failedPreview + `}`, 1},
		{"http-preview", "muse2api-video", "muse2api-video", http + failedPreview + `}`, 1},
		{"http-alone", "muse2api-video", "muse2api-video", http + `}`, 1},
		{"happy-task-wrong", happy, happy, output + task + wrong + `}}`, 0},
		{"happy-top-wrong", happy, happy, output + wrong + `}`, 0},
		{"happy-task", happy, happy, output + task + valid + `}}`, 1},
		{"single-wrong", pkg, channel, list + wrong + `}]}`, 0},
		{"multiple-wrong", pkg, channel, list + wrong + second, 0},
		{"multiple", pkg, channel, list + valid + second, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkVideoRefundRecovery(t, tc.pkg, tc.provider, tc.body, tc.downloads, tc.downloads > 0, tc.name == "gateway")
		})
	}
}

// 内嵌成片无需 HTTP 下载。是否恢复、是否补扣都不能靠下载次数推断。
func TestVideoRecoveryInlineIdentity(t *testing.T) {
	const happy = "dashscope-happywan-video"
	const pkg, channel = "newapi-video-generations-v1", "newapi-channel-2"
	const start = `{"task_id":"T1","status":"succeeded",`
	const bill = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30}`
	const item = `{"url":"MAIN",` + bill + `}`
	for _, tc := range []struct {
		name, pkg, provider, body string
		otherDownloads            int32
	}{
		{"happy", happy, happy, `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"MAIN",` + bill + `}}`, 0},
		{"top", pkg, channel, start + `"url":"MAIN",` + bill + `}`, 0},
		{"single", pkg, channel, start + `"data":[` + item + `]}`, 0},
		{"first", pkg, channel, start + `"data":[` + item + `,{"url":"VIDEO?second=1"}]}`, 1},
		{"last", pkg, channel, start + `"data":[{"url":"VIDEO?second=1"},` + item + `]}`, 1},
		{"duplicate", pkg, channel, start + `"data":[{"url":"MAIN"},` + item + `]}`, 0},
	} {
		for _, medium := range []struct {
			name, address string
			downloads     int32
		}{
			{"url", "VIDEO", 1}, {"inline", testInlineVideo, 0},
		} {
			body := strings.ReplaceAll(tc.body, "MAIN", medium.address)
			t.Run(tc.name+"/"+medium.name+"/valid", func(t *testing.T) {
				n := tc.otherDownloads + int32(strings.Count(tc.body, "MAIN"))*medium.downloads
				checkVideoRefundRecovery(t, tc.pkg, tc.provider, body, n, true, false)
			})
			t.Run(tc.name+"/"+medium.name+"/wrong", func(t *testing.T) {
				wrong := strings.Replace(body, bill, strings.Replace(bill, "T1", "T2", 1), 1)
				checkVideoRefundRecovery(t, tc.pkg, tc.provider, wrong, 0, false, false)
			})
		}
	}
}

func checkVideoRefundRecovery(t *testing.T, pkg, provider, body string, wantDownloads int32, wantRecovery, pendingFirst bool) {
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
	var polls, downloads atomic.Int32
	path := "/v1/videos/T1"
	switch provider {
	case "dashscope-happywan-video":
		path = "/api/v1/tasks/T1"
	case "newapi-channel-2":
		path = "/v1/video/generations/T1"
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == path:
			writer.Header().Set("Content-Type", "application/json")
			response := body
			if polls.Add(1) == 1 && pendingFirst {
				response = strings.Replace(response, "failed", "processing", 1)
			}
			_, _ = writer.Write([]byte(strings.ReplaceAll(response, "VIDEO", "http://"+req.Host+"/clip.mp4")))
		case req.Method == http.MethodGet && req.URL.Path == "/clip.mp4":
			if req.URL.RawQuery != "" && req.URL.RawQuery != "second=1" {
				t.Error("downloaded failed preview")
			}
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
	content, err := os.ReadFile("../../../plugin-packages/" + pkg + ".yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	installed, err := svc.InstallPlugin(content, pkg+".yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.AdminAdjustCredits(admin, userID, AdminCreditAdjustmentRequest{AmountMicrocredits: 10_000_000, Note: "test"}); err != nil {
		t.Fatal(err)
	}
	modelRequest := ChannelModelRequest{
		ModelKey: "video", Protocol: provider, ProtocolRelease: installed.SHA256, Capability: "video",
		CapabilityConfig: DefaultModelCapabilityConfigForModel(provider, "video"),
		PriceTiers:       []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", UnitPriceMicrocredits: 1_000_000, PriceConfigured: true}},
	}
	sku, err := svc.SaveAdminChannelModel(admin, channel.ID, "", modelRequest)
	if err != nil {
		t.Fatal(err)
	}
	providerID := "T1"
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
	if err := svc.RefundBilling(task.BillingOrderID, "test failed upstream"); err != nil {
		t.Fatal(err)
	}
	wantPolls := int32(1)
	if pendingFirst {
		wantPolls++
		pending, err := svc.QueryFailedVideoTask(t.Context(), userID, task.ID)
		if err != nil || pending == nil || pending.ProviderStatus != string(protocol.StatusProcessing) || pending.Recovered || pending.BillingSettled || downloads.Load() != 0 {
			t.Errorf("pending=%+v downloads=%d err=%v", pending, downloads.Load(), err)
		}
	}
	result, queryErr := svc.QueryFailedVideoTask(t.Context(), userID, task.ID)
	account := model.CreditAccount{}
	if err := db.Where("user_id = ?", userID).First(&account).Error; err != nil {
		t.Fatal(err)
	}
	stored, err := svc.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	order, err := svc.repo.BillingOrder(task.BillingOrderID)
	if err != nil {
		t.Fatal(err)
	}
	if polls.Load() != wantPolls || account.ReservedMicrocredits != 0 {
		t.Fatalf("polls=%d reserved=%d", polls.Load(), account.ReservedMicrocredits)
	}
	if wantRecovery {
		if queryErr != nil || result == nil || !result.Recovered || !result.BillingSettled || downloads.Load() != wantDownloads || stored.Status != model.TaskStatusSucceeded || order.Status != model.BillingStatusSettled || account.AvailableMicrocredits != 9_000_000 {
			t.Fatalf("recovery=%+v task=%s order=%s available=%d downloads=%d err=%v", result, stored.Status, order.Status, account.AvailableMicrocredits, downloads.Load(), queryErr)
		}
		return
	}
	if queryErr == nil || result != nil || downloads.Load() != 0 || stored.Status != model.TaskStatusFailed || order.Status != model.BillingStatusRefunded || account.AvailableMicrocredits != 10_000_000 {
		t.Fatalf("task=%s order=%s available=%d reserved=%d downloads=%d err=%v", stored.Status, order.Status, account.AvailableMicrocredits, account.ReservedMicrocredits, downloads.Load(), queryErr)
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
	var polls, downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, "/v1/original/"):
			polls.Add(1)
			writer.Header().Set("Content-Type", "application/json")
			id := strings.TrimPrefix(req.URL.Path, "/v1/original/")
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
	for _, providerID := range []string{"user-job", "admin-job"} {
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
	if polls.Load() != 2 || downloads.Load() != 2 {
		t.Fatalf("%d polls, %d downloads for two distinct jobs", polls.Load(), downloads.Load())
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
