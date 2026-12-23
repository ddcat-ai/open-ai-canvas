package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func selectedVideoURL(result *protocol.Result) string {
	if result == nil || len(result.Videos) != 1 {
		return ""
	}
	return strings.TrimSpace(result.Videos[0].URL)
}

// 与模拟下载接口的 MP4 文件头相同。
const testInlineVideo = "data:video/mp4;base64,AAAAFGZ0eXBpc29tAAAAAGlzb20="

// 同一份真实插件回执经过下载、恢复、日志、结算和利润统计。变更地址包装时保持用量不变。
func TestVideoDeliveryUsageSettlement(t *testing.T) {
	const happy = "dashscope-happywan-video"
	const seed = "seedance-v2-gateway"
	const pkg, channel = "newapi-video-generations-v1", "newapi-channel-2"
	const detail = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	const alternate = `"usage":{"taskId":"T1","input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}`
	const summary = `"usage":{"task_id":"T1","total_tokens":40}`
	const h = `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"},`
	const n = `{"task_id":"T1","status":"succeeded",`
	const g = `{"task":{"id":"T1","status":"succeeded",`
	const preview = `{"video_url":"VIDEO?preview=1","status":"failed"}`
	const task = `"task":{"id":"T1",`
	const outer = task + `"metadata":{"content":` + preview + `,` + alternate + `}}}`
	const item = `{"url":"VIDEO",` + detail + `}`
	for _, m := range []struct {
		order                                                  model.BillingOrder
		charge, cost, fallback, fallbackCost, total, totalCost int64
	}{
		{videoPollOrder(), 700, 310, 1500, 650, 600, 260},
		{videoSecondsReceiptOrder(), 900, 540, 990, 600, 990, 600},
		{videoFixedReceiptOrder(), 450, 60, 450, 60, 450, 60},
	} {
		for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
			order := m.order
			order.Status = status
			t.Run(order.BillingMode+"/"+string(status), func(t *testing.T) {
				checkVideoReceiptCases(t, order, "", []videoReceiptCase{
					{"happy-task", happy, happy, h + task + detail + `}}`, "", m.charge, m.cost},
					{"happy-direct-preview", happy, happy, h + task + `"metadata":{"video_url":"VIDEO?preview=1",` + alternate + `}}}`, "", m.fallback, m.fallbackCost},
					{"happy-preview", happy, happy, h + outer, "", m.fallback, m.fallbackCost},
					{"happy-total", happy, happy, h + summary + `}`, "", m.total, m.totalCost},
					{"happy-total-result", happy, happy, h + summary + "," + strings.Replace(outer, `"content"`, `"result"`, 1), "", m.total, m.totalCost},
					{"happy-total-content", happy, happy, h + summary + "," + outer, "", m.total, m.totalCost},
					{"happy-task-meta-preview", happy, happy, h + summary + "," + task + alternate + `,"metadata":` + preview + "}}", "", m.total, m.totalCost},
					{"happy-task-content-preview", happy, happy, h + summary + "," + task + alternate + `,"metadata":{"content":` + preview + "}}}", "", m.total, m.totalCost},
					{"happy-root-meta-preview", happy, happy, h + summary + `,"metadata":` + preview + "}", "", m.total, m.totalCost},
					{"happy-root-content-preview", happy, happy, h + summary + `,"metadata":{"content":` + preview + "}}", "", m.total, m.totalCost},
					{"happy-file-meta-preview", happy, happy, h + summary + `,"file":{"url":"VIDEO?preview=1","metadata":{"status":"failed",` + alternate + "}}}", "", m.total, m.totalCost},
					{"happy-file-meta-main", happy, happy, h + summary + `,"file":{"url":"VIDEO","metadata":{"status":"ready",` + detail + "}}}", "", m.charge, m.cost},
					{"happy-file-meta-conflict", happy, happy, h + summary + `,"file":{"url":"VIDEO","metadata":{"status":"failed",` + detail + "}}}", "", 0, 0},
					{"happy-primary", happy, happy, h + detail + "," + outer, "", m.charge, m.cost},
					{"happy-matching", happy, happy, h + task + `"metadata":{"content":{"video_url":"VIDEO"},` + detail + `}}}`, "", m.charge, m.cost},
					{"happy-inner", happy, happy, h + task + `"metadata":{"content":{"video_url":"VIDEO",` + detail + `}}}}`, "", m.charge, m.cost},
					{"newapi-direct", pkg, channel, n + `"url":"VIDEO",` + detail + `}`, "", m.charge, m.cost},
					{"newapi-parent", pkg, channel, n + `"metadata":{"url":"VIDEO"},` + detail + `}`, "", m.charge, m.cost},
					{"newapi-inner", pkg, channel, n + `"metadata":` + item + `}`, "", m.charge, m.cost},
					{"seed-inner", seed, seed, g + `"metadata":{"content":{"video_url":"VIDEO",` + detail + `}}}}`, "", m.charge, m.cost},
					{"seed-parent", seed, seed, g + `"metadata":{"content":{"video_url":"VIDEO"},` + detail + `}}}`, "", m.charge, m.cost},
					{"seed-preview", seed, seed, g + `"outputs":["VIDEO"],"metadata":{"content":` + preview + `,` + alternate + `}}}`, "", m.fallback, m.fallbackCost},
					{"seed-task-meta-preview", seed, seed, g + `"outputs":["VIDEO"],` + detail + `,"metadata":` + preview + "}}", "", m.charge, m.cost},
					{"seed-task-content-preview", seed, seed, g + `"outputs":["VIDEO"],` + detail + `,"metadata":{"content":` + preview + "}}}", "", m.charge, m.cost},
					{"seed-output", seed, seed, g + `"outputs":[` + item + `]}}`, "", m.charge, m.cost},
				})
				inline := strings.Replace(item, "VIDEO", testInlineVideo, 1)
				checkVideoReceiptAdapters(t, order, "", []videoReceiptCase{
					{"happy-inline", happy, happy, `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"` + testInlineVideo + `",` + detail + `}}`, "", m.charge, m.cost},
					{"newapi-inline", pkg, channel, n + `"data":[` + inline + `]}`, "", m.charge, m.cost},
					{"inline-duplicate", pkg, channel, n + `"data":[` + inline + "," + inline + `]}`, "", m.fallback, m.fallbackCost},
				}, imageParameterTestAdapter, 0)
				checkVideoReceiptCases(t, order, "", []videoReceiptCase{
					{"mixed-task", pkg, channel, n + `"data":[` + inline + "," + item + `],` + summary + `}`, "", m.total, m.totalCost},
					{"mixed-partial", pkg, channel, n + `"data":[` + item + "," + inline + `]}`, "", m.fallback, m.fallbackCost},
				})
			})
		}
	}
}

func TestVideoDeliveryInlineAddressSelection(t *testing.T) {
	const alternate = "https://cdn.example.org/other.mp4"
	const detail = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}`
	const prefix = `{"task_id":"T1","status":"completed","files":[{"url":"` + alternate + `","status":"failed","usage":{"output_video_tokens":99}},`
	_, raw, _ := strings.Cut(testInlineVideo, ",")
	for _, tc := range []struct{ key, value string }{
		{"url", testInlineVideo}, {"video_url", testInlineVideo}, {"dataUrl", testInlineVideo}, {"data_url", raw}, {"b64_json", raw},
	} {
		t.Run(tc.key, func(t *testing.T) {
			result := &protocol.Result{Videos: []protocol.MediaReference{{URL: alternate, DataURL: testInlineVideo}}}
			body := prefix + `{"` + tc.key + `":"` + tc.value + `",` + detail + `}]}`
			for _, mismatch := range []bool{false, true} {
				if mismatch {
					body = strings.Replace(body, detail, strings.Replace(detail, "T1", "T2", 1), 1)
				}
				payload, ok := decodeProviderResponsePayload([]byte(body))
				if !ok {
					t.Fatal("invalid fixture")
				}
				receipt, err := readVideoReceipt(payload, "T1", videoReceiptFormat{plugin: true}, result)
				if mismatch {
					if err != errVideoReceiptID {
						t.Fatalf("wrong usage task id, got %v", err)
					}
					continue
				}
				i, o, _ := videoTokenUsage(receipt.usage, false)
				if err != nil || !receipt.final || receipt.url != "" || i != 10 || o != 30 || generatedVideoOutputSeconds(receipt.usage) != 4 {
					t.Fatalf("wrong inline video: input=%d output=%d err=%v", i, o, err)
				}
			}
		})
	}
}

// 同一份 usage 不应随插件是否声明映射而改变归属。无地址的独立文件不能借用外层成片。
func TestVideoDeliveryUsageOwnership(t *testing.T) {
	const header = `{"task_id":"T1","status":"succeeded","url":"main",`
	const bill = `"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}`
	const single = `{"status":"succeeded","data":[{`
	const other = `"task_id":"T2",`
	for _, tc := range []struct {
		name, body, path string
		want             bool
	}{
		{"no-file-address", header + `"file":{"role":"preview",` + bill + `}}`, "file.usage", false},
		{"no-list-address", header + `"files":[{"role":"preview",` + bill + `}]}`, "files.0.usage", false},
		{"file-preview", header + `"file":{"url":"preview","metadata":{` + bill + `}}}`, "file.metadata.usage", false},
		{"file-main", header + `"file":{"url":"main","metadata":{` + bill + `}}}`, "file.metadata.usage", true},
		{"anonymous", single + `"url":"main",` + bill + `}]}`, "data.0.usage", false},
		{"identified", single + `"task_id":"T1","url":"main",` + bill + `}]}`, "data.0.usage", true},
		{"anonymous-total", `{"status":"succeeded",` + bill + `,"data":[{"task_id":"T1","url":"main"}]}`, "usage", false},
		{"unbound-total", `{"task":{"id":"T1","status":"succeeded","outputs":["main"]},` + bill + `}`, "usage", false},
		{"task-identified", `{"task":{"id":"T1","status":"succeeded","outputs":["main"],` + bill + `}}`, "task.usage", true},
		{"no-item-address", header + `"data":[{"role":"preview",` + bill + `}]}`, "data.0.usage", false},
		{"alternate", header + `"output":{"url":"other",` + bill + `}}`, "output.usage", false},
		{"alternate-wrong-usage", header + `"output":{"url":"other",` + strings.Replace(bill, `"input_video_tokens"`, other+`"input_video_tokens"`, 1) + `}}`, "output.usage", false},
		{"batch-selected", `{"data":[{"id":"T2"},{"id":"T1","status":"succeeded","outputs":[{"url":"main",` + bill + `}]}]}`, "data.1.outputs.0.usage", true},
		{"batch-unselected", `{"data":[{"id":"T2",` + bill + `},{"id":"T1","status":"succeeded","outputs":[{"url":"main"}]}]}`, "data.0.usage", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, ok := decodeProviderResponsePayload([]byte(tc.body))
			if !ok {
				t.Fatal("invalid fixture")
			}
			format := videoReceiptFormat{plugin: true, taskList: strings.HasPrefix(tc.name, "batch-"), mediaList: payload["task"] == nil && !strings.HasPrefix(tc.name, "batch-")}
			for _, mapped := range []bool{false, true} {
				res := &protocol.Result{Videos: []protocol.MediaReference{{URL: "main"}}}
				if mapped {
					res.UsageMapped = true
					res.UsageSource = "response." + tc.path
					res.Usage = map[string]any{"input_video_tokens": 10.0, "output_video_tokens": 30.0, "output_video_duration": 4.0}
					if strings.Contains(tc.body, other) {
						res.Usage["task_id"] = "T2"
					}
				}
				receipt, err := readVideoReceipt(payload, "T1", format, res)
				i, o, _ := videoTokenUsage(receipt.usage, false)
				if err != nil || !receipt.final || (tc.want && (i != 10 || o != 30 || generatedVideoOutputSeconds(receipt.usage) != 4)) || (!tc.want && len(receipt.usage) > 0) {
					t.Errorf("mapped=%t usage=%v err=%v", mapped, receipt.usage, err)
				}
			}
		})
	}
}

func TestVideoDeliveryCustomUsagePath(t *testing.T) {
	const root = `{"id":"T1","status":"succeeded","url":"main",`
	const bill = `"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}`
	const preview = `{"url":"other","status":"failed",` + bill + `}`
	const selected = `{"url":"main",` + bill + `}`
	for _, tc := range []struct {
		name, suffix, path string
		use                bool
	}{
		{"object", `"custom":` + selected, "custom.usage", true},
		{"preview", `"custom":` + preview, "custom.usage", false},
		{"second", `"items":[` + preview + "," + selected + `]`, "items.1.usage", true},
		{"first", `"items":[` + preview + "," + selected + `]`, "items.0.usage", false},
		{"anonymous", `"items":[{` + bill + `}]`, "items.0.usage", false},
		{"custom-nested", `"custom":{"parts":[` + selected + `]}`, "custom.parts.0.usage", true},
		{"independent", `"billing":{` + bill + `}`, "billing.usage", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, ok := decodeProviderResponsePayload([]byte(root + tc.suffix + `}`))
			if !ok {
				t.Fatal("invalid fixture")
			}
			result := &protocol.Result{Videos: []protocol.MediaReference{{URL: "main"}}, UsageMapped: true, UsageSource: "response." + tc.path,
				Usage: map[string]any{"input_video_tokens": 10.0, "output_video_tokens": 30.0, "output_video_duration": 4.0}}
			receipt, err := readVideoReceipt(payload, "T1", videoReceiptFormat{plugin: true}, result)
			i, o, _ := videoTokenUsage(receipt.usage, false)
			if err != nil || !receipt.final || (tc.use && (i != 10 || o != 30 || generatedVideoOutputSeconds(receipt.usage) != 4)) || (!tc.use && len(receipt.usage) > 0) {
				t.Errorf("usage=%v err=%v", receipt.usage, err)
			}
		})
	}
}

// 网关成功码后面的单个任务可以由对象或列表承载。文件状态和显式任务状态不能混用。
func TestVideoGatewayTaskAndPreview(t *testing.T) {
	const url = "https://cdn.example.org/final.mp4"
	const preview = "https://cdn.example.org/preview.mp4"
	const base = `{"id":"T1","url":"` + url + `","status":`
	poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
	for _, provider := range []struct{ pkg, id string }{{"openai-videos", "newapi"}, {"newapi-video-generations-v1", "newapi-channel-2"}, {"muse2api-video", "muse2api-video"}} {
		adapter := imageParameterTestAdapter(t, provider.pkg, provider.id)
		for _, phase := range []string{"queued", "processing", "succeeded"} {
			task := `{"task_id":"T1","status":"` + phase + `","url":"` + url + `"}`
			for _, envelope := range []struct{ name, field string }{
				{"direct", `"` + phase + `"`},
				{"object", `200,"data":` + task},
				{"array", `200,"data":[` + task + `]`},
			} {
				for _, file := range []struct {
					name, fields string
					reject       bool
				}{
					{"preview", `"url":"` + preview + `","status":"failed"`, false},
					{"no-address", `"role":"preview","status":"failed"`, phase == "succeeded"},
					{"task-failure", `"url":"` + preview + `","task_status":"failed"`, true},
					{"wrong-task", `"url":"` + preview + `","task_id":"T2","status":"failed"`, true},
				} {
					t.Run(provider.id+"/"+phase+"/"+envelope.name+"/"+file.name, func(t *testing.T) {
						body := []byte(base + envelope.field + `,"file":{` + file.fields + `}}`)
						state, receipt, err := parseProtocolPoll(t.Context(), poll, body, adapter, nil)
						if file.reject {
							if err == nil {
								t.Fatal("accepted a conflict")
							}
							return
						}
						if err != nil || state.Status != protocol.NormalizeStatus(phase) {
							t.Fatalf("status=%s err=%v", state.Status, err)
						}
						if phase == "succeeded" {
							if receipt == nil || selectedVideoURL(state.Result) != url {
								t.Fatal("missing final video")
							}
						} else if state.Result != nil || receipt != nil {
							t.Fatal("returned an intermediate result")
						}
					})
				}
			}
		}
	}
}

// 任务处于生成中时，即使预览已完成或失败，也必须再次查询；只下载终态对应的成片。
func TestVideoPendingPreviewPoll(t *testing.T) {
	allowLoopbackProviderTest(t)
	for _, tc := range []struct{ pkg, id, active, final string }{
		{"muse2api-video", "muse2api-video", `{"id":"T1","status":200,"data":{"id":"T1","status":"processing","result":{"url":"VIDEO"}}`, `{"id":"T1","status":200,"data":{"id":"T1","status":"completed","result":{"url":"VIDEO"}}}`},
		{"openai-videos", "newapi", `{"id":"T1","status":"in_progress"`, `{"id":"T1","status":"completed","url":"VIDEO"}`},
		{"dashscope-happywan-video", "dashscope-happywan-video", `{"output":{"task_id":"T1","task_status":"RUNNING"}`, `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"}}`},
		{"newapi-video-generations-v1", "newapi-channel-2", `{"task_id":"T1","status":"processing"`, `{"task_id":"T1","status":"succeeded","data":[{"url":"VIDEO"}]}`},
		{"openai-videos", "newapi", `{"id":"T1","status":"in_progress","url":"VIDEO"`, `{"id":"T1","status":"completed","url":"VIDEO"}`},
		{"dashscope-happywan-video", "dashscope-happywan-video", `{"output":{"task_id":"T1","task_status":"RUNNING","video_url":"VIDEO"}`, `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"}}`},
		{"newapi-video-generations-v1", "newapi-channel-2", `{"task_id":"T1","status":"processing","data":[{"url":"VIDEO"}]`, `{"task_id":"T1","status":"succeeded","data":[{"url":"VIDEO"}]}`},
	} {
		adapter := imageParameterTestAdapter(t, tc.pkg, tc.id)
		for _, part := range []struct{ name, extra string }{
			{"alone", ""},
			{"failed", `,"file":{"url":"VIDEO?preview=1","status":"failed"}`},
			{"nested-failed", `,"file":{"url":"VIDEO?preview=1","metadata":{"status":"failed"}}`},
			{"nested-completed", `,"files":[{"url":"VIDEO?preview=1","metadata":{"status":"completed"}}]`},
			{"completed", `,"file":{"url":"VIDEO?preview=1","status":"completed"}`},
			{"ready", `,"file":{"url":"VIDEO?preview=1","status":"ready"}`},
			{"processing", `,"file":{"url":"VIDEO?preview=1","status":"processing"}`},
			{"both", `,"files":[{"role":"final","url":"VIDEO","status":"processing"},{"role":"preview","url":"VIDEO?preview=1","status":"failed"}]`},
		} {
			name := tc.id
			if strings.Contains(tc.active, "VIDEO") {
				name += "/with-url"
			}
			t.Run(name+"/"+part.name, func(t *testing.T) {
				var polls, downloads atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/clip.mp4" {
						downloads.Add(1)
						if polls.Load() != 2 || r.URL.RawQuery != "" {
							t.Error("downloaded an unfinished result")
						}
						w.Header().Set("Content-Type", "video/mp4")
						_, _ = io.WriteString(w, "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom")
						return
					}
					w.Header().Set("Content-Type", "application/json")
					raw := tc.final
					if polls.Add(1) == 1 {
						raw = tc.active + part.extra + `,"usage":{"output_video_duration":8,"output_video_tokens":100}}`
					}
					_, _ = io.WriteString(w, strings.ReplaceAll(raw, "VIDEO", "http://"+r.Host+"/clip.mp4"))
				}))
				defer server.Close()
				ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), providerAnalyticsKey{}, providerAnalyticsContext{ProviderRequestID: "T1"}), 5*time.Second)
				defer cancel()
				input := canvasGenerationInput{Mode: "video", Config: providerConfig{InterfaceType: tc.id, Model: tc.id, APIKey: "test", BaseURL: server.URL}}
				got, err := runProtocolAdapterTaskWithPolicy(ctx, input, adapter, fastVideoPollPolicy())
				if err != nil || polls.Load() != 2 || downloads.Load() != 1 || got["video"] == nil || got["usage"] != nil {
					t.Fatalf("polls=%d downloads=%d usage=%v err=%v", polls.Load(), downloads.Load(), got["usage"], err)
				}
			})
		}
	}
}
