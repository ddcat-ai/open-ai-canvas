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
	params.fixedAudio = !profile.GenerateAudio.Supported
	if params.fixedAudio {
		params.GenerateAudio = profile.GenerateAudio.Default
	}
	refs := profile.References
	params.ReferenceDurationBudgetMode = refs.DurationBudgetMode
	if params.ReferenceMode == "reference" {
		params.MaxReferenceImages = min(refs.MaxImages, videoReplicationParamSanityMax)
		if params.ReplaceMode != "" && (!params.Dance || fixedReplicationDuration(*params)) && (refs.MaxImages < 1 || !containsString(profile.Operations, "reference_to_video")) {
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

func videoReplicationFullReference(params VideoReplicationParameters) bool {
	return params.ReplaceMode != "" && params.ViralSource == "" && videoReplicationEditMode(params)
}

// 自动复刻只压缩参考副本。手动商品编辑保留原有的两倍上限。
func compactProductReference(p VideoReplicationParameters) bool {
	if fixedReplicationDuration(p) {
		return videoReplicationFullReference(p)
	}
	return !p.OriginalSpeed && videoReplicationFullReference(p) && p.ReplaceMode == "product" && p.MaxReferenceVideoSeconds > 0
}
func replicationSpanFits(p VideoReplicationParameters, span int64, clip int) bool {
	if fixedReplicationDuration(p) {
		return span > 0 && clip >= videoReplicationMinSegmentSeconds
	}
	limit := int64(clip) * 1000
	if compactProductReference(p) {
		limit *= 2
	}
	return span > 0 && span <= limit
}

// 保留原声时不提前占用音色名额。分析后若需改写口播，只有全段都能覆盖时才单独提取音色，
// 否则沿用生成阶段的带声视频参考，避免音色挤掉原片尾部。
func canExtractReplicationVoice(p VideoReplicationParameters, board *VideoReplicationStoryboard) bool {
	if p.ReferenceMode != "reference" || p.MaxReferenceAudios <= 0 || board == nil {
		return false
	}
	// A single real-time clip already carries the original speaker. Sending
	// that same audio twice shortens the reference and moves every hard cut.
	// Keep external voice samples and multi-segment voice identity unchanged.
	if fixedReplicationDuration(p) && videoReplicationFullReference(p) && p.AudioMode == "keep" && board.VoiceAdapted && len(board.Shots) == 1 {
		sh := board.Shots[0]
		span := sh.SourceEndMs - sh.SourceStartMs
		if span > int64(videoReplicationClipSeconds(p, sh.DurationSec, 1))*1000 && span <= int64(videoReplicationClipSeconds(p, sh.DurationSec, 0))*1000 {
			return false
		}
	}
	if fixedReplicationDuration(p) || p.ReplaceMode == "product" && videoReplicationFullReference(p) && p.AudioMode == "keep" {
		for _, shot := range board.Shots {
			if !replicationSpanFits(p, shot.SourceEndMs-shot.SourceStartMs, videoReplicationClipSeconds(p, shot.DurationSec, 1)) {
				return false
			}
		}
	}
	return true
}

// 分段上限同时受输出、参考视频、音色和输入输出合计时长约束。
func videoReplicationSegmentMaxSeconds(params VideoReplicationParameters, fallback int) int {
	seconds := videoReplicationModelMaxSeconds(params.ShotSeconds, fallback)
	if fixedReplicationDuration(params) {
		return seconds
	}
	if params.MaxReferenceOutputSeconds > 0 && videoReplicationEditMode(params) {
		// 输出 d 秒时至少要容纳 d/speed 秒参考画面，按整秒预算向下取整。
		speed := 1
		if compactProductReference(params) {
			speed = 2
		}
		seconds = min(seconds, max(videoReplicationModelMinSeconds(params.ShotSeconds), params.MaxReferenceOutputSeconds*speed/(speed+1)))
	}
	if videoReplicationFullReference(params) {
		if params.MaxReferenceVideoSeconds > 0 {
			voices := 0
			if params.AudioMode == "replace" || (params.GenerateAudio && params.AudioMode != "mute" && !(params.ReplaceMode == "product" && params.AudioMode == "keep") && params.MaxReferenceAudios > 0) {
				voices = 1
			}
			cap := params.MaxReferenceVideoSeconds - videoReplicationVoiceReserveSeconds(params, voices)
			if compactProductReference(params) {
				cap *= 2
			}
			seconds = min(seconds, cap)
		}
		best := 0
		for _, option := range videoReplicationSegmentOptions(params.ShotSeconds) {
			if option <= seconds {
				best = max(best, option)
			}
		}
		if best > 0 {
			return best
		}
		if len(params.ShotSeconds) > 0 {
			return videoReplicationModelMinSeconds(params.ShotSeconds)
		}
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
