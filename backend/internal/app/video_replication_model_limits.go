package app

import (
	"strings"
	"unicode/utf8"
)

// 商品视频复刻的参考图 / 参考视频 / 参考音频数量、时长和提示词字数，全部以后台渠道给所选模型配的能力为准
// （channel_models.capability_config_json），不在代码里写死：管理员把 Seedance 2.5 配成 30 张图、10 个视频、
// 10 段音频，复刻就按 30 / 10 / 10 用。前端提交的数值只作初值，开始生成时服务端按模型配置重写。

// videoReplicationParamSanityMax 只用来挡明显异常的数值（不是模型上限）。
const videoReplicationParamSanityMax = 200

// videoReplicationDefaultPromptBytes 是读不到模型提示词上限时的兜底（旧行为，约 1300 个汉字）。
const videoReplicationDefaultPromptBytes = 3800

// applyVideoReplicationModelLimits 用所选模型的能力配置重写参考素材上限；读不到配置时保留前端传来的值。
// 原片编辑与否仍由前端按模型能力决定（MaxReferenceVideos 为 0 表示不走原片编辑），这里不擅自打开。
func (s *Service) applyVideoReplicationModelLimits(userID string, params *VideoReplicationParameters) bool {
	// 预算规则只信任服务端模型能力，不能用客户端字段放宽限制。
	params.ReferenceDurationBudgetMode = ""
	provider, err := s.resolveVideoReplicationProvider(userID, EcommerceAgentModelRef{LogicalModelID: params.LogicalModelID, ChannelID: params.ChannelID, ModelKey: params.Model}, "video")
	if err != nil {
		return false
	}
	profile := s.viralVideoProfile(provider)
	if profile == nil {
		return false
	}
	applyVideoReplicationProfile(params, profile, provider.InterfaceType, provider.Model)
	return true
}

// The total is a route constraint, not a universal Seedance image limit.
func videoModelReferenceTotalLimit(protocol, modelKey string) int {
	if protocol == "lec-video" && modelKey == "lec-jw-seedance-2-0-fast" {
		return 9
	}
	return 0
}

func applyVideoReplicationProfile(params *VideoReplicationParameters, profile *VideoCapabilityConfig, protocol, modelKey string) {
	params.MaxReferenceTotal = videoModelReferenceTotalLimit(protocol, modelKey)
	params.ShotSeconds = viralVideoSeconds(profile)
	if !videoRatioAllowed(profile.Ratios, params.Ratio) {
		params.Ratio = profile.DefaultRatio
	}
	if len(profile.Resolutions) > 0 && videoResolutionNameRequest(profile, params.Resolution) == "" {
		params.Resolution = profile.DefaultResolution
	}
	if !profile.GenerateAudio.Supported {
		params.GenerateAudio = profile.GenerateAudio.Default
	}
	refs := profile.References
	params.ReferenceDurationBudgetMode = refs.DurationBudgetMode
	if params.ReferenceMode == "reference" {
		params.MaxReferenceImages = min(refs.MaxImages, videoReplicationParamSanityMax)
		if params.ReplaceMode != "" && !params.Dance && (refs.MaxImages < 1 || !containsString(profile.Operations, "reference_to_video")) {
			if refs.MaxImages < 1 {
				params.ReferenceMode = "none"
			} else {
				params.ReferenceMode = "first_frame"
			}
		}
	}
	if params.MaxReferenceVideos > 0 {
		params.MaxReferenceVideos = min(refs.MaxVideos, videoReplicationParamSanityMax)
		params.MaxReferenceVideoSeconds = refs.MaxVideoDuration
		params.MaxReferenceOutputSeconds = max(0, refs.MaxVideoOutputTotal)
	}
	if params.ReferenceMode == "reference" {
		params.MaxReferenceAudios = min(refs.MaxAudios, videoReplicationParamSanityMax)
		params.MaxReferenceAudioSeconds = refs.MaxAudioDuration
	}
	params.PromptMaxChars = refs.PromptMaxChars
}

// videoReplicationElementLimit 是元素替换清单最多几条：模型每段能收的参考图减去替换目标（商品 / 人物……各至少一张），
// 每条元素一张参考图；读不到模型上限时按 6 条。
func videoReplicationElementLimit(videoType string, params VideoReplicationParameters) int {
	if params.MaxReferenceImages <= 0 {
		return videoReplicationElementMax
	}
	return max(1, min(params.MaxReferenceImages-len(videoReplicationTargets(videoType)), videoReplicationElementSanityMax))
}

// videoReplicationPromptBudget 是视频提示词的长度上限：模型配了字数（PromptMaxChars）时按字数，否则按旧的 3800 字节。
type videoReplicationPromptBudget struct {
	limit int
	runes bool
}

func videoReplicationPromptBudgetFor(params VideoReplicationParameters) videoReplicationPromptBudget {
	if params.PromptMaxChars > 0 {
		return videoReplicationPromptBudget{limit: params.PromptMaxChars, runes: true}
	}
	return videoReplicationPromptBudget{limit: videoReplicationDefaultPromptBytes}
}

func (b videoReplicationPromptBudget) size(text string) int {
	if b.runes {
		return utf8.RuneCountInString(text)
	}
	return len(text)
}

// without 给接在末尾的内容（反提示词等）预留位置。
func (b videoReplicationPromptBudget) without(text string) videoReplicationPromptBudget {
	if text == "" {
		return b
	}
	b.limit = max(b.limit-b.size(text)-1, 0)
	return b
}

func (b videoReplicationPromptBudget) clip(text string) string {
	if b.runes {
		return videoReplicationClipRunes(text, b.limit)
	}
	return strings.ToValidUTF8(clipText(text, b.limit), "")
}

// 独立计时只使用参考音频上限；合计计时沿用参考视频上限减去片段时长并留 300 毫秒余量。
func videoReplicationVoiceBudgetMs(params VideoReplicationParameters, clipSeconds int) int64 {
	if params.ReferenceDurationBudgetMode == "independent" {
		if params.MaxReferenceAudioSeconds > 0 {
			return int64(params.MaxReferenceAudioSeconds) * 1000
		}
		return -1
	}
	limit := params.MaxReferenceVideoSeconds
	if limit <= 0 || clipSeconds <= 0 {
		return -1
	}
	return max(0, int64(limit-clipSeconds)*1000-300)
}

// videoReplicationVoiceReserveSeconds 是原片编辑时给上传音色让出的参考时长（每段音色约 2 秒，合计至少 5 秒）。
// 不带音色、不是原片编辑或模型没声明参考视频时长时为 0。
func videoReplicationVoiceReserveSeconds(params VideoReplicationParameters, voiceCount int) int {
	if params.ReferenceDurationBudgetMode == "independent" || voiceCount <= 0 || !videoReplicationEditMode(params) || params.MaxReferenceVideoSeconds <= 0 {
		return 0
	}
	return max(5, (voiceCount*2000+300+999)/1000)
}

// videoReplicationClipSeconds 是本段作为参考视频发给模型的原片片段最长多少秒。
// 分段只按模型单次最长生成时长决定（用户规则：模型能出 30 秒，≤30 秒就一段直出）；参考视频时长上限和音色预留
// 只缩短发过去的原片片段（取本段开头），不再因此多切段。
func videoReplicationClipSeconds(params VideoReplicationParameters, segmentSeconds, voiceCount int) int {
	clip := segmentSeconds
	if params.MaxReferenceVideoSeconds > 0 {
		clip = min(clip, params.MaxReferenceVideoSeconds-videoReplicationVoiceReserveSeconds(params, voiceCount))
	}
	if params.MaxReferenceOutputSeconds > 0 && videoReplicationEditMode(params) {
		clip = min(clip, params.MaxReferenceOutputSeconds-segmentSeconds)
	}
	return max(0, clip)
}

// videoReplicationSegmentMaxSeconds 是本项目单段最长秒数：模型单次最长生成时长；模型有「参考视频 + 输出」合计上限且要发原片时，
// 单段不超过合计上限的一半（如 Lec Wan 3.0 合计 30 秒 → 单段 15 秒，每段都能带完整原片），宁可拆段也不缩短原片参考。
func videoReplicationSegmentMaxSeconds(params VideoReplicationParameters, fallback int) int {
	seconds := videoReplicationModelMaxSeconds(params.ShotSeconds, fallback)
	if params.MaxReferenceOutputSeconds > 0 && videoReplicationEditMode(params) {
		seconds = min(seconds, max(videoReplicationModelMinSeconds(params.ShotSeconds), params.MaxReferenceOutputSeconds/2))
	}
	return videoReplicationAutoSegmentSeconds(seconds, params.ShotSeconds)
}

func videoReplicationVoiceSegmentSeconds(params VideoReplicationParameters, voiceCount int) int {
	seconds := params.SegmentSeconds
	if params.ReferenceDurationBudgetMode == "independent" || voiceCount == 0 || params.AudioMode != "replace" || !videoReplicationEditMode(params) || params.MaxReferenceVideoSeconds <= 0 {
		return seconds
	}
	reserve := max(5, (voiceCount*2000+300+999)/1000)
	limit := min(seconds, params.MaxReferenceVideoSeconds-reserve)
	if limit < videoReplicationMinSegmentSeconds {
		return 0
	}
	options := videoReplicationSegmentOptions(params.ShotSeconds)
	if len(options) == 0 {
		return limit
	}
	best := 0
	for _, option := range options {
		if option >= videoReplicationMinSegmentSeconds && option <= limit {
			best = max(best, option)
		}
	}
	return best
}
