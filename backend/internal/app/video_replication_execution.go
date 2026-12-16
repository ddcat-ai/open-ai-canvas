package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"yingce/backend/internal/model"
)

// 分析后的执行清单：图片和视频一起计价，任何额外费用或能力限制先展示再执行。
type VideoReplicationExecution struct {
	Digest           string    `json:"digest"`
	Approved         bool      `json:"approved"`
	VideoTasks       int       `json:"videoTasks"`
	ImageTasks       int       `json:"imageTasks"`
	VideoCredits     float64   `json:"videoCredits"`
	ImageCredits     float64   `json:"imageCredits"`
	Estimated        bool      `json:"estimated"`
	AudioMode        string    `json:"audioMode"`
	ReferenceAudios  int       `json:"referenceAudios"`
	ReferenceSeconds []float64 `json:"referenceSeconds"`
	Warnings         []string  `json:"warnings"`
	// 只在服务端复算，序列化后的旧清单不具备本次提交的授权。
	matchesSubmission bool
	notices           int
}

// 绑定当前请求、模型、素材和报价。分析生成的分镜和素材描述不参与授权。
func replicationAutoScope(project *model.VideoReplicationProject, params VideoReplicationParameters, assets []model.VideoReplicationAsset) string {
	params.AutoScope = ""
	raw, err := json.Marshal([]any{project.ID, project.UserID, project.VideoType, project.Prompt, params, videoReplicationMediaDigest(assets)})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// 口播、伴奏、口型提示不改变报价或任务数。未知风险、额外费用和次数仍需确认。
func (review *VideoReplicationExecution) notice(text string) {
	review.Warnings = append(review.Warnings, text)
	review.notices++
}

func (review *VideoReplicationExecution) canStart(params VideoReplicationParameters) bool {
	if !params.Auto || params.ConfirmFirst || review.ImageTasks > 0 || review.ImageCredits > 0 ||
		review.VideoTasks < 1 || review.VideoTasks > params.MaxVideoTasks ||
		math.Round(review.VideoCredits*1e6) > math.Round(params.AutoEstimate*1e6) {
		return false
	}
	if params.AutoScope == "" {
		return len(review.Warnings) == 0
	}
	return review.matchesSubmission && len(review.Warnings) == review.notices
}

func videoReplicationTaskOptions(params VideoReplicationParameters, seconds int, audio string) map[string]any {
	options := map[string]any{"seconds": seconds, "generateAudio": params.GenerateAudio && (params.fixedAudio || audio == videoReplicationAudioNative), "watermark": params.Watermark}
	if params.Ratio != "" {
		options["ratio"] = params.Ratio
	}
	if params.Resolution != "" {
		options["resolution"] = params.Resolution
	}
	return options
}

func videoReplicationExecution(project *model.VideoReplicationProject) *VideoReplicationExecution {
	var value VideoReplicationExecution
	if json.Unmarshal([]byte(project.ExecutionJSON), &value) != nil || value.Digest == "" {
		return nil
	}
	return &value
}

func videoReplicationAutoAudio(project *model.VideoReplicationProject, params VideoReplicationParameters) (string, bool, bool) {
	board := videoReplicationStoryboard(project)
	adapted := board != nil && board.VoiceAdapted && params.GenerateAudio && params.AudioMode != "mute"
	if params.AudioMode == "mute" {
		return videoReplicationAudioMute, false, false
	}
	if adapted {
		return videoReplicationAudioNative, false, true
	}
	if params.AudioMode == "keep" || params.KeepOriginalAudio {
		if videoReplicationPrimaryAudio(project) != "" {
			return videoReplicationAudioOriginal, true, false
		}
		return videoReplicationAudioMute, false, false
	}
	if params.GenerateAudio {
		return videoReplicationAudioNative, false, false
	}
	return videoReplicationAudioMute, false, false
}

func (s *Service) QuoteVideoReplicationExecution(userID, projectID string) (*VideoReplicationExecution, error) {
	if err := s.requireVideoReplication(); err != nil {
		return nil, err
	}
	project, err := s.repo.VideoReplicationProject(userID, projectID)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	return s.quoteVideoReplicationExecution(project)
}

func (s *Service) quoteVideoReplicationExecution(project *model.VideoReplicationProject) (*VideoReplicationExecution, error) {
	params := videoReplicationParameters(project)
	if err := s.videoReplicationKindDisabled(params); err != nil {
		return nil, err
	}
	board := videoReplicationStoryboard(project)
	if board == nil || len(board.Shots) == 0 {
		return nil, BadAuthRequest("请先完成视频分析")
	}
	if err := validateReplicationSpeech(params, videoReplicationSavedAnalysis(project), videoReplicationStoryboardHasLines(*board)); err != nil {
		return nil, err
	}
	if params.ReferenceMode == "first_frame" && !params.Dance {
		return nil, BadAuthRequest("所选模型只能使用首帧，无法完整保留替换素材；请换用支持参考图的视频模型")
	}
	assets, err := s.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		return nil, err
	}
	if err := checkReplicationPhysicalSubmission(project, params, board, assets); err != nil {
		return nil, err
	}
	matches := params.AutoScope != "" && params.SubmissionID != "" && params.AutoScope == replicationAutoScope(project, params, assets)
	if !s.applyVideoReplicationModelLimits(project.UserID, &params) && fixedReplicationDuration(params) {
		return nil, replicationDurationError(params.TargetSeconds)
	}
	if err := checkWholeReplication(params, assets, board); err != nil {
		return nil, err
	}
	params.MaxReferenceImages = videoReplicationImageSlots(params, assets)
	mentions, err := videoReplicationMentions(project.Prompt, assets)
	if err != nil {
		return nil, err
	}
	if err := validateReplicationShotSpeech(params, videoReplicationSavedAnalysis(project), board); err != nil {
		return nil, err
	}
	refs, err := videoReplicationPreparedReferences(project.VideoType, params, assets, mentions)
	if err != nil {
		return nil, err
	}
	audio, _, adapted := videoReplicationAutoAudio(project, params)
	review := &VideoReplicationExecution{matchesSubmission: matches, VideoTasks: len(board.Shots), AudioMode: audio, Warnings: []string{}}
	voices := 0
	if audio == videoReplicationAudioNative {
		voices = len(videoReplicationVoiceAudios(assets, videoReplicationMaxVoiceAudios))
		if params.AudioMode == "replace" && voices == 0 {
			return nil, BadAuthRequest("没有可用的参考音色，请重新上传")
		}
		if voices == 0 && canExtractReplicationVoice(params, board) && videoReplicationStoryboardHasLines(*board) && videoReplicationPrimaryAudio(project) != "" {
			voices = 1
		}
	}
	review.ReferenceAudios = voices
	credits, err := s.FeatureEnabled(FeatureCredits)
	if err != nil {
		return nil, err
	}
	quote := func(logicalID, channelID, name string, intent ModelRequestIntent) (float64, error) {
		if !credits {
			return 0, nil
		}
		var value *LogicalModelQuote
		var err error
		if logicalID != "" {
			value, err = s.QuoteLogicalModel(project.UserID, logicalID, intent)
		} else {
			value, err = s.QuoteChannelModel(project.UserID, ChannelModelQuoteRequest{ChannelID: channelID, ModelKey: name, Intent: intent})
		}
		if err != nil {
			return 0, err
		}
		review.Estimated = review.Estimated || value.Estimated
		return float64(value.AmountMicrocredits) / 1_000_000, nil
	}
	elements := append([]VideoReplicationElement(nil), board.Elements...)
	if !videoReplicationEditMode(params) {
		elements = nil
	}
	for index := range elements {
		if elements[index].ResourceID == "" {
			review.ImageTasks++
			inputs := map[string]int{"text": 1}
			if analysis := videoReplicationSavedAnalysis(project); analysis != nil && len(analysis.Videos) > 0 && videoReplicationElementSourceFrame(analysis.Videos[0], *board, elements[index]) != "" && params.KeyframeMaxImages > 0 {
				inputs["image"] = 1
			}
			if params.KeyframeModel == "" || (params.KeyframeChannelID == "" && params.KeyframeLogicalModelID == "") {
				return nil, BadAuthRequest(videoReplicationNoImageModelError)
			}
			options, err := workbenchProviderOptions(WorkbenchKindImage, videoReplicationKeyframeParameters(params))
			if err != nil {
				return nil, err
			}
			price, err := quote(params.KeyframeLogicalModelID, params.KeyframeChannelID, params.KeyframeModel, ModelRequestIntent{Capability: "image", Inputs: inputs, Options: options})
			if err != nil {
				return nil, fmt.Errorf("元素参考图暂时无法报价，未开始生成：%w", err)
			}
			review.ImageCredits += price
			elements[index].ResourceID = "planned-" + elements[index].ID
		}
	}
	partial := false
	for _, shot := range board.Shots {
		seconds := snapVideoReplicationSeconds(shot.DurationSec, params.ShotSeconds)
		targetRefs := videoReplicationWithElements(refs, elements, shot, params.MaxReferenceImages)
		voiceIDs := []string{}
		if audio == videoReplicationAudioNative {
			voiceIDs = videoReplicationVoiceAudios(assets, videoReplicationMaxVoiceAudios)
		}
		if _, err := videoReplicationInputBindings(mentions, assets, targetRefs, voiceIDs, videoReplicationEditMode(params), false); err != nil {
			return nil, err
		}
		if err := videoReplicationValidateReferences(project.VideoType, assets, targetRefs); err != nil {
			return nil, err
		}
		for _, element := range elements {
			if videoReplicationElementInShot(element, shot, elements) {
				found := false
				for _, ref := range targetRefs {
					found = found || ref["resourceId"] == element.ResourceID
				}
				if !found {
					return nil, BadAuthRequest("素材与新增元素图片合计超过模型容量，请减少改动或更换模型；未开始生成")
				}
			}
		}
		options, err := workbenchProviderOptions(WorkbenchKindVideo, videoReplicationTaskOptions(params, seconds, audio))
		if err != nil {
			return nil, err
		}
		intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"text": 1, "image": len(targetRefs), "audio": voices}, Options: options}
		clip := 0
		if videoReplicationEditMode(params) {
			clip = videoReplicationClipSeconds(params, seconds, voices)
			if clip <= 0 {
				return nil, BadAuthRequest("当前模型没有足够时长同时接收原片与音色，请更换模型")
			}
			intent.Inputs["video"] = 1
			intent.ReferenceVideoDurationsMs = []int64{min(int64(clip)*1000, shot.SourceEndMs-shot.SourceStartMs)}
			if intent.ReferenceVideoDurationsMs[0] <= 0 {
				return nil, BadAuthRequest("分段缺少有效的原片范围，请重新分析")
			}
			partial = partial || !replicationSpanFits(params, shot.SourceEndMs-shot.SourceStartMs, clip)
		}
		referenceSeconds := 0.0
		if len(intent.ReferenceVideoDurationsMs) > 0 {
			referenceSeconds = float64(intent.ReferenceVideoDurationsMs[0]) / 1000
		}
		review.ReferenceSeconds = append(review.ReferenceSeconds, referenceSeconds)
		price, err := quote(params.LogicalModelID, params.ChannelID, params.Model, intent)
		if err != nil {
			return nil, fmt.Errorf("视频暂时无法报价，未开始生成：%w", err)
		}
		review.VideoCredits += price
	}
	if partial {
		if videoReplicationFullReference(params) {
			return nil, BadAuthRequest("当前分段无法覆盖完整原片，请重新分析或更换支持更长参考视频的模型")
		}
		review.Warnings = append(review.Warnings, "部分分段只能参考原片开头，后续画面由模型重建；生成次数保持不变，无法保证完整跟随原片。")
	}
	if !videoReplicationEditMode(params) {
		review.Warnings = append(review.Warnings, "所选模型只接收素材图片，通过分析文字重建视频，不能直接参考完整原片。")
	}
	if videoReplicationOnCameraSpeech(videoReplicationSavedAnalysis(project)) && (videoReplicationHasTarget(project.VideoType, VideoReplicationTypeModel) || videoReplicationHasTarget(project.VideoType, VideoReplicationTypeFace)) {
		review.notice("人物口型由视频模型生成，当前没有独立口型同步服务，完成后需要检查。")
	}
	if params.AudioMode == "replace" && !videoReplicationStoryboardHasLines(*board) {
		review.notice("原片没有识别到对白，本次不会使用上传音色配音。")
	} else if (adapted || params.AudioMode == "replace") && (params.KeepOriginalAudio || params.AudioMode == "replace") {
		if videoReplicationSeparatorURL() != "" && videoReplicationPrimaryAudio(project) != "" {
			review.notice("口播会重新生成，背景音乐从原片分离。若分离失败，将在视频生成前停止。")
		} else {
			review.notice("无法使用原片伴奏，口播和配乐将由模型生成。")
		}
	}
	if audio == videoReplicationAudioOriginal && !adapted && (videoReplicationHasTarget(project.VideoType, VideoReplicationTypeProduct) || videoReplicationHasTarget(project.VideoType, VideoReplicationTypeApparel)) && videoReplicationStoryboardHasLines(*board) {
		review.Warnings = append(review.Warnings, "当前模型不能改写口播，保留原声会保留原商品台词，请确认台词仍适用于新商品。")
	}
	params.Auto, params.ConfirmFirst, params.AutoEstimate, params.MaxVideoTasks, params.SubmissionID, params.AutoScope = false, false, 0, 0, "", ""
	raw, err := json.Marshal(struct {
		Parameters VideoReplicationParameters
		Board      *VideoReplicationStoryboard
		Media      string
		Review     *VideoReplicationExecution
	}{params, board, videoReplicationPlanDigest(project, assets), review})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	review.Digest = hex.EncodeToString(sum[:])
	return review, nil
}

func (s *Service) ApproveVideoReplicationExecution(userID, projectID, digest string) (*VideoReplicationProjectView, error) {
	if err := s.requireVideoReplication(); err != nil {
		return nil, err
	}
	project, err := s.repo.VideoReplicationProject(userID, projectID)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	if approved := videoReplicationExecution(project); approved != nil && approved.Approved && approved.Digest == digest {
		return s.VideoReplicationProject(userID, projectID)
	}
	if project.Status != model.VideoReplicationStatusAnalyzed {
		return nil, BadAuthRequest("请等待分析完成后确认方案")
	}
	review, err := s.quoteVideoReplicationExecution(project)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(digest) == "" || review.Digest != digest {
		return nil, BadAuthRequest("方案或价格已变化，请重新查看并确认")
	}
	review.Approved = true
	raw, _ := json.Marshal(review)
	params := videoReplicationParameters(project)
	params.Auto, params.ConfirmFirst = true, false
	parameterJSON, _ := json.Marshal(params)
	ok, err := s.repo.ApproveVideoReplicationExecution(project, string(parameterJSON), string(raw))
	if err != nil {
		return nil, err
	}
	if !ok {
		if current, err := s.repo.VideoReplicationProject(userID, projectID); err == nil {
			if saved := videoReplicationExecution(current); saved != nil && saved.Approved && saved.Digest == digest {
				return s.VideoReplicationProject(userID, projectID)
			}
		}
		return nil, BadAuthRequest("方案已更新，请重新查看后确认")
	}
	go s.continueVideoReplicationAuto(userID, projectID)
	return s.VideoReplicationProject(userID, projectID)
}
