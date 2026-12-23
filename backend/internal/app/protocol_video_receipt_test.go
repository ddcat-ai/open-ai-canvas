package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
)

func videoSecondsReceiptOrder() model.BillingOrder {
	order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", Capability: "video", BillingMode: "per_second", Status: model.BillingStatusRunning, Quantity: 15, ReferenceVideoCount: 1, ReferenceVideoBilled: true, VideoInputSeconds: 10, ReferenceVideoMillis: 10000, VideoInputUnitPriceMicrocredits: 54, UnitPriceMicrocredits: 90, MultiplierBasisPoints: 10000, AmountMicrocredits: 990}
	order.CostBillingMode, order.CostQuantity, order.CostVideoInputSeconds = "per_second", 5, 10
	order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoUnitPriceMicrocredits: 30, UnitPriceMicrocredits: 60}
	return order
}

type videoReceiptCase struct {
	name, pkg, provider, body, manifest string
	charge, cost                        int64
}

func TestVideoReceiptDeliveryAndSettlement(t *testing.T) {
	const newAPI = "newapi-video-generations-v1"
	const openAI = "openai-videos"
	const gateway = "seedance-v2-gateway"
	const happy = "dashscope-happywan-video"
	const happyResult = `"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"}`
	const detail = `"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	const poll = `{"id":"T1","status":"completed",` + detail + `}`
	const done = `{"id":"T1","status":"completed"}`
	const content = `{"id":"T1","status":"completed","url":"VIDEO",` + detail + `}`
	const legacy = `{"id":"T1","status":"completed","video_url":"VIDEO",` + detail + `}`
	checkVideoReceiptCases(t, videoSecondsReceiptOrder(), "", []videoReceiptCase{
		{"empty-array", openAI, "newapi", `{"id":"T1","status":"completed","data":[],"url":"VIDEO",` + detail + `}`, "", 900, 540},
		{"empty-wrong", openAI, "newapi", `{"id":"T1","status":"completed","data":[],"output":{"task_id":"other","url":"VIDEO",` + detail + `}}`, "", 0, 0},
		{"legacy-empty-wrong", "", "seedance", `{"id":"other","status":"completed","data":[],"video_url":"VIDEO"}`, "", 0, 0},
		{"gateway-metadata", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","metadata":{"content":{"video_url":"VIDEO"},` + detail + `}}}`, "", 900, 540},
		{"gateway-wrong", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","metadata":{"task_id":"other","content":{"video_url":"VIDEO"},` + detail + `}}}`, "", 0, 0},
		{"gateway-content-wrong", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","metadata":{"content":{"task_id":"other","video_url":"VIDEO"},` + detail + `}}}`, "", 0, 0},
		{"gateway-unknown", gateway, gateway, `{"task":{"id":"T1","status":"UNKNOWN","metadata":{"content":{"video_url":"VIDEO"},` + detail + `}}}`, "", 0, 0},
		{"gateway-duration", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","usage":{"input_video_tokens":10,"output_video_tokens":30},"metadata":{"content":{"video_url":"VIDEO"},"usage":{"output_video_duration":3.6}}}}`, "", 900, 540},
		{"gateway-state-conflict", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","metadata":{"status":"processing","content":{"video_url":"VIDEO"},` + detail + `}}}`, "", 0, 0},
		{"gateway-wrong-output", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","outputs":[{"task_id":"other","url":"VIDEO"}],` + detail + `}}`, "", 0, 0},
		{"gateway-asset", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","outputs":[{"id":"asset","url":"VIDEO"}],` + detail + `}}`, "", 900, 540},
		{"legacy-invalid-envelope", "", "generic", `{"status":500,"data":{"id":"T1","status":"completed","video_url":"VIDEO",` + detail + `}}`, "", 0, 0},
		{"manifest-only", openAI, "newapi", done, content, 900, 540},
		{"manifest-no-status", openAI, "newapi", done, `{"id":"T1","url":"VIDEO",` + detail + `}`, 900, 540},
		{"manifest-unknown", openAI, "newapi", done, `{"id":"T1","status":"UNKNOWN","url":"VIDEO",` + detail + `}`, 0, 0},
		{"manifest-500", openAI, "newapi", done, `{"id":"T1","status":500,"url":"VIDEO",` + detail + `}`, 0, 0},
		{"manifest-empty-state", openAI, "newapi", done, `{"id":"T1","status":null,"url":"VIDEO",` + detail + `}`, 0, 0},
		{"happywan-envelope", happy, happy, `{"id":"envelope",` + happyResult + `,` + detail + `}`, "", 900, 540},
		{"happywan-asset", happy, happy, `{"data":{"id":"asset"},` + happyResult + `,` + detail + `}`, "", 900, 540},
		{"happywan-wrong", happy, happy, `{"task_id":"other",` + happyResult + `,` + detail + `}`, "", 0, 0},
		{"happywan-output-wrong", happy, happy, `{"id":"T1","output":{"task_id":"other","task_status":"SUCCEEDED","video_url":"VIDEO"},` + detail + `}`, "", 0, 0},
		{"object", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded","data":{"video_url":"VIDEO"},` + detail + `}`, "", 900, 540},
		{"array", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded","data":[{"url":"VIDEO"}],` + detail + `}`, "", 900, 540},
		{"nested", newAPI, "newapi-channel-2", `{"data":{"task_id":"T1","status":"succeeded","video_url":"VIDEO",` + detail + `}}`, "", 900, 540},
		{"haryai", "haryai", "haryai-video", `{"id":"T1","status":"succeeded","data":{"id":"T1","video_url":"VIDEO","usage":{"completion_tokens":40,"output_video_duration":3.6}}}`, "", 900, 540},
		{"wrong-data", "haryai", "haryai-video", `{"id":"T1","status":"succeeded","data":{"id":"other","video_url":"VIDEO","usage":{"completion_tokens":40}}}`, "", 0, 0},
		{"wrong-output", openAI, "newapi", `{"id":"T1","status":"completed","output":{"task_id":"other","url":"VIDEO","usage":{"total_tokens":30}}}`, "", 0, 0},
		{"output-asset-id", openAI, "newapi", `{"id":"T1","status":"completed","output":{"task_id":"T1","id":"asset","url":"VIDEO","usage":{"output_video_duration":3.6}}}`, "", 900, 540},
		{"wrapper", newAPI, "newapi-channel-2", `{"id":"gateway","data":{"task_id":"T1","status":"succeeded","video_url":"VIDEO",` + detail + `}}`, "", 900, 540},
		{"wrong-array", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded","data":[{"task_id":"other","url":"VIDEO"}],` + detail + `}`, "", 0, 0},
		{"wrong-nested", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded","data":{"data":{"taskId":"other","url":"VIDEO"}},` + detail + `}`, "", 0, 0},
		{"pending-data", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded","data":{"status":"processing","url":"VIDEO"},` + detail + `}`, "", 0, 0},
		{"manifest", openAI, "newapi", poll, `{"id":"T1","status":"completed","url":"VIDEO"}`, 900, 540},
		{"manifest-duration", openAI, "newapi", poll, `{"id":"T1","status":"completed","url":"VIDEO","usage":{"output_video_duration":6.2}}`, 1170, 720},
		{"manifest-wrong", openAI, "newapi", poll, `{"id":"other","status":"completed","url":"VIDEO"}`, 0, 0},
		{"manifest-pending", openAI, "newapi", poll, `{"id":"T1","status":"processing","url":"VIDEO"}`, 0, 0},
		{"legacy", "", "seedance", legacy, "", 900, 540},
		{"legacy-wrong", "", "seedance", strings.Replace(legacy, "T1", "WRONG", 1), "", 0, 0},
		{"legacy-generic", "", "generic", legacy, "", 900, 540},
		{"legacy-generic-wrong", "", "generic", strings.Replace(legacy, "T1", "WRONG", 1), "", 0, 0},
		{"legacy-nested-wrong", "", "generic", `{"data":{"id":"T1","status":"completed","result":{"video":{"task_id":"other","url":"VIDEO"}},` + detail + `}}`, "", 0, 0},
		{"legacy-nested-preview", "", "generic", `{"id":"T1","status":"completed","result":{"video":{"url":"VIDEO"}},"output":{"url":"VIDEO?preview",` + detail + `}}`, "", 990, 600},
		{"legacy-selected-data", "", "seedance", `{"id":"T1","status":"completed","data":{"video_url":"VIDEO",` + detail + `},"output":{"url":"VIDEO?preview","usage":{"output_video_duration":7}}}`, "", 900, 540},
	})
	const nested = `"data":{"task_id":"T1","video_url":"VIDEO",` + detail + `}`
	checkVideoReceiptCases(t, videoPollOrder(), "", []videoReceiptCase{
		{"tokens-empty-array", openAI, "newapi", `{"id":"T1","status":"completed","data":[],"url":"VIDEO",` + detail + `}`, "", 700, 310},
		{"tokens-nested-total", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded",` + nested + `,"usage":{"total_tokens":40}}`, "", 700, 310},
		{"tokens-nested-aggregate", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded",` + nested + `,"usage":{"total_tokens":200}}`, "", 700, 310},
		{"tokens-nested-text", newAPI, "newapi-channel-2", `{"task_id":"T1","status":"succeeded",` + nested + `,"usage":{"input_tokens":2}}`, "", 700, 310},
		{"tokens-gateway-duration", gateway, gateway, `{"task":{"id":"T1","status":"succeeded","usage":{"output_video_duration":3.6},"metadata":{"content":{"video_url":"VIDEO"},` + detail + `}}}`, "", 700, 310},
		{"tokens-manifest", openAI, "newapi", done, content, 700, 310},
		{"tokens-relative-manifest", openAI, "newapi", done, `{"id":"T1","status":"completed","url":"/clip.mp4",` + detail + `,"output":{"url":"/preview.mp4","usage":{"total_tokens":800}}}`, 700, 310},
		{"tokens-legacy-nested-preview", "", "generic", `{"id":"T1","status":"completed","result":{"video":{"url":"VIDEO"}},"output":{"url":"VIDEO?preview",` + detail + `}}`, "", 1500, 650},
		{"tokens-legacy-selected-data", "", "seedance", `{"id":"T1","status":"completed","data":{"video_url":"VIDEO",` + detail + `},"output":{"url":"VIDEO?preview","usage":{"total_tokens":900}}}`, "", 700, 310},
		{"tokens-manifest-over-total", openAI, "newapi", `{"id":"T1","status":"completed","usage":{"total_tokens":40}}`, content, 700, 310},
		{"tokens-manifest-conflict", openAI, "newapi", done, strings.Replace(content, "T1", "other", 1), 0, 0},
		{"tokens-manifest-pending", openAI, "newapi", done, strings.Replace(content, "completed", "processing", 1), 0, 0},
		{"tokens-manifest-invalid", openAI, "newapi", done, strings.Replace(content, `"output_video_tokens":30`, `"output_video_tokens":-1`, 1), 1500, 650},
		{"tokens-poll-preserved", openAI, "newapi", poll, `{"id":"T1","status":"completed","url":"VIDEO","usage":{"total_tokens":200}}`, 700, 310},
		{"tokens-happywan", happy, happy, `{"request_id":"req-1",` + happyResult + `,` + detail + `}`, "", 700, 310},
		{"tokens-happywan-envelope", happy, happy, `{"id":"envelope","data":{"id":"asset"},` + happyResult + `,` + detail + `}`, "", 700, 310},
	})
	for _, provider := range []string{"seedance", "generic"} {
		for _, status := range []string{"missing", "running"} {
			initial := `{"id":"T1",` + detail + `}`
			if status == "running" {
				initial = `{"id":"T1","status":"running",` + detail + `}`
			}
			checkVideoReceiptCases(t, videoPollOrder(), initial, []videoReceiptCase{
				{"provisional-" + provider + "-" + status, "", provider, `{"id":"T1","status":"completed","video_url":"VIDEO"}`, "", 1500, 650},
			})
		}
	}
}

// 用实际插件回查、下载并结算。校验任务身份必须发生在访问媒体地址之前。
func checkVideoReceiptCases(t *testing.T, template model.BillingOrder, initial string, cases []videoReceiptCase) {
	t.Helper()
	checkVideoReceiptAdapters(t, template, initial, cases, imageParameterTestAdapter, 1)
}

func checkVideoReceiptAdapters(t *testing.T, template model.BillingOrder, initial string, cases []videoReceiptCase, load func(*testing.T, string, string) protocol.Adapter, wantDownloads int32) {
	t.Helper()
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	coordinator, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var downloads, queries atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := tc.body
				switch {
				case r.URL.Path == "/clip.mp4":
					downloads.Add(1)
					if r.URL.Query().Has("preview") || r.URL.Query().Has("alternate") {
						t.Error("downloaded alternate media instead of the selected video")
					}
					w.Header().Set("Content-Type", "video/mp4")
					_, _ = w.Write([]byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom"))
					return
				case r.URL.Path == "/v1/videos/T1/content" && tc.manifest != "":
					body = tc.manifest
				case !strings.HasSuffix(r.URL.Path, "/T1"):
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
					return
				case queries.Add(1) == 1 && initial != "":
					body = initial
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(strings.ReplaceAll(body, "VIDEO", "http://"+r.Host+"/clip.mp4")))
			}))
			defer server.Close()
			s, db := newMediaRecoveryTestService(t)
			s.coordinator = coordinator
			order := template
			order.TaskID, order.ProviderRequestID = "task", "T1"
			seedVideoSettlement(t, db, order)
			task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", Status: model.TaskStatusRunning, ProviderRequestID: "T1", BillingOrderID: order.ID}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			root := model.ApiCallLog{ID: "log", TaskID: task.ID, UserID: task.UserID, BillingOrderID: order.ID, ProviderRequestID: "T1", RequestKind: "create", Billable: true, Capability: "video", Status: model.ApiCallStatusSucceeded}
			if err := db.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			ctx := withProviderAnalytics(t.Context(), s, task)
			input := canvasGenerationInput{Mode: "video", Config: providerConfig{BaseURL: server.URL, APIKey: "test", Model: tc.provider, InterfaceType: tc.provider}}
			var out map[string]any
			var err error
			if tc.pkg == "" {
				input.Config.InterfaceType = "legacy-video"
				policy := fastVideoPollPolicy()
				out, err = runVideoTaskWithPolicy(ctx, input, &policy)
			} else {
				adapter := load(t, tc.pkg, tc.provider)
				out, _, err = queryProtocolAdapterVideoTask(ctx, input, adapter, "T1")
			}
			if tc.manifest != "" {
				var manifest model.ApiCallLog
				if e := db.Where("billing_order_id = ? AND request_kind = ? AND path = ?", order.ID, "download", "/v1/videos/T1/content").First(&manifest).Error; e != nil || manifest.UsageAvailable {
					t.Fatalf("manifest must remain a non-billing download: usage=%v err=%v", manifest.UsageAvailable, e)
				}
				var stored model.ApiCallLog
				if e := db.First(&stored, "id = ?", root.ID).Error; e != nil || stored.PollCount != 1 {
					t.Fatalf("manifest altered polls: count=%d err=%v", stored.PollCount, e)
				}
				if tc.charge == 0 && !strings.Contains(tc.body, "usage") && stored.UsageAvailable {
					t.Fatal("invalid manifest supplied billable usage")
				}
			}
			if tc.charge == 0 {
				if err == nil || downloads.Load() != 0 || out["video"] != nil {
					t.Fatalf("invalid receipt delivered: downloads=%d err=%v", downloads.Load(), err)
				}
				if tc.manifest == "" {
					var count int64
					if err := db.Model(&model.ApiCallLog{}).Where("billing_order_id = ? AND usage_available = ?", order.ID, true).Count(&count).Error; err != nil || count != 0 {
						t.Fatalf("invalid usage: %d err=%v", count, err)
					}
				}
				return
			}
			if err != nil || downloads.Load() != wantDownloads || out["video"] == nil || (initial != "" && queries.Load() != 2) {
				t.Fatalf("downloads=%d err=%v output=%v", downloads.Load(), err, out)
			}
			if err := db.Model(&task).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": mustJSON(out)}).Error; err != nil {
				t.Fatal(err)
			}
			if order.Status == model.BillingStatusRefunded {
				err = s.repo.RestoreRefundedBillingOrder(order.ID, "T1")
			} else {
				err = s.SettleBilling(order.ID, "T1")
			}
			if err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
			records, err := s.analyticsFinancialRecords([]model.ApiCallLog{root})
			if err != nil || len(records) != 1 {
				t.Fatalf("financial records=%d err=%v", len(records), err)
			}
			var finance AnalyticsFinance
			finance.add(records[root.ID])
			if finance.ProfitMicrocredits == nil || *finance.ProfitMicrocredits != tc.charge-tc.cost {
				t.Fatalf("finance=%+v want profit=%d", finance, tc.charge-tc.cost)
			}
		})
	}
}

func TestVideoReceiptEquivalentMediaStatus(t *testing.T) {
	poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
	for _, tc := range []struct{ pkg, id string }{
		{"newapi-video-generations-v1", "newapi-channel-2"}, {"kling-video", "kling-video"}, {"baidu-video", "baidu-video"}, {"haryai", "haryai-video"},
	} {
		a := imageParameterTestAdapter(t, tc.pkg, tc.id)
		for _, key := range []string{"id", "task_id", "taskId"} {
			for _, field := range []string{"", `,"status":"ready"`, `,"state":"READY"`, `,"status":"processing"`, `,"status":"failed"`, `,"task_status":"ready"`, `,"taskId":"T2"`} {
				t.Run(tc.id+"/"+key+"/"+field, func(t *testing.T) {
					const url = "https://cdn.example.org/video.mp4"
					body := []byte(`{"` + key + `":"T1","status":"completed","data":{"video_url":"` + url + `"` + field + `}}`)
					state, _, err := parseProtocolPoll(t.Context(), poll, body, a, nil)
					valid := field == "" || field == `,"status":"ready"` || field == `,"state":"READY"`
					if !valid {
						if err == nil && state.Status == protocol.StatusSucceeded {
							t.Fatal("accepted conflicting task or media")
						}
						return
					}
					if err != nil || state.Status != protocol.StatusSucceeded || selectedVideoURL(state.Result) != url {
						t.Fatalf("status=%s err=%v", state.Status, err)
					}
				})
			}
		}
	}
}

// 同一个上游用量对象换用等价表达式后，交付、扣费、成本和利润都应一致。
func TestVideoReceiptEquivalentUsageExpressions(t *testing.T) {
	data, err := os.ReadFile("../../../plugin-packages/openai-videos.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(pkg.ManifestRaw, &cfg); err != nil {
		t.Fatal(err)
	}
	resp := cfg["contributes"].(map[string]any)["providers"].([]any)[0].(map[string]any)["response"].(map[string]any)
	ref := map[string]any{"$ref": "response.output.usage"}
	listRef := map[string]any{"$ref": "response.data.0.usage"}
	missing := map[string]any{"$ref": "response.absent"}
	const literal = "${response.output.usage}"
	for _, expr := range []struct {
		name  string
		value any
	}{
		{"ref", ref}, {"coalesce", map[string]any{"$coalesce": []any{missing, ref}}},
		{"default", map[string]any{"$default": []any{missing, ref}}}, {"interpolation", literal},
		{"omit", map[string]any{"$omitEmpty": ref}},
		{"first", map[string]any{"$first": []any{ref}}},
		{"last", map[string]any{"$last": []any{ref}}},
		{"at", map[string]any{"$at": []any{[]any{ref}, 0}}},
		{"list", listRef},
		{"list-selection", map[string]any{"$first": []any{missing, listRef}}},
		{"list-map", map[string]any{"$first": map[string]any{"$map": map[string]any{"from": map[string]any{"$ref": "response.data"}, "in": map[string]any{"$ref": "item.usage"}}}}},
		{"nested", map[string]any{"$omitEmpty": map[string]any{"$default": []any{missing, literal}}}},
		{"conditional", map[string]any{"$if": map[string]any{"condition": true, "then": ref, "else": missing}}},
		{"switch", map[string]any{"$switch": map[string]any{"cases": []any{map[string]any{"when": true, "then": literal}}, "default": missing}}},
	} {
		resp["usage"] = expr.value
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		adapters, err := protocol.LoadInstalledProviders(raw, nil)
		if err != nil || len(adapters) != 1 {
			t.Fatalf("load adapters: %v", err)
		}
		load := func(*testing.T, string, string) protocol.Adapter { return adapters[0] }
		const start = `{"id":"T1","status":"completed","url":"VIDEO",`
		body := func(suffix string) string {
			asset := `{"url":"VIDEO` + suffix + `","usage":{"input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}}`
			if strings.HasPrefix(expr.name, "list") {
				return start + `"data":[` + asset + `]}`
			}
			return start + `"output":` + asset + `}`
		}
		for _, mode := range []struct {
			order                                model.BillingOrder
			charge, cost, fallback, fallbackCost int64
		}{
			{videoPollOrder(), 1300, 570, 1500, 650}, {videoSecondsReceiptOrder(), 1080, 660, 990, 600},
		} {
			t.Run(expr.name+"/"+mode.order.BillingMode, func(t *testing.T) {
				checkVideoReceiptAdapters(t, mode.order, "", []videoReceiptCase{
					{"match", "openai-videos", "newapi", body(""), "", mode.charge, mode.cost},
					{"preview", "openai-videos", "newapi", body("?preview=1"), "", mode.fallback, mode.fallbackCost},
				}, load, 1)
			})
		}
	}
}

func TestVideoManifestUsageScope(t *testing.T) {
	order := videoPollOrder()
	order.TaskID, order.ProviderRequestID, order.ChannelID = "task", "T1", "route"
	s, db := videoSettlementFixture(t, order)
	root := model.ApiCallLog{TaskID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, ChannelID: order.ChannelID,
		ProviderRequestID: order.ProviderRequestID, Capability: "video", RequestKind: "poll", Status: model.ApiCallStatusSucceeded, ProviderStatus: "completed"}
	task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video",
		InputJSON: mustJSON(canvasGenerationInput{Mode: "video", Config: providerConfig{ChannelID: order.ChannelID}})}
	ctx := withProviderAnalytics(t.Context(), s, task)
	const body = `{"id":"T1","status":"completed","url":"VIDEO","usage":{"input_video_tokens":10,"output_video_tokens":30}}`
	for _, name := range []string{"user", "task", "channel", "order", "missing-id", "other-id", "processing", "download", "poll"} {
		log := root
		log.ID = name
		switch name {
		case "user":
			log.UserID = "other"
		case "task":
			log.TaskID = "other"
		case "channel":
			log.ChannelID = "other"
		case "order":
			log.BillingOrderID = "other"
		case "missing-id":
			log.ProviderRequestID = ""
		case "other-id":
			log.ProviderRequestID = "other"
		case "processing":
			log.ProviderStatus = "processing"
		case "download":
			log.RequestKind = "download"
		}
		if err := db.Create(&log).Error; err != nil {
			t.Fatal(err)
		}
		meta := protocol.Metadata{ID: "newapi"}
		record := func(result *protocol.Result) error {
			state := protocol.CreateResult{Status: protocol.StatusSucceeded, Result: result}
			receipt, err := normalizeVideoResult([]byte(body), "T1", meta, &state)
			if err != nil {
				return err
			}
			return recordVideoManifestUsage(ctx, "T1", receipt)
		}
		if name == "poll" {
			// 回查记录匹配也不能把未选中的清单素材记入账单。
			for _, unselected := range []*protocol.Result{nil, {Videos: []protocol.MediaReference{{URL: "PREVIEW"}}}} {
				if err := record(unselected); err != nil {
					t.Fatal(err)
				}
				if err := db.First(&log, "id = ?", name).Error; err != nil || log.UsageAvailable {
					t.Fatalf("unselected manifest billed: usage=%v err=%v", log.UsageAvailable, err)
				}
			}
		}
		selected := &protocol.Result{Videos: []protocol.MediaReference{{URL: "VIDEO"}}}
		if err := record(selected); err != nil {
			t.Fatal(err)
		}
		if err := db.First(&log, "id = ?", name).Error; err != nil || log.UsageAvailable != (name == "poll") {
			t.Fatalf("%s usage=%v err=%v", name, log.UsageAvailable, err)
		}
	}
	if err := s.SettleBilling(order.ID, order.ProviderRequestID); err != nil {
		t.Fatal(err)
	}
	assertVideoReceiptCharge(t, s, order.ID, 700, 310)
}

func TestVideoProtocolOutputDurationSettlement(t *testing.T) {
	allowLoopbackProviderTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom"))
	}))
	defer server.Close()
	for _, plugin := range []string{"volcengine-ark-seedance", "volcengine-ark-seedance-25"} {
		adapter := loadOfficialProtocolAdapterForTest(t, plugin+".yingce-plugin")
		for _, tc := range []struct {
			name, envelope, usage string
			charge, cost          int64
		}{
			{"data", "", `{"output_video_duration":3.6}`, 900, 540},
			{"outer-token", `"usage":{"completion_tokens":40},`, `{"output_video_duration":6.2}`, 1170, 720},
			{"prefer-explicit", `"usage":{"output_video_duration":3.6},`, `{"output_video_duration":6.2}`, 900, 540},
			{"invalid", "", `{"output_video_duration":"3.6","duration":14}`, 990, 600},
			{"combined-duration", "", `{"duration":14}`, 990, 600},
		} {
			t.Run(plugin+"/"+tc.name, func(t *testing.T) {
				body := []byte(`{` + tc.envelope + `"id":"T1","data":{"status":"succeeded","video_url":"` + server.URL + `/clip.mp4","usage":` + tc.usage + `}}`)
				state, _, err := parseProtocolPoll(t.Context(), protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: "video"}}, body, adapter, nil)
				if err != nil || state.Status != protocol.StatusSucceeded || state.Result == nil {
					t.Fatalf("state=%+v err=%v", state, err)
				}
				output, err := finishProtocolResult(t.Context(), providerConfig{Model: plugin, InterfaceType: plugin}, "video", "T1", state.Result, fastVideoPollPolicy())
				if err != nil {
					t.Fatal(err)
				}
				order := videoSecondsReceiptOrder()
				s, db := videoSettlementFixture(t, order)
				task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", Status: model.TaskStatusSucceeded, BillingOrderID: order.ID, ProviderRequestID: "T1", ResultJSON: mustJSON(output)}
				if err := db.Create(&task).Error; err != nil {
					t.Fatal(err)
				}
				if err := s.SettleBilling(order.ID, "T1"); err != nil {
					t.Fatal(err)
				}
				assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
			})
		}
	}
}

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
		{"unbound-detail", `"usage":{"input_video_tokens":22,"output_video_tokens":55},`, "", 1500, 650},
		{"matching-usage-id", `"usage":{"taskId":"T1","input_video_tokens":10,"output_video_tokens":30},`, "", 700, 310},
		{"metadata", `"usage":{"total_tokens":200},`, `,"metadata":{"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, 700, 310},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{` + tc.prefix + `"task":{"id":"T1","status":"succeeded","outputs":["https://example.org/video.mp4"]` + tc.taskUsage + `}}`)
			result, err := adapter.ParsePoll(t.Context(), protocol.PollContext{TaskID: "T1"}, body)
			if err != nil || result.Result == nil || result.Status != protocol.StatusSucceeded {
				t.Fatalf("status=%s err=%v", result.Status, err)
			}
			s, order, root := videoUsagePollFixture(t)
			poll := model.ApiCallLog{UserID: order.UserID, TaskID: root.TaskID, BillingOrderID: order.ID, RequestKind: "poll", ProviderRequestID: "T1", Capability: "video", Status: model.ApiCallStatusSucceeded, CreatedAt: time.Now()}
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
	const newAPI, newPath = "newapi-video-generations-v1", "/v1/video/generations/T1"
	const nested = `{"data":{"id":"T1","status":"succeeded","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}}`
	for _, tc := range []struct {
		name, plugin, path, body string
		charge, cost             int64
	}{
		{"top", ark, arkPath, `{"id":"T1","status":"succeeded","content":{"video_url":"https://example.org/a.mp4"},"usage":{"completion_tokens":40}}`, 600, 260},
		{"nested", ark, arkPath, nested, 600, 260},
		{"nested-25", ark + "-25", arkPath, nested, 600, 260},
		{"outer-id", ark, arkPath, strings.Replace(nested, `"data":{"id":"T1",`, `"id":"T1","data":{`, 1), 600, 260},
		{"completed", ark, arkPath, strings.Replace(nested, "succeeded", "completed", 1), 600, 260},
		{"outer-completed", ark, arkPath, `{"id":"T1","status":"completed","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}`, 600, 260},
		{"empty-envelope", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{},"data":`, 1), 600, 260},
		{"metadata-envelope", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{"duration":4},"data":`, 1), 600, 260},
		{"mapped-zero", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{"input_video_tokens":0,"output_video_tokens":0},"data":`, 1), 0, 0},
		{"mapped-invalid", ark, arkPath, strings.Replace(nested, `"data":`, `"usage":{"completion_tokens":-1},"data":`, 1), 1500, 650},
		{"other-task", ark, arkPath, strings.Replace(nested, "T1", "other", 1), 0, 0},
		{"other-nested-task", ark, arkPath, `{"id":"T1","status":"succeeded","data":{"id":"other","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}}`, 0, 0},
		{"other-alias-task", ark + "-25", arkPath, `{"id":"T1","status":"succeeded","data":{"task_id":"other","video_url":"https://example.org/a.mp4"},"usage":{"completion_tokens":40}}`, 0, 0},
		{"pending-nested-task", ark, arkPath, `{"id":"T1","status":"succeeded","data":{"id":"T1","status":"processing","video_url":"https://example.org/a.mp4","usage":{"completion_tokens":40}}}`, 0, 0},
		{"malformed", ark, arkPath, strings.Replace(nested, ":40", ":40.5", 1), 1500, 650},
		{"zero-detail", ark, arkPath, strings.Replace(nested, `"completion_tokens":40`, `"input_video_tokens":0,"output_video_tokens":0`, 1), 0, 0},
		{"duration-only-mapping", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, 700, 310},
		{"object-control", newAPI, newPath, `{"task_id":"T1","status":"succeeded","data":{"video_url":"https://example.org/a.mp4"},"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, 700, 310},
		{"object-duration", newAPI, newPath, `{"task_id":"T1","status":"succeeded","data":{"video_url":"https://example.org/a.mp4"},"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}}`, 700, 310},
		{"array-duration", newAPI, newPath, `{"task_id":"T1","status":"succeeded","data":[{"url":"https://example.org/a.mp4"}],"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}}`, 700, 310},
		{"array-total", newAPI, newPath, `{"task_id":"T1","status":"succeeded","data":[{"url":"https://example.org/a.mp4"}],"usage":{"total_tokens":40}}`, 600, 260},
		{"array-unidentified", newAPI, newPath, `{"status":"succeeded","data":[{"url":"https://example.org/a.mp4"}],"usage":{"total_tokens":40}}`, 1500, 650},
		{"nested-duration", newAPI, newPath, `{"data":{"task_id":"T1","status":"succeeded","url":"https://example.org/a.mp4","usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}}}`, 700, 310},
		{"array-zero", newAPI, newPath, `{"task_id":"T1","status":"succeeded","data":[{"url":"https://example.org/a.mp4"}],"usage":{"input_video_tokens":0,"output_video_tokens":0,"output_video_duration":3.6}}`, 0, 0},
		{"only-output", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"output_video_tokens":30}}`, 1100, 470},
		{"no-reference-output", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","url":"https://example.org/mini.mp4","duration":4,"usage":{"output_video_tokens":30}}`, 600, 270},
		{"no-reference-total", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","url":"https://example.org/mini.mp4","duration":4,"usage":{"total_tokens":40}}`, 800, 360},
		{"only-total", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"total_tokens":40}}`, 600, 260},
		{"total-output", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"total_tokens":40,"output_video_tokens":30}}`, 700, 310},
		{"total-zero-input", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"total_tokens":40,"input_video_tokens":0}}`, 800, 360},
		{"mixed-total", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"input_tokens":10,"total_tokens":40,"output_video_tokens":30}}`, 1100, 470},
		{"invalid-total", "seedance-mini1", "/v1/videos/T1", `{"id":"T1","status":"completed","duration":4,"usage":{"output_video_tokens":41,"total_tokens":40}}`, 1500, 650},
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
			if strings.HasPrefix(tc.name, "no-reference-") {
				order.ReferenceVideoCount, order.ReferenceVideoBilled = 0, false
				order.VideoInputFormulaTokens, order.CostVideoInputFormulaTokens = 0, 0
				order.InputTokenPriceMicrocredits, order.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits = 0, 0
				order.AmountMicrocredits = 2200
			}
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
			if strings.HasSuffix(tc.name, "-task") {
				if err == nil || result.Result != nil || root.UsageAvailable {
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
