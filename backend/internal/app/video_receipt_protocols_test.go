package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// 每个包都经真实适配器解析。新增协议若改变了任务、用量或地址的位置，必须提供成功对照。
func TestVideoReceiptAllPackagedProtocols(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "plugin-packages", "*.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := protocol.InspectPluginPackage(data)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if !slices.ContainsFunc(pkg.Manifest.Contributes.Providers, func(p protocol.ManifestProvider) bool {
			return slices.Contains(p.Capabilities, protocol.CapabilityVideo)
		}) {
			continue
		}
		adapters, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for _, adapter := range adapters {
			if slices.Contains(adapter.Metadata().Categories, protocol.CapabilityVideo) {
				count++
				t.Run(adapter.Metadata().ID, func(t *testing.T) { checkPackagedVideoReceipt(t, adapter) })
			}
		}
	}
	if count == 0 {
		t.Fatal("no video protocols loaded")
	}
	t.Logf("checked %d video providers", count)
}

// USAGE 放在整单用量所属的任务层，避免把网关的总量当作批内单个任务的用量。
func packagedVideoReceipt(id string) string {
	switch id {
	case "autodl-comfyui":
		return `{"code":0,"data":{"task_id":"T1","status":"succeeded","results":["MAIN"]}USAGE}`
	case "atlascloud-video":
		return `{"data":{"id":"T1","status":"succeeded","outputs":["MAIN"]}USAGE}`
	case "coolhs-wan3-relay":
		return `{"id":"T1","wait":{"phase":"done"},"videoUrl":"MAIN"USAGE}`
	case "dashscope-wan-video", "dashscope-wan3-video", "dashscope-minimax-video", "dashscope-happywan-video", "haryai-happywan":
		return `{"output":{"task_id":"T1","task_status":"succeeded","video_url":"MAIN"}USAGE}`
	case "gemini-veo":
		return `{"name":"T1","done":true,"response":{"generatedVideos":[{"uri":"MAIN"}]}USAGE}`
	case "kling-v4-official":
		return `{"code":0,"data":[{"id":"T2","status":"failed","usage":{"total_tokens":999}},{"id":"T1","status":"succeeded","outputs":[{"type":"video","url":"MAIN"}]USAGE}]}`
	case "metaso-h3", "minimax-video":
		return `{"task_id":"T1","task":{"id":"T1","status":"succeeded","content":{"url":"MAIN"}USAGE}}`
	case "seedance-v2-gateway":
		return `{"task":{"id":"T1","status":"succeeded","outputs":["MAIN"]USAGE}}`
	case "volcengine-jimeng-video":
		return `{"code":10000,"message":"Success","data":{"task_id":"T1","status":"done","video_url":"MAIN"}USAGE}`
	case "volcengine-mediakit-video-depth", "volcengine-mediakit-enhance-video":
		return `{"task_id":"T1","status":"succeeded","result":{"video_url":"MAIN"}USAGE}`
	case "wenew-h3-video":
		return `{"id":"T1","status":"succeeded","result":{"download_url":"MAIN"}USAGE}`
	case "yir-video":
		return `{"id":"T1","status":"succeeded","result":{"files":[{"url":"MAIN"}]}USAGE}`
	case "fal-queue-video", "pika-via-fal", "xai-video":
		return `{"id":"T1","status":"succeeded","video":{"url":"MAIN"}USAGE}`
	case "replicate-prediction-video":
		return `{"id":"T1","status":"succeeded","output":["MAIN"]USAGE}`
	case "runninghub-workflow":
		return `{"id":"T1","status":"succeeded","data":{"url":"MAIN"}USAGE}`
	case "video-order-v1":
		// 此协议仅通过独立的 /content 下载，轮询不返回素材。
		return `{"id":"T1","status":"succeeded"USAGE}`
	case "manchuang-seedance", "maxforai-videos":
		return `{"id":"T1","status":"succeeded","metadata":{"url":"MAIN"}USAGE}`
	default:
		return `{"id":"T1","status":"succeeded","url":"MAIN"USAGE}`
	}
}

func checkPackagedVideoReceipt(t *testing.T, adapter protocol.Adapter) {
	meta := adapter.Metadata()
	const main = "https://cdn.example.org/final.mp4"
	const usage = `,"usage":{"task_id":"T1","input_video_tokens":10,"output_video_tokens":30,"output_video_duration":4}`
	template := strings.ReplaceAll(packagedVideoReceipt(meta.ID), "MAIN", main)
	withUsage := strings.Replace(template, "USAGE", usage, 1)
	withoutUsage := strings.Replace(template, "USAGE", "", 1)
	previewKey := "output"
	if strings.Contains(template, `"output":`) {
		previewKey = "data"
	}
	preview := `,"` + previewKey + `":{"url":"https://cdn.example.org/preview.mp4","usage":{"input_video_tokens":30,"output_video_tokens":50,"output_video_duration":6}}`
	file := `,"file":{"url":"` + main + `",`
	// 独立下载协议在轮询时没有可核对的成片地址，不能直接放过失败的文件。
	noSelection := meta.ID == "video-order-v1"
	previewFile := `{"url":"https://cdn.example.org/preview.mp4","status":"failed","usage":{"input_video_tokens":99,"output_video_tokens":99,"output_video_duration":9}}`
	previewMetadata := `{"url":"https://cdn.example.org/preview.mp4","metadata":{"status":"failed","usage":{"input_video_tokens":99,"output_video_tokens":99,"output_video_duration":9}}}`
	add := func(body, fields string) string { return strings.TrimSuffix(body, "}") + fields + "}" }
	pending := strings.NewReplacer(`"succeeded"`, `"processing"`, `"done":true`, `"done":false`, `:"done"`, `:"processing"`).Replace(withUsage)
	poll := protocol.PollContext{TaskID: "T1", Request: protocol.GenerationRequest{Capability: protocol.CapabilityVideo}}
	for _, phase := range []string{"submitted", "processing"} {
		active := strings.ReplaceAll(pending, `"processing"`, `"`+phase+`"`)
		for _, status := range []string{"failed", "completed", "processing"} {
			t.Run(phase+"-preview-"+status, func(t *testing.T) {
				preview := strings.Replace(previewFile, `"failed"`, `"`+status+`"`, 1)
				body := []byte(add(active, `,"file":`+preview))
				state, receipt, err := parseProtocolPoll(t.Context(), poll, body, adapter, nil)
				if err != nil || (state.Status != protocol.StatusProcessing && state.Status != protocol.StatusPending) ||
					state.Result != nil || receipt != nil {
					t.Fatalf("intermediate response: status=%s result=%t billable=%t err=%v", state.Status, state.Result != nil, receipt != nil, err)
				}
			})
		}
	}
	type receiptCase struct {
		name, body        string
		reject, wantUsage bool
	}
	cases := []receiptCase{
		{"success", withUsage, false, true},
		{"media-ready", add(withUsage, file+`"status":"ready"}`), false, true},
		{"asset-id", add(withUsage, file+`"id":"asset-2","state":"READY"}`), false, true},
		{"malformed", withUsage[:len(withUsage)-1], true, false},
		{"invalid-id", add(withUsage, file+`"task_id":42}`), true, false},
		{"other-task", add(withUsage, `,"taskId":"T2"`), true, false},
		{"other-file", add(withUsage, file+`"task_id":"T2"}`), true, false},
		{"file-usage", add(withUsage, file+`"usage":{"taskId":"T1","output_video_tokens":30}}`), false, true},
		{"file-wrong-usage", add(withUsage, file+`"usage":{"taskId":"T2","output_video_tokens":30}}`), !noSelection, true},
		{"other-usage", strings.Replace(withUsage, usage, strings.Replace(usage, "T1", "T2", 1), 1), true, false},
		{"file-failed", add(withUsage, file+`"status":"failed"}`), true, false},
		{"failed-preview", add(withUsage, `,"file":`+previewFile), noSelection, true},
		{"failed-preview-list", add(withUsage, `,"files":[`+previewFile+`]`), noSelection, true},
		{"failed-preview-metadata", add(withUsage, `,"file":`+previewMetadata), noSelection, true},
		{"preview-metadata-task-failed", add(withUsage, `,"file":`+strings.Replace(previewMetadata, `"status"`, `"task_status"`, 1)), true, false},
		{"file-metadata-ready", add(withUsage, file+`"metadata":{"status":"ready"}}`), false, true},
		{"file-metadata-failed", add(withUsage, file+`"metadata":{"status":"failed"}}`), true, false},
		{"preview-task-failed", add(withUsage, `,"file":`+strings.Replace(previewFile, `"status"`, `"task_status"`, 1)), true, false},
		{"file-pending", add(withUsage, file+`"state":"processing"}`), true, false},
		{"file-unknown", add(withUsage, file+`"state":"UNKNOWN"}`), true, false},
		{"explicit-task-not-ready", add(withUsage, file+`"task_status":"ready"}`), true, false},
		{"cancelled", add(withUsage, `,"task_status":"cancelled"`), true, false},
		{"task-failed", add(withUsage, `,"task_status":"failed"`), true, false},
		{"task-pending", add(pending, file+`"status":"ready"}`), true, false},
		{"preview-only", add(withoutUsage, preview), false, false},
		{"preview-and-task", add(withUsage, preview), false, true},
		{"no-usage", withoutUsage, false, false},
		{"invalid-usage", strings.Replace(withUsage, usage, `,"usage":{"input_video_tokens":-1,"output_video_tokens":3.5,"output_video_duration":"6"}`, 1), false, false},
	}
	// 整单账单紧邻预览，成片由独立的 output、outputs 或 response 交付。
	// 批量查询的标识和用量只归选中项所有。
	switch meta.ID {
	case "kling-v4-official", "atlascloud-video", "gemini-veo", "dashscope-happywan-video", "seedance-v2-gateway":
		for _, m := range []struct{ name, value string }{
			{"direct", previewFile},
			{"wrapped", `{"content":` + previewFile + `}`},
		} {
			bill := strings.Replace(template, "USAGE", usage+`,"metadata":`+m.value, 1)
			cases = append(cases,
				receiptCase{"task-with-preview-" + m.name, bill, false, true},
				receiptCase{"wrong-task-with-preview-" + m.name, strings.Replace(bill, usage, strings.Replace(usage, "T1", "T2", 1), 1), true, false},
			)
		}
	}
	if !noSelection {
		// 真实插件决定视频所在层。字符串列表沿用任务账单，对象则直接把用量放在成片旁。
		direct := withUsage
		if strings.Contains(withoutUsage, `:"`+main+`"`) {
			direct = strings.Replace(withoutUsage, `"`+main+`"`, `"`+main+`"`+usage, 1)
		}
		for _, medium := range []struct{ name, address string }{{"url", main}, {"inline", testInlineVideo}} {
			selected := strings.Replace(direct, main, medium.address, 1)
			wrong := strings.Replace(selected, usage, strings.Replace(usage, "T1", "T2", 1), 1)
			// 可灵 4 的批量查询声明了 $publicHttpsUrl，内嵌视频必须保持拒绝。
			httpsOnly := meta.ID == "kling-v4-official" && medium.name == "inline"
			cases = append(cases,
				receiptCase{medium.name + "-selected", selected, httpsOnly, !httpsOnly},
				receiptCase{medium.name + "-wrong-usage", wrong, true, false},
				receiptCase{medium.name + "-preview", add(selected, `,"files":[`+previewFile+`]`), httpsOnly, !httpsOnly},
				receiptCase{medium.name + "-failed", add(selected, `,"file":{"url":"`+medium.address+`","status":"failed"}`), true, false},
			)
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			state, receipt, err := parseProtocolPoll(t.Context(), poll, body, adapter, nil)
			if tc.reject {
				if err == nil && state.Status == protocol.StatusSucceeded {
					t.Fatalf("accepted invalid receipt: %+v", state)
				}
				return
			}
			if err != nil || state.Status != protocol.StatusSucceeded || state.TaskID != poll.TaskID || receipt == nil {
				t.Fatalf("status=%s task=%s err=%v", state.Status, state.TaskID, err)
			}
			if strings.HasPrefix(tc.name, "inline-") {
				if state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].DataURL != testInlineVideo || receipt.url != "" {
					t.Fatal("expected one inline video without a download URL")
				}
			} else if !noSelection && selectedVideoURL(state.Result) != main {
				t.Fatal("wrong video selected")
			}
			log := model.ApiCallLog{Capability: "video", RequestKind: "poll", ProviderRequestID: poll.TaskID, Path: meta.Poll, Status: model.ApiCallStatusSucceeded}
			log.ProtocolProviderID = meta.ID
			// 新任务直接复用交付回执，独立回查可能只有响应正文和插件结果。
			delivery := log
			receipt.applyToCallLog(&delivery, state.Result)
			(&Service{}).enrichProviderCallLog(&log, body, state.Result)
			if protocol.NormalizeStatus(delivery.ProviderStatus) != protocol.StatusSucceeded ||
				(log.ProviderStatus != "" && protocol.NormalizeStatus(log.ProviderStatus) != protocol.StatusSucceeded) ||
				receipt.url != selectedVideoURL(state.Result) || delivery.UsageAvailable != log.UsageAvailable ||
				delivery.VideoTokenKind != log.VideoTokenKind || delivery.InputTokens != log.InputTokens || delivery.OutputTokens != log.OutputTokens {
				t.Fatalf("delivery and log disagree: status=%s usage=%d/%d vs %d/%d", delivery.ProviderStatus, delivery.InputTokens, delivery.OutputTokens, log.InputTokens, log.OutputTokens)
			}
			var seconds float64
			if state.Result != nil {
				seconds = generatedVideoOutputSeconds(state.Result.Usage)
			}
			if log.Status != model.ApiCallStatusSucceeded || log.UsageAvailable != tc.wantUsage ||
				(tc.wantUsage && (log.InputTokens != 10 || log.OutputTokens != 30 || seconds != 4)) ||
				(!tc.wantUsage && (log.InputTokens != 0 || log.OutputTokens != 0 || seconds != 0)) {
				t.Fatalf("status=%s tokens=%d/%d duration=%v err=%s", log.Status, log.InputTokens, log.OutputTokens, seconds, log.Error)
			}
		})
	}
}
