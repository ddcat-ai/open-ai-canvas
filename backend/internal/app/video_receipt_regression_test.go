package app

import (
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestVideoJimengEnvelope(t *testing.T) {
	adapter := imageParameterTestAdapter(t, "volcengine-jimeng-video", "volcengine-jimeng-video")
	body := []byte(`{"code":10000,"data":{"task_id":"jimeng-1"},"message":"Success","status":10000}`)
	state, err := adapter.ParseCreate(t.Context(), body)
	if err != nil || state.Status != protocol.StatusPending || state.TaskID != "jimeng-1" {
		t.Fatalf("create=%+v err=%v", state, err)
	}
	if _, err := normalizeVideoResult(body, state.TaskID, adapter.Metadata(), &state); err != nil {
		t.Error(err)
	}
	poll := protocol.PollContext{TaskID: state.TaskID, Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
	s := &Service{}
	for _, tc := range []struct {
		name, raw string
		want      protocol.Status
	}{
		{"queued", `{"code":10000,"data":{"status":"in_queue"},"message":"Success","status":10000}`, protocol.StatusPending},
		{"done", `{"code":10000,"data":{"status":"done","video_url":"https://cdn.example/jimeng.mp4"},"message":"Success","status":10000}`, protocol.StatusSucceeded},
		{"rejected", `{"code":50413,"data":{"status":"done"},"message":"Post Text Risk Not Pass","status":50413}`, protocol.StatusFailed},
		{"expired", `{"code":10000,"data":{"status":"not_found"},"message":"Success","status":10000}`, protocol.StatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, _, err := parseProtocolPoll(t.Context(), poll, []byte(tc.raw), adapter, nil)
			if err != nil || v.Status != tc.want {
				t.Fatalf("poll=%+v err=%v", v, err)
			}
			log := model.ApiCallLog{Capability: "video", RequestKind: "poll", ProviderRequestID: state.TaskID, Status: model.ApiCallStatusSucceeded}
			log.ProtocolProviderID = adapter.Metadata().ID
			s.EnrichAPICallLog(&log, []byte(tc.raw))
			if protocol.NormalizeStatus(log.ProviderStatus) != tc.want {
				t.Errorf("provider status=%s want=%s", log.ProviderStatus, tc.want)
			}
			if tc.want != protocol.StatusFailed && log.Status != model.ApiCallStatusSucceeded {
				t.Errorf("log=%+v", log)
			}
		})
	}
	for _, tc := range []struct{ provider, raw string }{
		{"other", string(body)},
		{"volcengine-jimeng-video", `{"code":10000,"status":10000,"message":"Success","data":{"status":10000}}`},
		{"volcengine-jimeng-video", `{"code":10000,"status":500,"message":"Success","data":{"status":"done"}}`},
	} {
		payload, _ := decodeProviderResponsePayload([]byte(tc.raw))
		if r, e := readVideoReceipt(payload, "jimeng-1", videoFormatFor(tc.provider, ""), nil); e == nil && r.final {
			t.Errorf("accepted invalid %s receipt %s", tc.provider, tc.raw)
		}
	}
}

func TestVideoDeliveredMediaIdentity(t *testing.T) {
	for _, tc := range []struct{ pkg, id, raw string }{
		{"dashscope-wan-video", "dashscope-wan-video", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","results":[{"task_id":"T2","url":"https://unit.invalid/x.mp4"}]}}`},
		{"minimax-hailuo-video-v2", "minimax-video", `{"task":{"id":"T1","status":"succeeded"},"file":{"task_id":"T2","url":"https://unit.invalid/x.mp4"}}`},
		{"google-gemini-veo", "gemini-veo", `{"name":"T1","done":true,"response":{"generatedVideos":[{"task_id":"T2","uri":"https://unit.invalid/x.mp4"}]}}`},
		{"google-gemini-veo", "gemini-veo", `{"name":"T1","done":true,"response":{"generateVideoResponse":{"generatedSamples":[{"video":{"task_id":"T2","uri":"https://unit.invalid/x.mp4"}}]}}}`},
		{"novita-video", "novita-video", `{"task":{"task_id":"T1","status":"TASK_STATUS_SUCCEED"},"videos":[{"task_id":"T2","video_url":"https://unit.invalid/x.mp4"}]}`},
		{"yir-video", "yir-video", `{"id":"T1","status":"completed","result":{"files":[{"task_id":"T2","url":"https://unit.invalid/x.mp4"}]}}`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			adapter := imageParameterTestAdapter(t, tc.pkg, tc.id)
			poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
			for _, ids := range []string{`"task_id":"T2"`, `"taskId":"T2"`, `"task_id":"T1"`, `"id":"asset"`} {
				raw := strings.Replace(tc.raw, `"task_id":"T2"`, ids, 1)
				v, _, err := parseProtocolPoll(t.Context(), poll, []byte(raw), adapter, nil)
				if strings.Contains(ids, "T2") {
					if err == nil {
						t.Errorf("unexpected delivery of %s", raw)
					}
				} else if err != nil || v.Status != protocol.StatusSucceeded || v.Result == nil || len(v.Result.Videos) == 0 || v.Result.Videos[0].URL != "https://unit.invalid/x.mp4" {
					t.Errorf("valid %s rejected: %+v %v", raw, v, err)
				}
			}
		})
	}
}

func TestVideoLayeredUsageAndDelivery(t *testing.T) {
	const pkg = "newapi-video-generations-v1"
	const url = "newapi-channel-2"
	checkVideoReceiptCases(t, videoPollOrder(), "", []videoReceiptCase{
		{"outer-output", pkg, url, `{"task_id":"T1","status":"succeeded","usage":{"output_video_tokens":30},"data":{"task_id":"T1","video_url":"VIDEO","usage":{"input_video_tokens":10,"output_video_tokens":30}}}`, "", 700, 310},
		{"outer-input", pkg, url, `{"task_id":"T1","status":"succeeded","usage":{"input_video_tokens":10},"data":{"task_id":"T1","video_url":"VIDEO","usage":{"input_video_tokens":10,"output_video_tokens":30}}}`, "", 700, 310},
		{"text-over-video-total", pkg, url, `{"task_id":"T1","status":"succeeded","usage":{"prompt_tokens":3},"data":{"task_id":"T1","video_url":"VIDEO","usage":{"total_tokens":40}}}`, "", 600, 260},
		{"wrong-wan-media", "dashscope-wan-video", "dashscope-wan-video", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","results":[{"task_id":"T2","url":"VIDEO"}]}}`, "", 0, 0},
		{"wan-ok", "dashscope-wan-video", "dashscope-wan-video", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","results":[{"task_id":"T1","url":"VIDEO"}]}}`, "", 1500, 650},
		{"happywan-gateway-id", "dashscope-happywan-video", "dashscope-happywan-video", `{"id":"envelope","output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"},"usage":{"input_video_tokens":10,"output_video_tokens":30}}`, "", 700, 310},
	})
}

func videoFixedReceiptOrder() model.BillingOrder {
	fixed := model.BillingOrder{
		ID: "order", UserID: "user", TaskID: "task", Capability: "video", Status: model.BillingStatusRunning,
		BillingMode: "fixed_request", Quantity: 1, UnitPriceMicrocredits: 450, AmountMicrocredits: 450, MultiplierBasisPoints: 10000,
	}
	fixed.CostBillingMode, fixed.CostQuantity = "fixed_request", 1
	fixed.CostPricing = model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 60}
	return fixed
}

func TestVideoReceiptMediaBilling(t *testing.T) {
	const pkg, id = "newapi-video-generations-v1", "newapi-channel-2"
	const detail = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	const start = `{"task_id":"T1","status":"succeeded",`
	const media = `{"id":"asset","status":"succeeded","url":"VIDEO",` + detail + `}`
	for _, mode := range []struct {
		order        model.BillingOrder
		charge, cost int64
	}{
		{videoPollOrder(), 700, 310},
		{videoSecondsReceiptOrder(), 900, 540},
		{videoFixedReceiptOrder(), 450, 60},
	} {
		t.Run(mode.order.BillingMode, func(t *testing.T) {
			checkVideoReceiptCases(t, mode.order, "", []videoReceiptCase{
				{"openai-ready", "openai-videos", "newapi", start + `"output":{"url":"VIDEO","status":"ready",` + detail + `}}`, "", mode.charge, mode.cost},
				{"newapi-ready", pkg, id, start + `"output":{"url":"VIDEO","state":"READY",` + detail + `}}`, "", mode.charge, mode.cost},
				{"data-id-ready", pkg, id, `{"id":"T1","status":"completed","data":{"video_url":"VIDEO","status":"ready",` + detail + `}}`, "", mode.charge, mode.cost},
				{"data-task-ready", pkg, id, `{"task_id":"T1","status":"completed","data":{"video_url":"VIDEO","status":"ready",` + detail + `}}`, "", mode.charge, mode.cost},
				{"data-id-failed", pkg, id, `{"id":"T1","status":"completed","data":{"video_url":"VIDEO","status":"failed"}}`, "", 0, 0},
				{"data-task-failed", pkg, id, start + `"data":{"video_url":"VIDEO","status":"failed"}}`, "", 0, 0},
				{"openai-failed", "openai-videos", "newapi", start + `"output":{"url":"VIDEO","status":"failed",` + detail + `}}`, "", 0, 0},
				{"top", pkg, id, start + `"data":[{"url":"VIDEO"}],` + detail + `}`, "", mode.charge, mode.cost},
				{"asset", pkg, id, start + `"data":` + media + `}`, "", mode.charge, mode.cost},
				{"asset-list", pkg, id, start + `"data":[` + media + `]}`, "", mode.charge, mode.cost},
				{"single-item", pkg, id, start + `"data":[{"task_id":"T1","url":"VIDEO",` + detail + `}]}`, "", mode.charge, mode.cost},
				{"item-task-only", pkg, id, `{"status":"succeeded","data":[{"task_id":"T1","url":"VIDEO",` + detail + `}]}`, "", mode.charge, mode.cost},
				{"item-ignore-aggregate", pkg, id, `{"status":"succeeded","usage":{"input_video_tokens":90,"output_video_tokens":80,"output_video_duration":8},"data":[{"taskId":"T1","id":"asset","url":"VIDEO",` + detail + `}]}`, "", mode.charge, mode.cost},
				{"item-wrong-usage", pkg, id, `{"status":"succeeded","data":[{"task_id":"T1","url":"VIDEO",` + strings.Replace(detail, "T1", "T2", 1) + `}]}`, "", 0, 0},
				{"nested-two-urls", pkg, id, start + `"data":{"data":{"url":"VIDEO?preview=1","video_url":"VIDEO",` + detail + `}}}`, "", mode.charge, mode.cost},
				{"nested-two-urls-wrong-usage", pkg, id, start + `"data":{"data":{"url":"VIDEO?preview=1","video_url":"VIDEO",` + strings.Replace(detail, "T1", "T2", 1) + `}}}`, "", 0, 0},
				{"array-two-urls", pkg, id, start + `"data":[{"url":"VIDEO","video_url":"VIDEO?alternate=1",` + detail + `}]}`, "", mode.charge, mode.cost},
				{"nested", pkg, id, start + `"usage":{"total_tokens":200},"data":{"task_id":"T1","data":{"url":"VIDEO",` + detail + `}}}`, "", mode.charge, mode.cost},
				{"nested-metadata", pkg, id, start + `"data":{"data":{"metadata":{"url":"VIDEO"},` + detail + `}}}`, "", mode.charge, mode.cost},
				{"task-id-fallback", pkg, id, `{"status":"succeeded","data":{"id":"T2","url":"VIDEO",` + detail + `}}`, "", 0, 0},
				{"wrong-asset", pkg, id, start + `"data":[{"id":"asset","taskId":"T2","url":"VIDEO",` + detail + `}]}`, "", 0, 0},
				{"wrong-usage", pkg, id, start + `"data":{"task_id":"T1","url":"VIDEO",` + strings.Replace(detail, "T1", "T2", 1) + `}}`, "", 0, 0},
				{"wrong-nested-usage", pkg, id, start + `"data":{"data":{"url":"VIDEO",` + strings.Replace(detail, "T1", "T2", 1) + `}}}`, "", 0, 0},
				{"wrong-list-usage", pkg, id, start + `"data":[` + strings.Replace(media, "T1", "T2", 1) + `]}`, "", 0, 0},
				{"happywan-wrong-usage", "dashscope-happywan-video", "dashscope-happywan-video", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"},"usage":{"taskId":"T2","input_video_tokens":90,"output_video_tokens":72,"output_video_duration":7}}`, "", 0, 0},
			})
		})
	}
}

func TestVideoReceiptGatewayStatus(t *testing.T) {
	adapter := imageParameterTestAdapter(t, "openai-videos", "newapi")
	poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
	const main = `{"id":"T1","url":"https://example.org/main.mp4","status":200,"usage":{"output_video_tokens":123},"data":`
	for _, tc := range []struct {
		raw  string
		want protocol.Status
	}{
		{"queued", protocol.StatusPending}, {"processing", protocol.StatusProcessing},
		{"failed", protocol.StatusFailed}, {"cancelled", protocol.StatusCancelled},
		{"completed", protocol.StatusSucceeded},
	} {
		for _, key := range []string{"status", "state", "task_status"} {
			item := `{"task_id":"T1","url":"https://example.org/preview.mp4","` + key + `":"` + tc.raw + `"}`
			for _, data := range []string{item, "[" + item + "]"} {
				body := []byte(main + data + "}")
				state, receipt, err := parseProtocolPoll(t.Context(), poll, body, adapter, nil)
				if err != nil || state.Status != tc.want {
					t.Errorf("%s: status=%s err=%v", data, state.Status, err)
					continue
				}
				if tc.want != protocol.StatusSucceeded && (state.Result != nil || receipt != nil) {
					t.Errorf("non-success returned delivery or usage: %s", data)
				}
			}
		}
	}
}

func TestVideoReceiptGatewaySettlement(t *testing.T) {
	const pkg, id = "openai-videos", "newapi"
	const start = `{"id":"T1","url":"VIDEO","usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6},`
	const preview = `{"task_id":"T1","url":"VIDEO?preview=1","status":`
	const gateway = start + `"status":200,"data":`
	const done = start + `"status":"completed","data":`
	const ready = preview + `"ready"}`
	for _, mode := range []struct {
		order        model.BillingOrder
		charge, cost int64
	}{{videoPollOrder(), 700, 310}, {videoSecondsReceiptOrder(), 900, 540}, {videoFixedReceiptOrder(), 450, 60}} {
		for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
			order := mode.order
			order.Status = status
			t.Run(order.BillingMode+"/"+string(status), func(t *testing.T) {
				checkVideoReceiptCases(t, order, "", []videoReceiptCase{
					{"plain", pkg, id, start + `"status":"completed"}`, "", mode.charge, mode.cost},
					{"no-envelope-failed", pkg, id, start + `"data":` + preview + `"failed"}}`, "", 0, 0},
					{"http-failed", pkg, id, gateway + preview + `"failed"}}`, "", 0, 0},
					{"http-cancelled", pkg, id, gateway + preview + `"cancelled"}}`, "", 0, 0},
					{"http-failed-list", pkg, id, gateway + `[` + preview + `"failed"}]}`, "", 0, 0},
					{"http-failed-same", pkg, id, gateway + `{"task_id":"T1","url":"VIDEO","status":"failed"}}`, "", 0, 0},
					{"http-explicit", pkg, id, gateway + `{"task_id":"T1","url":"VIDEO?preview=1","task_status":"failed"}}`, "", 0, 0},
					{"http-success", pkg, id, gateway + preview + `"succeeded"}}`, "", mode.charge, mode.cost},
					{"object-ready", pkg, id, done + ready + `}`, "", mode.charge, mode.cost},
					{"list-ready", pkg, id, done + `[` + ready + `]}`, "", mode.charge, mode.cost},
					{"object-ready-without-id", pkg, id, done + `{"url":"VIDEO?preview=1","status":"ready"}}`, "", mode.charge, mode.cost},
					{"list-ready-without-id", pkg, id, done + `[{"url":"VIDEO?preview=1","status":"ready"}]}`, "", mode.charge, mode.cost},
					{"two-ready", pkg, id, done + `[{"url":"VIDEO?preview=1","status":"ready"},{"url":"VIDEO?preview=2","state":"READY"}]}`, "", mode.charge, mode.cost},
					{"wrong-task", pkg, id, done + `[{"url":"VIDEO?preview=1","task_id":"T2","status":"ready"}]}`, "", 0, 0},
					{"selected-failed", pkg, id, done + `[{"url":"VIDEO","status":"failed"}]}`, "", 0, 0},
				})
			})
		}
	}
}

func TestVideoReceiptSelectedMediaSettlement(t *testing.T) {
	const pkg, id = "newapi-video-generations-v1", "newapi-channel-2"
	const start = `{"task_id":"T1","status":"succeeded",`
	const detail = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	const selected = `{"video_url":"VIDEO",` + detail + `}`
	const ready = `"data":{"status":"ready","video_url":"VIDEO",` + detail + `}}`
	const other = `"output":{"url":"VIDEO/alternate.mp4","usage":{"task_id":"T1","input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}}`
	const preview = `"output":{"url":"VIDEO?preview=1","usage":{"task_id":"T1","input_video_tokens":5,"output_video_tokens":20,"output_video_duration":2}}`
	const root = `{"id":"T1","status":"completed","url":"VIDEO",` + detail + `,"data":`
	const muse = "muse2api-video"
	const museMain = `{"id":"T1","status":"succeeded","result":{"url":"VIDEO"},"data":{`
	const happy = "dashscope-happywan-video"
	const output = `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"`
	const happyMain = output + `,` + detail + `}`
	const happyPreview = happyMain + `,"url":"VIDEO?preview=1","usage":{"input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}`
	const altUsage = `,"usage":{"input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}}}`
	for _, tc := range []struct {
		order                                      model.BillingOrder
		charge, cost, fallbackCharge, fallbackCost int64
	}{
		{videoPollOrder(), 700, 310, 1500, 650},
		{videoSecondsReceiptOrder(), 900, 540, 990, 600},
	} {
		for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
			order := tc.order
			order.Status = status
			t.Run(order.BillingMode+"/"+string(status), func(t *testing.T) {
				checkVideoReceiptCases(t, order, "", []videoReceiptCase{
					{"nested", pkg, id, start + `"data":{"data":` + selected + `},` + other + `}`, "", tc.charge, tc.cost},
					{"preview", pkg, id, start + preview + `,"data":{"data":` + selected + `}}`, "", tc.charge, tc.cost},
					{"array", pkg, id, start + `"data":[` + selected + `],` + other + `}`, "", tc.charge, tc.cost},
					{"only-alternate-usage", pkg, id, start + `"data":{"data":{"video_url":"VIDEO"}},` + other + `}`, "", tc.fallbackCharge, tc.fallbackCost},
					{"openai-preview-output", "openai-videos", "newapi", start + `"url":"VIDEO",` + other + `}`, "", tc.fallbackCharge, tc.fallbackCost},
					{"openai-preview-data", "openai-videos", "newapi", start + `"url":"VIDEO",` + strings.Replace(other, `"output"`, `"data"`, 1) + `}`, "", tc.fallbackCharge, tc.fallbackCost},
					{"openai-selected-output", "openai-videos", "newapi", start + `"output":` + strings.Replace(selected, `"video_url"`, `"url"`, 1) + `}`, "", tc.charge, tc.cost},
					{"one-label", "openai-videos", "newapi", root + `[{"label":"a"}]}`, "", tc.charge, tc.cost},
					{"two-labels", "openai-videos", "newapi", root + `[{"label":"a"},{"label":"b"}]}`, "", tc.charge, tc.cost},
					{"text-labels", "openai-videos", "newapi", root + `["a","b"]}`, "", tc.charge, tc.cost},
					{"happy-standard", happy, happy, output + `},` + detail + `,"data":["a","b"]}`, "", tc.charge, tc.cost},
					{"happy-output", happy, happy, happyMain + `}`, "", tc.charge, tc.cost},
					{"happy-empty", happy, happy, happyMain + `,"data":[]}`, "", tc.charge, tc.cost},
					{"happy-labels", happy, happy, happyMain + `,"data":[{"label":"a"},{"label":"b"}]}`, "", tc.charge, tc.cost},
					{"happy-text-labels", happy, happy, happyMain + `,"data":["a","b"]}`, "", tc.charge, tc.cost},
					{"happy-gateway", happy, happy, happyMain + `,"id":"gateway","data":["a","b"]}`, "", tc.charge, tc.cost},
					{"happy-task", happy, happy, happyMain + `,"task_id":"T1","data":["a","b"]}`, "", tc.charge, tc.cost},
					{"happy-preview", happy, happy, happyPreview + `}`, "", tc.charge, tc.cost},
					{"happy-preview-label", happy, happy, happyPreview + `,"data":[{"label":"note"}]}`, "", tc.charge, tc.cost},
					{"happy-preview-labels", happy, happy, happyPreview + `,"data":["a","b"]}`, "", tc.charge, tc.cost},
					{"happy-preview-wrong-id", happy, happy, happyPreview + `,"data":[{"task_id":"T2"}]}`, "", 0, 0},
					{"one-preview", "openai-videos", "newapi", root + `[{"url":"VIDEO?preview=1"}]}`, "", tc.charge, tc.cost},
					{"two-previews", "openai-videos", "newapi", root + `[{"url":"VIDEO?preview=1"},{"url":"VIDEO?preview=2"}]}`, "", tc.charge, tc.cost},
					{"status-ready", pkg, id, `{"task_id":"T1","status":"completed",` + ready, "", tc.charge, tc.cost},
					{"state-ready", pkg, id, `{"task_id":"T1","state":"completed",` + ready, "", tc.charge, tc.cost},
					{"task-status-ready", pkg, id, `{"task_id":"T1","task_status":"completed",` + ready, "", tc.charge, tc.cost},
					{"muse-direct-preview", muse, muse, museMain + `"url":"VIDEO?preview=1"` + altUsage, "", tc.fallbackCharge, tc.fallbackCost},
					{"muse-nested-preview", muse, muse, museMain + `"result":{"url":"VIDEO?preview=1"}` + altUsage, "", tc.fallbackCharge, tc.fallbackCost},
					{"muse-nested-match", muse, muse, museMain + `"result":{"url":"VIDEO"},` + detail + `}}`, "", tc.charge, tc.cost},
					{"muse-nested-only", muse, muse, start + `"data":{"result":{"url":"VIDEO"},` + detail + `}}`, "", tc.charge, tc.cost},
					{"muse-ambiguous-parent", muse, muse, start + `"data":{"url":"VIDEO?preview=1","result":{"url":"VIDEO"},` + detail + `}}`, "", tc.fallbackCharge, tc.fallbackCost},
					{"muse-result-usage", muse, muse, start + `"data":{"result":{"url":"VIDEO",` + detail + `}}}`, "", tc.charge, tc.cost},
					{"muse-result-wrong-task", muse, muse, start + `"data":{"result":{"url":"VIDEO",` + strings.Replace(detail, "T1", "T2", 1) + `}}}`, "", 0, 0},
					{"muse-failed-preview", muse, muse, museMain + `"result":{"url":"VIDEO?preview=1","status":"failed"}` + altUsage, "", tc.fallbackCharge, tc.fallbackCost},
					{"muse-failed-result", muse, muse, museMain + `"result":{"url":"VIDEO","status":"failed"}` + altUsage, "", 0, 0},
					{"muse-task-and-preview", muse, muse, start + detail + `,"result":{"url":"VIDEO"},"data":{"result":{"url":"VIDEO?preview=1"}` + altUsage, "", tc.charge, tc.cost},
				})
			})
		}
	}
}

// 同一成片的挂载位置、附加标签和预览不改变交付、实扣、成本、利润或退款恢复。
// 错单用量必须在下载前拒绝，不能当成缺少用量退回到下单快照。
func TestVideoReceiptDeliveryScope(t *testing.T) {
	const detail = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	const alternate = `"usage":{"input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}`
	const start = `{"task_id":"T1","status":"succeeded","url":"VIDEO",`
	const selected = `{"task_id":"T1","url":"VIDEO",` + detail + `}`
	const label = `{"label":"mp4"}`
	const preview = `{"url":"VIDEO?preview=1",` + alternate + `}`
	const failed = `{"url":"VIDEO?preview=1","status":"failed"}`
	const happy = "dashscope-happywan-video"
	const output = `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"`
	const happyMain = output + `,` + detail + `}`
	const muse = "muse2api-video"
	const nested = `{"id":"T1","data":{"id":"T1","status":"completed","result":{"url":"VIDEO"},` + detail + `},`
	const cool = "coolhs-wan3-relay"
	const done = `{"id":"T1","wait":{"phase":"done"},"videoUrl":"VIDEO",` + detail + `,`
	wrong := strings.Replace(detail, "T1", "T2", 1)
	for _, mode := range []struct {
		order        model.BillingOrder
		charge, cost int64
	}{
		{videoPollOrder(), 700, 310},
		{videoSecondsReceiptOrder(), 900, 540},
		{videoFixedReceiptOrder(), 450, 60},
	} {
		for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
			order := mode.order
			order.Status = status
			t.Run(order.BillingMode+"/"+string(status), func(t *testing.T) {
				for _, adapter := range []struct{ pkg, id string }{
					{"openai-videos", "newapi"}, {"newapi-video-generations-v1", "newapi-channel-2"},
				} {
					t.Run(adapter.id, func(t *testing.T) {
						cases := []videoReceiptCase{
							{"no-id-conflict", adapter.pkg, adapter.id, `{"url":"VIDEO","status":"completed","data":[{"url":"VIDEO",` + wrong + `},` + label + `]}`, "", 0, 0},
							{"file-conflict", adapter.pkg, adapter.id, start + `"file":{"url":"VIDEO",` + wrong + `}}`, "", 0, 0},
							{"file", adapter.pkg, adapter.id, start + `"file":` + selected + `}`, "", mode.charge, mode.cost},
							{"files", adapter.pkg, adapter.id, start + `"files":[` + preview + "," + selected + `]}`, "", mode.charge, mode.cost},
							{"empty-task", adapter.pkg, adapter.id, start + detail + `,"task":{}}`, "", mode.charge, mode.cost},
						}
						for _, item := range []struct{ name, rows string }{
							{"alone", selected}, {"after", selected + "," + label}, {"before", label + "," + selected},
							{"text", selected + `,"label"`}, {"mixed", `"tag",` + selected + "," + label},
						} {
							body := start + `"data":[` + item.rows + `]}`
							cases = append(cases,
								videoReceiptCase{item.name, adapter.pkg, adapter.id, body, "", mode.charge, mode.cost},
								videoReceiptCase{item.name + "-conflict", adapter.pkg, adapter.id, strings.Replace(body, detail, wrong, 1), "", 0, 0},
							)
						}
						checkVideoReceiptCases(t, order, "", cases)
					})
				}
				const pkg, channel = "newapi-video-generations-v1", "newapi-channel-2"
				checkVideoReceiptCases(t, order, "", []videoReceiptCase{
					{"task-tag", pkg, channel, start + detail + `,"data":["label"]}`, "", mode.charge, mode.cost},
					{"task-label", pkg, channel, start + detail + `,"data":[` + label + `]}`, "", mode.charge, mode.cost},
					{"only-item-id", pkg, channel, `{"status":"succeeded",` + alternate + `,"data":[` + selected + "," + label + `]}`, "", mode.charge, mode.cost},
					{"selected-plus-preview", "openai-videos", "newapi", start + `"data":[` + selected + "," + preview + `]}`, "", mode.charge, mode.cost},
					{"preview-first", "openai-videos", "newapi", start + `"data":[` + preview + "," + selected + `]}`, "", mode.charge, mode.cost},
					{"happy-standard", happy, happy, output + `},` + detail + `,"task":{}}`, "", mode.charge, mode.cost},
					{"happy-output", happy, happy, happyMain + `}`, "", mode.charge, mode.cost},
					{"happy-empty-task", happy, happy, happyMain + `,"task":{}}`, "", mode.charge, mode.cost},
					{"happy-matching-task", happy, happy, happyMain + `,"task":{"id":"T1"}}`, "", mode.charge, mode.cost},
					{"happy-preview-task", happy, happy, happyMain + `,"task":{"id":"T1","url":"VIDEO?preview=1",` + alternate + `}}`, "", mode.charge, mode.cost},
					{"happy-task-conflict", happy, happy, happyMain + `,"task":{"id":"T2"}}`, "", 0, 0},
					{"happy-wrong", happy, happy, output + `,` + wrong + `}}`, "", 0, 0},
					{"happy-wrong-task", happy, happy, output + `,` + wrong + `},"task":{"id":"T1"}}`, "", 0, 0},
					{"cool-file", cool, cool, done + `"file":` + failed + `}`, "", mode.charge, mode.cost},
					{"cool-output", cool, cool, done + `"output":` + failed + `}`, "", mode.charge, mode.cost},
					{"cool-ready", cool, cool, done + `"file":{"url":"VIDEO?preview=1","status":"ready"}}`, "", mode.charge, mode.cost},
					{"cool-data", cool, cool, done + `"data":{"url":"VIDEO?preview=1","status":"ready"}}`, "", mode.charge, mode.cost},
					{"cool-job", cool, cool, `{"job":{"id":"T1","wait":{"phase":"done"},"videoUrl":"VIDEO"},` + detail + `,"file":` + failed + `}`, "", mode.charge, mode.cost},
					{"muse-file", muse, muse, nested + `"file":` + failed + `}`, "", mode.charge, mode.cost},
					{"muse-root", muse, muse, nested + `"status":"completed","file":` + failed + `}`, "", mode.charge, mode.cost},
					{"muse-alone", muse, muse, nested + `"code":0}`, "", mode.charge, mode.cost},
				})
			})
		}
	}
}

// 对照同一回执加减网关包装、标签和附加成片。正常结算与退款恢复都要校验实际账单及利润。
func TestVideoReceiptEnvelopeSettlement(t *testing.T) {
	const detail = `"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	const wrong = `"usage":{"task_id":"T2","output_video_tokens":30}`
	const other = `"usage":{"taskId":"T1","input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}`
	const happy = "dashscope-happywan-video"
	const output = `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO"},`
	const primary = `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"VIDEO",` + detail + `},`
	const task = `"task":{"id":"T1",`
	const oa, api = "openai-videos", "newapi"
	const main = `{"id":"T1","status":"completed","url":"VIDEO",`
	const anon = `{"status":"completed","url":"VIDEO",` + detail
	const file = `"file":{"task_id":"T1","url":"VIDEO",` + detail + `}}`
	const muse = "muse2api-video"
	const preview = `,"file":{"url":"VIDEO?preview=1","status":"failed"}`
	const nested = `"data":{"id":"T1","status":"completed","result":{"url":"VIDEO"},` + detail + `}`
	const http = `{"id":"T1","status":200,`
	const httpMain = http + `"url":"VIDEO",` + detail + `,"data":{"id":"T1","status":"completed"}`
	const pkg, channel = "newapi-video-generations-v1", "newapi-channel-2"
	const list = `{"task_id":"T1","status":"succeeded","data":[`
	const first = `{"url":"VIDEO",` + other + `}`
	const bad = `{"url":"VIDEO",` + wrong + `}`
	const second = `{"url":"VIDEO?second=1"}`
	for _, mode := range []struct {
		order                                model.BillingOrder
		charge, cost, fallback, fallbackCost int64
	}{
		{videoPollOrder(), 700, 310, 1500, 650},
		{videoSecondsReceiptOrder(), 900, 540, 990, 600},
		{videoFixedReceiptOrder(), 450, 60, 450, 60},
	} {
		for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
			order := mode.order
			order.Status = status
			t.Run(order.BillingMode+"/"+string(status), func(t *testing.T) {
				checkVideoReceiptCases(t, order, "", []videoReceiptCase{
					{"happy-top", happy, happy, output + detail + `}`, "", mode.charge, mode.cost},
					{"happy-task", happy, happy, output + task + detail + `}}`, "", mode.charge, mode.cost},
					{"happy-meta", happy, happy, output + task + `"metadata":{` + detail + `}}}`, "", mode.charge, mode.cost},
					{"happy-task-wrong", happy, happy, output + task + wrong + `}}`, "", 0, 0},
					{"happy-meta-wrong", happy, happy, output + detail + `,` + task + `"metadata":{` + wrong + `}}}`, "", 0, 0},
					{"happy-primary", happy, happy, primary + task + other + `}}`, "", mode.charge, mode.cost},
					{"happy-preview-meta", happy, happy, output + task + `"url":"VIDEO?preview=1","metadata":{` + other + `}}}`, "", mode.fallback, mode.fallbackCost},
					{"openai-empty", oa, api, main + detail + `,"task":{}}`, "", mode.charge, mode.cost},
					{"openai-task", oa, api, main + detail + `,"task":{"id":"T1"}}`, "", mode.charge, mode.cost},
					{"openai-primary", oa, api, main + detail + `,` + task + other + `}}`, "", mode.charge, mode.cost},
					{"openai-file", oa, api, main + file, "", mode.charge, mode.cost},
					{"openai-task-file", oa, api, main + `"task":{"id":"T1"},` + file, "", mode.charge, mode.cost},
					{"openai-task-file-wrong", oa, api, main + `"task":{"id":"T1"},"file":{"url":"VIDEO",` + wrong + `}}`, "", 0, 0},
					{"no-id", oa, api, anon + `}`, "", mode.charge, mode.cost},
					{"only-task-id", oa, api, anon + `,"task":{"id":"T1"}}`, "", mode.charge, mode.cost},
					{"gateway-unbound", "seedance-v2-gateway", "seedance-v2-gateway", `{"usage":{"total_tokens":200,"output_video_duration":9},` + task + `"status":"succeeded","outputs":["VIDEO"]}}`, "", mode.fallback, mode.fallbackCost},
					{"gateway-bound", "seedance-v2-gateway", "seedance-v2-gateway", `{` + detail + `,` + task + `"status":"succeeded","outputs":["VIDEO"]}}`, "", mode.charge, mode.cost},
					{"gateway-foreign", "seedance-v2-gateway", "seedance-v2-gateway", `{` + wrong + `,` + task + `"status":"succeeded","outputs":["VIDEO"]}}`, "", 0, 0},
					{"no-id-label", oa, api, anon + `,"data":[{"label":"mp4"}]}`, "", mode.charge, mode.cost},
					{"no-id-text", oa, api, anon + `,"data":["x"]}`, "", mode.charge, mode.cost},
					{"no-id-task-label", oa, api, `{"status":"completed","url":"VIDEO","task":{` + detail + `},"data":["x"]}`, "", mode.charge, mode.cost},
					{"unbound-group", pkg, channel, `{"status":"completed","task":{` + other + `},"data":[{"task_id":"T1","url":"VIDEO",` + detail + `}]}`, "", mode.charge, mode.cost},
					{"muse", muse, muse, `{"id":"T1",` + nested + preview + `}`, "", mode.charge, mode.cost},
					{"muse-http", muse, muse, http + nested + preview + `}`, "", mode.charge, mode.cost},
					{"muse-http-alone", muse, muse, http + nested + `}`, "", mode.charge, mode.cost},
					{"muse-http-wrong", muse, muse, http + strings.Replace(nested, "T1", "T2", 1) + preview + `}`, "", 0, 0},
					{"openai-http", oa, api, httpMain + preview + `}`, "", mode.charge, mode.cost},
					{"openai-http-alone", oa, api, httpMain + `}`, "", mode.charge, mode.cost},
					{"newapi-http", pkg, channel, httpMain + preview + `}`, "", mode.charge, mode.cost},
					{"newapi-http-alone", pkg, channel, httpMain + `}`, "", mode.charge, mode.cost},
					{"newapi-task", pkg, channel, main + task + detail + `}}`, "", mode.charge, mode.cost},
					{"newapi-task-wrong", pkg, channel, main + detail + `,` + task + wrong + `}}`, "", 0, 0},
					{"single-wrong", pkg, channel, list + bad + `]}`, "", 0, 0},
					{"multi-wrong-first", pkg, channel, list + bad + "," + second + `]}`, "", 0, 0},
					{"multi-wrong-second", pkg, channel, list + second + "," + bad + `],` + detail + `}`, "", 0, 0},
					{"multi-wrong-duplicate", pkg, channel, list + first + "," + bad + `]}`, "", 0, 0},
					{"multi-failed", pkg, channel, list + first + `,{"url":"VIDEO?second=1","status":"failed"}]}`, "", 0, 0},
				})
				checkVideoReceiptAdapters(t, order, "", []videoReceiptCase{
					{"multi-partial", pkg, channel, list + first + "," + second + `]}`, "", mode.fallback, mode.fallbackCost},
					{"multi-task", pkg, channel, list + first + "," + second + `],` + detail + `}`, "", mode.charge, mode.cost},
					{"multi-preview", pkg, channel, list + second + "," + first + `],` + detail + preview + `}`, "", mode.charge, mode.cost},
				}, imageParameterTestAdapter, 2)
			})
		}
	}
}

func TestVideoReceiptWithoutMediaSelection(t *testing.T) {
	const media = `"data":{"data":{"video_url":"film","usage":{"total_tokens":40}}}`
	for _, tc := range []struct {
		name, other string
		want        int64
	}{
		{"unique", "", 40},
		{"ambiguous", `,"output":{"url":"preview","usage":{"total_tokens":20}}`, 0},
		{"task-total", `,"output":{"url":"preview","usage":{"total_tokens":20}},"usage":{"total_tokens":80}`, 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, ok := decodeProviderResponsePayload([]byte(`{"task_id":"T1","status":"succeeded",` + media + tc.other + `}`))
			if !ok {
				t.Fatal("invalid test payload")
			}
			receipt, err := readVideoReceipt(payload, "T1", videoReceiptFormat{mediaList: true}, nil)
			if _, output, _ := videoTokenUsage(receipt.usage, false); err != nil || output != tc.want {
				t.Fatalf("usage=%v want=%d err=%v", receipt.usage, tc.want, err)
			}
		})
	}
}

func TestVideoReceiptMultipleDeliveriesRequireTaskUsage(t *testing.T) {
	result := &protocol.Result{Videos: []protocol.MediaReference{{URL: "one"}, {URL: "two"}}}
	for _, tc := range []struct {
		name, body string
		want       int64
	}{
		{"partial", `{"task_id":"T1","url":"one","usage":{"total_tokens":40},"data":[{"url":"one"},{"url":"two"}]}`, 0},
		{"aggregate", `{"task_id":"T1","usage":{"total_tokens":80},"data":[{"url":"one","usage":{"total_tokens":40}},{"url":"two"}]}`, 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, _ := decodeProviderResponsePayload([]byte(tc.body))
			r, err := readVideoReceipt(payload, "T1", videoReceiptFormat{mediaList: true, plugin: true}, result)
			if _, tokens, _ := videoTokenUsage(r.usage, false); err != nil || tokens != tc.want {
				t.Fatalf("usage=%v err=%v", r.usage, err)
			}
		})
	}
}

func TestVideoReceiptMappedMedia(t *testing.T) {
	const main = "https://cdn.example.org/clip.mp4"
	const preview = "https://cdn.example.org/preview.mp4"
	const usage = `{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}`
	const alternate = `{"input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}`
	for _, tc := range []struct {
		pkg, id, body string
		want          bool
	}{
		{"volcengine-ark-seedance", "volcengine-ark-video", `{"id":"T1","status":"succeeded","content":{"video_url":"` + main + `"},"url":"` + preview + `","usage":` + alternate + `}`, false},
		{"dashscope-happywan-video", "dashscope-happywan-video", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","video_url":"` + main + `","usage":` + usage + `},"url":"` + preview + `","usage":` + alternate + `}`, true},
		{"wenew-h3-video", "wenew-h3-video", `{"id":"T1","status":"succeeded","result":{"download_url":"` + main + `"},"billing":` + usage + `,"output":{"url":"` + preview + `","usage":` + alternate + `}}`, true},
		{"seedance-v2-gateway", "seedance-v2-gateway", `{"task":{"id":"T1","status":"succeeded","outputs":["` + main + `"],"metadata":{"url":"` + preview + `","usage":` + alternate + `}}}`, false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			a := imageParameterTestAdapter(t, tc.pkg, tc.id)
			state, _, err := parseProtocolPoll(t.Context(), protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}, []byte(tc.body), a, nil)
			if err != nil || state.Status != protocol.StatusSucceeded || selectedVideoURL(state.Result) != main {
				t.Fatalf("status=%s err=%v", state.Status, err)
			}
			log := model.ApiCallLog{Capability: "video", RequestKind: "poll", ProviderRequestID: "T1", Status: model.ApiCallStatusSucceeded}
			log.ProtocolProviderID = tc.id
			(&Service{}).enrichProviderCallLog(&log, []byte(tc.body), state.Result)
			seconds := generatedVideoOutputSeconds(state.Result.Usage)
			if log.UsageAvailable != tc.want || (tc.want && (seconds != 4 || log.InputTokens != 10 || log.OutputTokens != 30)) || (!tc.want && seconds != 0) {
				t.Fatalf("tokens=%d/%d seconds=%v", log.InputTokens, log.OutputTokens, seconds)
			}
		})
	}
}

func TestVideoReceiptUsageScope(t *testing.T) {
	const detail = `"usage":{"input_video_tokens":10,"output_video_tokens":30,"output_video_duration":3.6}`
	for _, tc := range []struct {
		name, raw string
		format    videoReceiptFormat
		mapped    map[string]any
		reject    bool
	}{
		{"mapped-conflict", `{"status":"succeeded"}`, videoReceiptFormat{}, map[string]any{"task_id": "T2", "total_tokens": 40.0}, true},
		{"inferred-id", `{"id":"T1","usage":{"task_id":"T2","total_tokens":40}}`, videoReceiptFormat{}, nil, true},
		{"alias-conflict", `{"usage":{"task_id":"T1","taskId":"T2","total_tokens":40}}`, videoReceiptFormat{}, nil, true},
		{"bad-id", `{"usage":{"task_id":42,"total_tokens":40}}`, videoReceiptFormat{}, nil, true},
		{"gateway", `{"task":{"id":"T1","metadata":{"usage":{"taskId":"T2","total_tokens":40}}}}`, videoReceiptFormat{}, nil, true},
		{"batch-conflict", `{"data":[{"id":"T1","status":"succeeded"}]}`, videoReceiptFormat{taskList: true}, map[string]any{"taskId": "T2", "total_tokens": 40.0}, true},
		{"batch-unselected", `{"data":[{"id":"T2","usage":{"task_id":"T2","total_tokens":40}},{"id":"T1","status":"succeeded"}]}`, videoReceiptFormat{taskList: true}, nil, false},
		{"multiple-outputs", `{"task_id":"T1","data":[{"url":"one",` + detail + `},{"url":"two"}]}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"unidentified-task", `{"data":[{"id":"T2","status":"succeeded","url":"one",` + detail + `}]}`, videoReceiptFormat{mediaList: true}, nil, true},
		{"unselected-media", `{"task_id":"T1","data":{"data":{"url":"two",` + detail + `}}}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"item-unselected", `{"data":[{"task_id":"T1","url":"two",` + detail + `}]}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"item-no-task", `{"data":[{"url":"one",` + detail + `}]}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"item-no-usage", `{"data":[{"task_id":"T1","url":"one"}],` + detail + `}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"item-multiple", `{"data":[{"task_id":"T1","url":"one",` + detail + `},{"task_id":"T1","url":"two"}]}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"item-wrong-task", `{"data":[{"task_id":"T2","url":"one",` + detail + `}]}`, videoReceiptFormat{mediaList: true}, nil, true},
		{"other-root", `{"task_id":"T1","video_url":"two",` + detail + `,"data":[{"url":"one"}]}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"other-data", `{"task_id":"T1","data":{"url":"two",` + detail + `},"output":{"url":"one"}}`, videoReceiptFormat{mediaList: true}, nil, false},
		{"unrelated", `{"task_id":"T1","referenceVideos":[{` + detail + `}]}`, videoReceiptFormat{mediaList: true}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, ok := decodeProviderResponsePayload([]byte(tc.raw))
			if !ok {
				t.Fatal("invalid test payload")
			}
			id := "T1"
			if tc.name == "inferred-id" {
				id = ""
			}
			result := &protocol.Result{Usage: tc.mapped, Videos: []protocol.MediaReference{{URL: "one"}}}
			r, err := readVideoReceipt(payload, id, tc.format, result)
			if (tc.reject && err != errVideoReceiptID) || (!tc.reject && err != nil) || len(r.usage) != 0 {
				t.Fatalf("receipt=%+v err=%v", r, err)
			}
		})
	}
}

func TestVideoMediaReadiness(t *testing.T) {
	for _, status := range []string{"processing", "failed", "ready"} {
		payload, _ := decodeProviderResponsePayload([]byte(`{"task":{"id":"T1","status":"` + status + `"},"file":{"status":"ready","url":"one"},"usage":{"total_tokens":40}}`))
		r, err := readVideoReceipt(payload, "T1", videoReceiptFormat{}, nil)
		if err != nil || r.status != status || r.final || r.usage != nil {
			t.Errorf("media overrode task status %s: %+v %v", status, r, err)
		}
	}
	for _, tc := range []struct{ pkg, id, raw string }{
		{"openai-videos", "newapi", `{"task_id":"T1","status":"completed","output":{"url":"https://unit.invalid/x.mp4","status":"ready"}}`},
		{"newapi-video-generations-v1", "newapi-channel-2", `{"task_id":"T1","status":"completed","output":{"url":"https://unit.invalid/x.mp4","status":"ready"}}`},
		{"dashscope-wan-video", "dashscope-wan-video", `{"output":{"task_id":"T1","task_status":"SUCCEEDED","results":[{"task_id":"T1","url":"https://unit.invalid/x.mp4","status":"ready"}]}}`},
		{"minimax-hailuo-video-v2", "minimax-video", `{"task":{"id":"T1","status":"succeeded"},"file":{"id":"file-1","status":"ready","url":"https://unit.invalid/x.mp4"}}`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			adapter := imageParameterTestAdapter(t, tc.pkg, tc.id)
			poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
			for _, field := range []string{`"status":"ready"`, `"state":"READY"`, `"task_status":"ready"`, `"status":"processing"`, `"status":"failed"`, `"status":"ready","taskId":"T2"`} {
				body := strings.Replace(tc.raw, `"status":"ready"`, field, 1)
				state, _, err := parseProtocolPoll(t.Context(), poll, []byte(body), adapter, nil)
				if field == `"status":"ready"` || field == `"state":"READY"` {
					if err != nil || state.Status != protocol.StatusSucceeded || !protocolResultHasOutput("video", state.Result) {
						t.Errorf("rejected media %s: %+v %v", field, state, err)
					}
				} else if err == nil {
					t.Errorf("accepted invalid media %s", body)
				}
			}
		})
	}
}

func TestVideoLateSuccessUsagePriority(t *testing.T) {
	const detail = `{"input_video_tokens":10,"output_video_tokens":30}`
	const total = `{"total_tokens":40}`
	const output = `{"output_video_tokens":30}`
	for _, tc := range []struct {
		name, first, second string
		charge, cost        int64
	}{
		{"late-total", detail, total, 700, 310},
		{"late-output", detail, output, 700, 310},
		{"late-detail", total, detail, 700, 310},
		{"late-total-after-output", output, total, 1100, 470},
		{"late-output-after-total", total, output, 1100, 470},
		{"explicit-zero", `{"input_video_tokens":0,"output_video_tokens":0}`, total, 0, 0},
	} {
		for _, mode := range []string{"merged", "separate"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				order := videoPollOrder()
				order.ProviderRequestID, order.TaskID = "T1", "task"
				s, db := videoSettlementFixture(t, order)
				base := model.ApiCallLog{ID: "root", UserID: order.UserID, BillingOrderID: order.ID, TaskID: order.TaskID, RequestKind: "create", Capability: "video", ProviderRequestID: "T1", Status: model.ApiCallStatusSucceeded, CreatedAt: time.Now()}
				if mode == "merged" {
					if err := db.Create(&base).Error; err != nil {
						t.Fatal(err)
					}
				}
				for i, usage := range []string{tc.first, tc.second} {
					poll := base
					poll.ID = []string{"first", "second"}[i]
					poll.RequestKind = "poll"
					poll.CreatedAt = base.CreatedAt.Add(time.Duration(i+1) * time.Second)
					s.EnrichAPICallLog(&poll, []byte(`{"id":"T1","status":"succeeded","usage":`+usage+`}`))
					if mode == "merged" {
						if m, e := s.mergeAsyncMediaAPICallLog(poll); e != nil || !m {
							t.Fatalf("merge %v %v", m, e)
						}
					} else if err := db.Create(&poll).Error; err != nil {
						t.Fatal(err)
					}
				}
				if e := s.SettleBilling(order.ID, "T1"); e != nil {
					t.Fatal(e)
				}
				assertVideoReceiptCharge(t, s, order.ID, tc.charge, tc.cost)
			})
		}
	}
}

func TestVideoUsageSupplementBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, primary, secondary, kind string
		input, output                  int64
	}{
		{"zero-input", `{"input_video_tokens":0}`, `{"input_video_tokens":0,"output_video_tokens":30}`, model.VideoTokensDetail, 0, 30},
		{"conflicting-zero", `{"input_video_tokens":0}`, `{"input_video_tokens":10,"output_video_tokens":30}`, "", 0, 0},
		{"invalid-input", `{"input_video_tokens":-1}`, `{"input_video_tokens":10,"output_video_tokens":30}`, "", 0, 0},
		{"no-mixing", `{"input_video_tokens":10}`, `{"output_video_tokens":30}`, "", 0, 0},
		{"primary-detail", `{"input_video_tokens":10,"output_video_tokens":30}`, `{"input_video_tokens":0,"output_video_tokens":0}`, model.VideoTokensDetail, 10, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outer, _ := decodeProviderResponsePayload([]byte(tc.primary))
			inner, _ := decodeProviderResponsePayload([]byte(tc.secondary))
			outer["output_video_duration"] = 3.6
			got := supplementVideoUsage(outer, inner, false)
			input, output, kind := videoTokenUsage(got, false)
			if input != tc.input || output != tc.output || kind != tc.kind || generatedVideoOutputSeconds(got) != 3.6 {
				t.Fatalf("usage=%v, input=%d output=%d kind=%s", got, input, output, kind)
			}
		})
	}
}

func TestVideoReceiptOwnerAndCapability(t *testing.T) {
	for _, scenario := range []string{"other-user", "merge-other-user", "other-capability", "missing-user", "missing-capability", "team"} {
		t.Run(scenario, func(t *testing.T) {
			order := videoPollOrder()
			order.TaskID, order.ProviderRequestID, order.ChannelID = "task", "T1", "channel"
			owner := order.UserID
			if scenario == "team" {
				order.TeamID = "team"
				owner = model.TeamContentKey(order.TeamID)
			}
			s, db := videoSettlementFixture(t, order)
			root := model.ApiCallLog{ID: "root", UserID: owner, TaskID: order.TaskID, ChannelID: order.ChannelID, BillingOrderID: order.ID,
				ProviderRequestID: "T1", RequestKind: "create", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded",
				UsageAvailable: true, VideoTokenKind: model.VideoTokensDetail, InputTokens: 10, OutputTokens: 30, CreatedAt: time.Now().Add(-time.Minute)}
			if err := db.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			later := root
			later.ID, later.CreatedAt, later.RequestKind = "later", time.Now(), "poll"
			later.InputTokens, later.OutputTokens = 50, 60
			switch scenario {
			case "other-user", "merge-other-user":
				later.UserID = "other"
			case "other-capability":
				later.Capability = "image"
			case "missing-user":
				later.UserID = ""
			case "missing-capability":
				later.Capability = ""
			case "team":
				later.UserID = order.UserID
			}
			if scenario == "merge-other-user" {
				if merged, err := s.mergeAsyncMediaAPICallLog(later); err != nil || merged {
					t.Fatalf("foreign receipt merged=%v err=%v", merged, err)
				}
			} else if err := db.Create(&later).Error; err != nil {
				t.Fatal(err)
			}
			usage, err := s.repo.BillingUsage(order.ID)
			if err != nil || usage.InputTokens != 10 || usage.OutputTokens != 30 {
				t.Errorf("wrong usage=%+v err=%v", usage, err)
			}
			if scenario == "team" {
				return // 团队归属按任务空间校验，此处不创建团队资金池。
			}
			if err := s.SettleBilling(order.ID, "T1"); err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, order.ID, 700, 310)
		})
	}
}

func TestVideoUsagePriorityDoesNotCrossRequests(t *testing.T) {
	order := videoPollOrder()
	s, db := videoSettlementFixture(t, order)
	latest := model.ApiCallLog{ID: "latest", UserID: order.UserID, TaskID: "task", ChannelID: "channel", BillingOrderID: order.ID, ProviderRequestID: "T1",
		Capability: "video", RequestKind: "poll", Status: model.ApiCallStatusSucceeded, ProviderStatus: "done", CreatedAt: time.Now(),
		UsageAvailable: true, VideoTokenKind: model.VideoTokensTotal, OutputTokens: 40}
	if err := db.Create(&latest).Error; err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"user", "task", "channel", "request", "missing-id"} {
		other := latest
		other.ID = key
		other.CreatedAt = latest.CreatedAt.Add(-time.Minute)
		other.VideoTokenKind, other.InputTokens, other.OutputTokens = model.VideoTokensDetail, 10, 30
		switch key {
		case "user":
			other.UserID = "other"
		case "task":
			other.TaskID = "other"
		case "channel":
			other.ChannelID = "other"
		case "request":
			other.ProviderRequestID = "T2"
		case "missing-id":
			other.ProviderRequestID = ""
		}
		if err := db.Create(&other).Error; err != nil {
			t.Fatal(err)
		}
	}
	usage, err := s.repo.BillingUsage(order.ID)
	if err != nil || usage.InputTokens != 0 || usage.OutputTokens != 40 {
		t.Fatalf("usage=%+v err=%v", usage, err)
	}
}

func TestVideoAdmissionReceiptIsNotUsage(t *testing.T) {
	s, db := newMediaRecoveryTestService(t)
	o := videoPollOrder()
	o.TaskID, o.ProviderRequestID = "task", "T1"
	seedVideoSettlement(t, db, o)
	a := imageParameterTestAdapter(t, "video-order-v1", "video-order-v1")
	b := []byte(`{"id":"T1","receipt_state":"admitted","usage":{"total_tokens":40}}`)
	v, err := a.(protocol.ReceiptAdapter).ParseReceipt(t.Context(), b)
	if err != nil || v.TaskID != "T1" {
		t.Fatalf("receipt=%+v err=%v", v, err)
	}
	log := model.ApiCallLog{ID: "receipt", UserID: o.UserID, TaskID: o.TaskID, Capability: "video", BillingOrderID: o.ID, RequestKind: "receipt", Path: "/v1/video-receipts", Method: "GET", Status: model.ApiCallStatusSucceeded}
	s.EnrichAPICallLog(&log, b)
	if log.UsageAvailable {
		t.Error("admission receipt marked billable")
	}
	if err := s.LogAPICall(log); err != nil {
		t.Fatal(err)
	}
	poll := model.ApiCallLog{ID: "poll", UserID: o.UserID, TaskID: o.TaskID, Capability: "video", BillingOrderID: o.ID, RequestKind: "poll", ProviderRequestID: "T1", Method: "GET", Status: model.ApiCallStatusSucceeded}
	s.EnrichAPICallLog(&poll, []byte(`{"id":"T1","status":"succeeded"}`))
	if err := s.LogAPICall(poll); err != nil {
		t.Fatal(err)
	}
	if err := s.SettleBilling(o.ID, "T1"); err != nil {
		t.Fatal(err)
	}
	assertVideoReceiptCharge(t, s, o.ID, 1500, 650)
}
