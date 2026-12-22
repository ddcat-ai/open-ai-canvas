package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
)

// 存在未知时长时，按秒和 Token 报价都至少使用 15 秒，已知合计更长时用已知值。
const referenceVideoQuoteFallbackMillis int64 = 15_000

// 直连代理只等到创建响应，不能把异步受理当作最终 Token 回执。
// 按秒档只在售价或成本确实需要实测时拒绝外链，不采信同一请求声明的资源 ID 或时长。
func proxyVideoBillingEstimate(body []byte) tokenBillingEstimate {
	var payload map[string]any
	return tokenBillingEstimate{
		Err:                  BadAuthRequest("系统代理无法获取最终视频 Token 用量，请通过视频生成任务提交"),
		unverifiedProxyVideo: json.Unmarshal(body, &payload) != nil || payload == nil || proxyHasVideoInput(payload),
	}
}

func proxyHasVideoInput(value any) bool {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if proxyHasVideoInput(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range v {
			switch strings.ToLower(strings.ReplaceAll(key, "_", "")) {
			case "type", "role":
				if kind, ok := item.(string); ok && strings.Contains(strings.ToLower(kind), "video") {
					return true
				}
			case "videos", "video", "videourl", "videourls", "referencevideo", "referencevideos", "referencevideourl", "referencevideourls", "inputvideo", "inputvideos", "sourcevideo", "inputvideourl", "sourcevideourl":
				if list, ok := item.([]any); !ok || len(list) > 0 {
					return true
				}
			}
			if proxyHasVideoInput(item) {
				return true
			}
		}
	}
	return false
}

// duration 可能包含输入。取消回查和交付恢复只接受明确的输出秒数。
func generatedVideoOutputSeconds(usage map[string]any) float64 {
	raw := usage["output_video_duration"]
	switch raw.(type) {
	case float64, float32, json.Number, int, int64:
		if seconds, ok := numericScalar(raw); ok && seconds > 0 && seconds < float64(math.MaxInt64)/1000 {
			return seconds
		}
	}
	return 0
}

// RecordedMillis 初始值来自请求的 durationMs，实测后改用资源库中全部参考视频的总时长。
type referenceVideoUsage struct {
	Count          int
	RecordedMillis int64
	RecordedKnown  bool
	// Measure 在后端用 ffprobe 测量总毫秒数。报价或已完成实测时为 nil。
	Measure func() (int64, error)
}

// 视频处理的源文件也放在 referenceVideos，按秒和 Token 的用量都要排除该文件。
func billingReferenceVideos(input map[string]any) any {
	metadata, _ := input["metadata"].(map[string]any)
	if processing, _ := metadata[videoProcessingMetadataKey].(bool); processing {
		return nil
	}
	return input["referenceVideos"]
}

func referenceVideoUsageFromInput(input map[string]any) referenceVideoUsage {
	references, _ := billingReferenceVideos(input).([]any)
	usage := referenceVideoUsage{Count: len(references), RecordedKnown: len(references) > 0}
	for _, raw := range references {
		media, _ := raw.(map[string]any)
		duration, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(media["durationMs"])), 10, 64)
		if media == nil || err != nil || duration <= 0 || duration > math.MaxInt64-usage.RecordedMillis {
			usage.RecordedKnown = false
			continue
		}
		usage.RecordedMillis += duration
	}
	return usage
}

// perSecondMillis 返回按秒计费计入的参考视频总毫秒数。真实任务只接受后端实测结果；
// 报价使用记录时长，部分未知时保留已知合计并标记 estimated。
func (u referenceVideoUsage) perSecondMillis() (int64, bool, error) {
	if u.Count == 0 {
		return 0, false, nil
	}
	if u.Measure != nil {
		millis, err := u.Measure()
		if err != nil {
			return 0, false, err
		}
		return millis, false, nil
	}
	if u.RecordedKnown {
		return u.RecordedMillis, false, nil
	}
	return max(u.RecordedMillis, referenceVideoQuoteFallbackMillis), true, nil
}

// estimateTaskBilling 在任务计费路径上补充参考视频实测能力；报价路径直接使用 estimateTaskBillingTokens。
func (s *Service) estimateTaskBilling(userID string, input map[string]any, capability string) tokenBillingEstimate {
	estimate := estimateTaskBillingTokens(input, capability)
	if capability == "video" && estimate.ReferenceVideos.Count > 0 {
		references := input["referenceVideos"]
		estimate.ReferenceVideos.Measure = func() (int64, error) {
			return s.measureReferenceVideoMillis(userID, references)
		}
	}
	return estimate
}

// measureReferenceVideoMillis 用 ffprobe 测量参考视频总时长。任何一个参考视频测不出来都拒绝提交，
// 不按默认值或客户端声明的时长扣费。
func (s *Service) measureReferenceVideoMillis(userID string, raw any) (int64, error) {
	references, _ := raw.([]any)
	var total int64
	for index, rawReference := range references {
		media, _ := rawReference.(map[string]any)
		resourceID := referenceVideoResourceID(media)
		if resourceID == "" {
			return 0, BadAuthRequest(fmt.Sprintf("第 %d 个参考视频未保存到资源库，无法测量时长，暂不能按参考视频时长计费", index+1))
		}
		resource, err := s.resourceForUserOrOfficial(userID, resourceID)
		if err != nil || resource == nil || resource.Status != model.ResourceStatusReady {
			return 0, BadAuthRequest(fmt.Sprintf("第 %d 个参考视频不存在或尚未就绪，无法测量时长", index+1))
		}
		// probeStoredResourceMedia 自带 ffprobe 超时和远程读取看门狗。
		info, probeErr := s.probeStoredResourceMedia(context.Background(), resource)
		if probeErr != nil || info.DurationMs <= 0 {
			return 0, BadAuthRequest(fmt.Sprintf("第 %d 个参考视频时长无法测量，暂时无法计算费用，请重新上传后再试", index+1))
		}
		if info.DurationMs > math.MaxInt64-total {
			return 0, BadAuthRequest("参考视频总时长超出计费范围")
		}
		total += info.DurationMs
	}
	return total, nil
}

func referenceVideoResourceID(media map[string]any) string {
	if media == nil {
		return ""
	}
	if key := strings.TrimSpace(stringValue(media["storageKey"])); strings.HasPrefix(key, "resource:") {
		return strings.TrimSpace(strings.TrimPrefix(key, "resource:"))
	}
	for _, field := range []string{"url", "fileUrl"} {
		if id := resourceIDFromFileURL(strings.TrimSpace(stringValue(media[field]))); id != "" {
			return id
		}
	}
	return ""
}

// 统一定价按合计用量报价。保存同价的输入、输出快照，使明细和合计回执结算一致。
func snapshotUnifiedVideoTokens(order *model.BillingOrder, estimate tokenBillingEstimate) {
	if order.Capability != "video" || order.BillingMode != "token" || estimate.Video == nil {
		return
	}
	order.VideoFormulaTokens = estimate.Video.FormulaTokens
	if estimate.ReferenceVideos.Count == 0 {
		return
	}
	order.ReferenceVideoCount = estimate.ReferenceVideos.Count
	order.ReferenceVideoBilled = true
	if estimate.ReferenceVideos.RecordedKnown {
		order.ReferenceVideoMillis = estimate.ReferenceVideos.RecordedMillis
	}
	order.VideoInputFormulaTokens = estimate.Video.InputFormulaTokens
	order.InputTokenPriceMicrocredits = order.OutputTokenPriceMicrocredits
}

// videoTokenEstimateWithoutReferences 按“只计生成时长”的口径重算视频 Token 公式，
// 用于关闭参考视频计费的模型。尺寸、帧率和余量与原估算一致。
func videoTokenEstimateWithoutReferences(estimate *VideoTokenEstimate) *VideoTokenEstimate {
	if estimate == nil || estimate.ReferenceSeconds == 0 {
		return estimate
	}
	result := *estimate
	pixels := result.OutputWidth * result.OutputHeight
	result.FormulaTokens = (result.OutputSeconds*1000*pixels*result.FramesPerSecond + 1_023_999) / 1_024_000
	result.ReservedTokens = (result.FormulaTokens*(100+result.ReservationMarginPercent) + 99) / 100
	result.InputFormulaTokens = 0
	result.ReferenceSeconds = 0
	result.ReferenceDurationEstimated = false
	return &result
}

// referenceVideoBillingEstimate 把模型的参考视频计费开关应用到视频 Token 估算上，
// 账单和报价共用，保证两边口径一致。
func referenceVideoBillingEstimate(item *model.ChannelModel, capability string, estimate tokenBillingEstimate) tokenBillingEstimate {
	if capability != "video" || item == nil || estimate.Video == nil {
		return estimate
	}
	output := videoTokenEstimateWithoutReferences(estimate.Video)
	if item.ReferenceVideoBilling && estimate.ReferenceVideos.Count > 0 {
		// 从合计扣除纯输出用量，保留原本的向上取整与 10% 预留总数。
		estimate.InputTokens = estimate.Video.ReservedTokens - output.ReservedTokens
	} else {
		estimate.Video = output
	}
	estimate.OutputTokens = output.ReservedTokens
	return estimate
}

// 统一定价的预授权、缺少回执时的结算和差价分摊都依赖参考时长。
func measureSplitVideoTokens(estimate tokenBillingEstimate) (tokenBillingEstimate, error) {
	detail := estimate.Video
	if detail == nil || estimate.ReferenceVideos.Measure == nil {
		return estimate, estimate.Err
	}
	millis, err := estimate.ReferenceVideos.Measure()
	if err != nil {
		return estimate, err
	}
	if millis <= 0 {
		return estimate, BadAuthRequest("参考视频时长无效")
	}
	estimate.Video, err = estimateVideoTokensForDuration(videoDimensions{detail.OutputWidth, detail.OutputHeight}, detail.DimensionsEstimated, detail.OutputSeconds, millis, false)
	if err != nil {
		return estimate, err
	}
	estimate.OutputTokens = estimate.Video.ReservedTokens
	estimate.ReferenceVideos.RecordedMillis = millis
	estimate.ReferenceVideos.RecordedKnown = true
	// 同一次下单的成本快照直接复用实测结果。换线时会为新线路重新构造估算。
	estimate.ReferenceVideos.Measure = nil
	return estimate, nil
}
