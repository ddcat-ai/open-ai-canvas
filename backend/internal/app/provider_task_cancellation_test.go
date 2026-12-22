package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func TestVideoCancelQueryReceiptIsolation(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	coordinator, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, first  string
		retry        bool
		charge, cost int64
	}{
		{"wrong", `{"id":"other","status":"succeeded","usage":{"completion_tokens":40}}`, true, 1500, 650},
		{"wrong-empty-array", `{"id":"other","data":[],"status":"succeeded","usage":{"completion_tokens":40}}`, true, 1500, 650},
		{"wrong-empty-refund", `{"id":"other","data":[],"status":"cancelled"}`, true, 1500, 650},
		{"wrong-nonempty-refund", `{"id":"other","data":[{"url":"media"}],"status":"cancelled"}`, true, 1500, 650},
		{"empty-single", `{"id":"T1","data":[],"status":"succeeded","usage":{"completion_tokens":40}}`, false, 600, 260},
		{"nested-wrong", `{"data":{"id":"other","status":"succeeded","usage":{"completion_tokens":40}}}`, true, 1500, 650},
		{"outer-wrong", `{"id":"other","data":{"id":"T1","status":"succeeded","usage":{"completion_tokens":40}}}`, true, 1500, 650},
		{"alias-wrong", `{"id":"T1","taskId":"other","status":"succeeded","usage":{"completion_tokens":40}}`, true, 1500, 650},
		{"foreign-usage", `{"id":"T1","status":"succeeded","usage":{"task_id":"T2","completion_tokens":40,"output_video_duration":7}}`, true, 1500, 650},
		{"gemini-foreign-usage", `{"name":"operations/T1","done":true,"response":{"usage":{"taskId":"operations/T2","total_tokens":40}}}`, true, 1500, 650},
		{"pending", `{"id":"T1","status":"running","usage":{"completion_tokens":40}}`, true, 1500, 650},
		{"missing-status", `{"id":"T1","usage":{"completion_tokens":40}}`, true, 1500, 650},
		{"gemini-pending", `{"name":"operations/T1","done":false,"usage":{"total_tokens":40}}`, true, 1500, 650},
		{"gemini-missing-done", `{"name":"operations/T1","usage":{"total_tokens":40}}`, true, 1500, 650},
		{"gemini-invalid-name", `{"name":1,"done":true,"usage":{"total_tokens":40}}`, true, 1500, 650},
		{"gemini-response", `{"name":"operations/T1","done":true,"response":{"usage":{"total_tokens":40}}}`, false, 600, 260},
		{"gemini-wrong", `{"name":"operations/WRONG","done":true,"usage":{"total_tokens":40}}`, true, 1500, 650},
		{"gemini-wrong-cancel", `{"name":"operations/WRONG","done":true,"error":{"code":1}}`, true, 1500, 650},
		{"gemini-completed", `{"name":"operations/T1","done":true,"usage":{"total_tokens":40}}`, false, 600, 260},
		{"completed", `{"id":"T1","status":"completed","usage":{"completion_tokens":40}}`, false, 600, 260},
		{"nested", `{"id":"T1","data":{"status":"succeeded","usage":{"completion_tokens":40}}}`, false, 600, 260},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			id, provider, retryBody := "T1", "volcengine-ark-video", `{"id":"T1","status":"succeeded"}`
			if strings.HasPrefix(tc.name, "gemini-") {
				id, provider, retryBody = "operations/T1", "gemini-veo", `{"name":"operations/T1","done":true}`
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					_, _ = w.Write([]byte(tc.first))
					return
				}
				_, _ = w.Write([]byte(retryBody))
			}))
			defer server.Close()
			s, db := newMediaRecoveryTestService(t)
			s.coordinator = coordinator
			order := videoPollOrder()
			order.TaskID, order.ProviderRequestID = "task", id
			seedVideoSettlement(t, db, order)
			input := canvasGenerationInput{Mode: "video", Config: providerConfig{BaseURL: server.URL + "/api/v3", APIKey: "test", InterfaceType: provider, Model: "m"}}
			task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", Status: model.TaskStatusCancelled, ProviderRequestID: order.ProviderRequestID, BillingOrderID: order.ID, ProviderCancelStatus: model.ProviderCancelStatusRequested, InputJSON: mustJSON(input)}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.reconcileProviderCancellation(t.Context(), &task); err != nil {
				t.Fatal(err)
			}
			if tc.retry {
				got, err := s.repo.BillingOrder(order.ID)
				if err != nil || got.Status != model.BillingStatusRunning {
					t.Fatalf("premature settlement: %+v, %v", got, err)
				}
				var log model.ApiCallLog
				if err := db.First(&log, "billing_order_id = ? AND request_kind = ?", order.ID, "cancel-query").Error; err != nil || log.UsageAvailable || log.OutputTokens != 0 {
					t.Errorf("invalid receipt available=%v tokens=%d err=%v", log.UsageAvailable, log.OutputTokens, err)
				}
				if err := s.reconcileProviderCancellation(t.Context(), &task); err != nil {
					t.Fatal(err)
				}
			}
			assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
		})
	}
}

func TestVideoCancellationCompletedBeforeCancel(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	for _, tc := range []struct {
		name, usage  string
		charge, cost int64
	}{
		{"shorter", `{"output_video_duration":3.6,"duration":13.6}`, 900, 540},
		{"longer", `{"output_video_duration":6.2}`, 1170, 720},
		{"retry", `{"output_video_duration":6.2}`, 1170, 720},
		{"fixed-sale", `{"output_video_duration":3.6}`, 90, 540},
		{"fixed-both", `{"output_video_duration":3.6}`, 90, 60},
		{"unbilled-reference", `{"output_video_duration":3.6}`, 450, 540},
		{"missing", `{"duration":13.6}`, 990, 600},
		{"invalid", `{"output_video_duration":"4"}`, 990, 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v3/contents/generations/tasks/upstream" {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write([]byte(`{"data":{"id":"upstream","status":"succeeded","usage":` + tc.usage + `}}`))
			}))
			defer server.Close()
			s, db := newMediaRecoveryTestService(t)
			coordinator, err := platform.NewCoordinator("sqlite")
			if err != nil {
				t.Fatal(err)
			}
			s.coordinator = coordinator
			order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", ProviderRequestID: "upstream", Status: model.BillingStatusRunning, Capability: "video", BillingMode: "per_second", MultiplierBasisPoints: 10000, Quantity: 15, AmountMicrocredits: 990, VideoInputSeconds: 10, VideoInputUnitPriceMicrocredits: 54, UnitPriceMicrocredits: 90, ReferenceVideoCount: 1, ReferenceVideoBilled: true}
			order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoUnitPriceMicrocredits: 30, UnitPriceMicrocredits: 60}
			order.CostBillingMode, order.CostQuantity, order.CostVideoInputSeconds = "per_second", 5, 10
			switch tc.name {
			case "fixed-sale", "fixed-both":
				order.BillingMode, order.Quantity, order.AmountMicrocredits = "fixed_request", 1, 90
				order.ReferenceVideoBilled, order.VideoInputSeconds = false, 0
				if tc.name == "fixed-both" {
					order.CostBillingMode, order.CostQuantity, order.CostVideoInputSeconds = "fixed_request", 1, 0
				}
			case "unbilled-reference":
				order.Quantity, order.AmountMicrocredits = 5, 450
				order.ReferenceVideoBilled, order.VideoInputSeconds = false, 0
			}
			seedVideoSettlement(t, db, order)
			input := canvasGenerationInput{Mode: "video", Config: providerConfig{BaseURL: server.URL + "/api/v3", APIKey: "test", InterfaceType: "volcengine-ark-video", Model: "m"}}
			task := model.Task{ID: "task", UserID: "user", Type: "canvas_video", Status: model.TaskStatusCancelled, ProviderRequestID: "upstream", BillingOrderID: order.ID, ProviderCancelStatus: model.ProviderCancelStatusRequested, InputJSON: mustJSON(input)}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			if tc.name == "retry" {
				setAvailable := func(amount int64) {
					t.Helper()
					if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", order.UserID).Update("available_microcredits", amount).Error; err != nil {
						t.Fatal(err)
					}
				}
				setAvailable(0)
				if err := s.reconcileProviderCancellation(t.Context(), &task); err == nil {
					t.Fatal("expected insufficient balance")
				}
				uncertain, err := s.repo.BillingOrder(order.ID)
				if err != nil || uncertain.Status != model.BillingStatusUncertain || uncertain.CancelVideoOutputMs != 6200 {
					t.Fatalf("lost duration on failed charge: %+v err=%v", uncertain, err)
				}
				setAvailable(1000)
				if _, err := s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "确认上游完成"); err != nil {
					t.Fatal(err)
				}
			} else if err := s.reconcileProviderCancellation(t.Context(), &task); err != nil {
				t.Fatal(err)
			}
			if err := s.SettleBilling(order.ID, task.ProviderRequestID); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "fixed-both" && got.CancelVideoOutputMs != 0 {
				t.Fatal("fixed-price order recorded an unused duration")
			}
			cost, err := billingCreditCost(*got)
			if err != nil || cost == nil || *cost != tc.cost || got.ActualAmountMicrocredits != tc.charge {
				t.Fatalf("charge=%d cost seconds=%d want=%d/%d err=%v", got.ActualAmountMicrocredits, got.CostQuantity, tc.charge, tc.cost, err)
			}
		})
	}
}

func TestVideoCancellationDurationRequiresSameReceipt(t *testing.T) {
	order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", ProviderRequestID: "upstream", Status: model.BillingStatusRunning,
		Capability: "video", BillingMode: "per_second", VideoInputSeconds: 10, ReferenceVideoBilled: true}
	s, db := videoSettlementFixture(t, order)
	task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, ProviderRequestID: order.ProviderRequestID, Status: model.TaskStatusCancelled, ProviderCancelStatus: model.ProviderCancelStatusRequested}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*model.Task){
		func(t *model.Task) { t.ProviderRequestID = "other" },
		func(t *model.Task) { t.UserID = "another-user" },
		func(t *model.Task) { t.ID = "other-task" },
	} {
		stale := task
		mutate(&stale)
		if err := s.repo.RecordCancelledVideoOutput(stale, 9999); err == nil {
			t.Fatal("accepted mismatched receipt")
		}
	}
	for range 2 {
		if err := s.repo.RecordCancelledVideoOutput(task, 3600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.RecordCancelledVideoOutput(task, 9999); err == nil {
		t.Fatal("overwrote confirmed duration")
	}
	got, err := s.repo.BillingOrder(order.ID)
	if err != nil || got.CancelVideoOutputMs != 3600 {
		t.Fatalf("duration=%+v err=%v", got, err)
	}
}

func TestGeminiProviderCancellationAndConfirmation(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("missing Gemini API key")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/operations/video-1:cancel":
			requests++
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/operations/video-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "error": map[string]any{"code": 1, "message": "Operation cancelled"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{InterfaceType: "gemini-veo", BaseURL: server.URL, APIKey: "test-key"}
	if err := cancelProviderTask(context.Background(), config, "operations/video-1"); err != nil {
		t.Fatal(err)
	}
	result, err := queryProviderCancellation(context.Background(), config, "operations/video-1")
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || result.outcome != providerCancellationConfirmed {
		t.Fatalf("unexpected Gemini cancellation result: requests=%d outcome=%s", requests, result.outcome)
	}
}

func TestVolcengineArkProviderCancellationUsesDelete(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v3/contents/generations/tasks/task-1" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing Ark bearer token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	config := providerConfig{InterfaceType: "volcengine-ark-video", BaseURL: server.URL + "/api/v3", APIKey: "test-key"}
	if err := cancelProviderTask(context.Background(), config, "task-1"); err != nil {
		t.Fatal(err)
	}
}
