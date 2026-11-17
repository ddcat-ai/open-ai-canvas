package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/viralvideo"
	"yingce/backend/internal/workbench"
)

type ViralVideoPreviewInput struct {
	Revision int `json:"revision"`
}
type ViralVideoGenerateInput struct {
	Revision         int     `json:"revision"`
	PreviewDigest    string  `json:"previewDigest"`
	IdempotencyKey   string  `json:"idempotencyKey"`
	EstimatedCredits float64 `json:"estimatedCredits"`
	BudgetCredits    float64 `json:"budgetCredits"`
}
type ViralVideoPreview struct {
	Revision      int                        `json:"revision"`
	Digest        string                     `json:"digest"`
	RuleVersion   string                     `json:"ruleVersion"`
	Segments      []viralvideo.Segment       `json:"segments"`
	Parameters    VideoReplicationParameters `json:"parameters"`
	ImageCount    int                        `json:"imageCount"`
	AudioCount    int                        `json:"audioCount"`
	UsesTailFrame bool                       `json:"usesTailFrame"`
}
type viralPrepared struct {
	ViralVideoPreview
	state            viralvideo.State
	refs             []viralvideo.Reference
	limits           viralvideo.Limits
	capabilityDigest string
}

func (s *Service) prepareViralVideo(project *model.VideoReplicationProject) (*viralPrepared, error) {
	if err := s.requireViralVideo(); err != nil {
		return nil, err
	}
	if project.VideoType != VideoReplicationTypeViral {
		return nil, BadAuthRequest("此项目不是爆款策划")
	}
	assets, err := s.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		return nil, err
	}
	if err := viralRequirement(assets); err != nil {
		return nil, err
	}
	state := viralState(project)
	if !state.Confirmed || state.AssetDigest != videoReplicationMediaDigest(assets) {
		return nil, BadAuthRequest("商品或素材已变化，请重新确认并保存剧本")
	}
	params := videoReplicationParameters(project)
	if err := s.videoReplicationModelAllowed(params); err != nil {
		return nil, err
	}
	cfg, err := s.resolveVideoReplicationProvider(project.UserID, EcommerceAgentModelRef{LogicalModelID: params.LogicalModelID, ChannelID: params.ChannelID, ModelKey: params.Model}, "video")
	if err != nil {
		return nil, err
	}
	profile := s.videoReplicationModelProfile(cfg)
	if profile == nil || profile.DurationSupported != nil && !*profile.DurationSupported {
		return nil, BadAuthRequest("视频模型缺少可用的能力配置，请联系管理员")
	}
	limits := viralvideo.Limits{MaxImages: profile.References.MaxImages, MaxAudios: profile.References.MaxAudios, MaxAudioSeconds: profile.References.MaxAudioDuration, PromptMaxChars: profile.References.PromptMaxChars, Audio: params.GenerateAudio}
	if profile.Duration.Selection == "enum" {
		limits.Seconds = append([]int{}, profile.Duration.Values...)
	} else {
		for n := max(1, profile.Duration.Min); n <= min(120, profile.Duration.Max); n += max(1, profile.Duration.Step) {
			limits.Seconds = append(limits.Seconds, n)
		}
	}
	usable := []int{}
	for _, n := range limits.Seconds {
		if n >= 4 && n <= 120 {
			usable = append(usable, n)
		}
	}
	limits.Seconds = usable
	if containsString(profile.Operations, "reference_to_video") {
		params.ReferenceMode = "reference"
	} else if containsString(profile.Operations, "image_to_video") || len(profile.Operations) == 0 {
		params.ReferenceMode, limits.FirstFrame, limits.MaxImages = "first_frame", true, min(1, limits.MaxImages)
	} else {
		return nil, BadAuthRequest("所选模型不支持商品图片生成视频")
	}
	if params.GenerateAudio && !profile.GenerateAudio.Supported && !profile.GenerateAudio.Default {
		return nil, BadAuthRequest("所选模型不支持生成音频，请关闭声音或更换模型")
	}
	if !profile.GenerateAudio.Supported && params.GenerateAudio != profile.GenerateAudio.Default {
		return nil, BadAuthRequest("所选模型的音频开关不可调整")
	}
	if params.Ratio == "" {
		params.Ratio = profile.DefaultRatio
	}
	if params.Resolution == "" {
		params.Resolution = profile.DefaultResolution
	}
	if len(profile.Ratios) > 0 && !containsString(profile.Ratios, params.Ratio) || len(profile.Resolutions) > 0 && !containsString(profile.Resolutions, params.Resolution) {
		return nil, BadAuthRequest("比例或分辨率不属于所选模型的可用配置")
	}
	params.Auto, params.KeepOriginalAudio, params.RewriteVoice, params.Talking = false, false, false, false
	params.ReplaceMode, params.SubjectHint, params.Transition = "", "", "cut"
	params.TargetSeconds, params.ShotSeconds = state.Options.Seconds, limits.Seconds
	params.MaxReferenceImages, params.MaxReferenceAudios, params.MaxReferenceAudioSeconds, params.PromptMaxChars = limits.MaxImages, limits.MaxAudios, limits.MaxAudioSeconds, limits.PromptMaxChars
	params.MaxReferenceVideos, params.MaxReferenceVideoSeconds = 0, 0
	params.TrimStartMs, params.TrimEndMs, params.Regions = 0, 0, nil
	refs := viralReferences(assets)
	segments, err := viralvideo.Compile(state, refs, limits)
	if err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	prepared := &viralPrepared{ViralVideoPreview: ViralVideoPreview{Revision: project.StoryboardRevision, RuleVersion: state.RuleVersion, Segments: segments, Parameters: params, UsesTailFrame: len(segments) > 1}, state: state, refs: refs, limits: limits}
	for _, ref := range refs {
		if ref.Kind == "image" {
			prepared.ImageCount++
		}
		if ref.Kind == "audio" {
			prepared.AudioCount++
		}
	}
	if len(segments) > 1 && !limits.FirstFrame && prepared.ImageCount+1 > limits.MaxImages {
		return nil, BadAuthRequest("连续分段需要为上一段尾帧保留一张图片额度，请减少一张参考图或更换模型")
	}
	raw, _ := json.Marshal([]any{project.StoryboardRevision, state, params, refs, limits, profile, cfg.ChannelID, cfg.Model})
	capability, _ := json.Marshal([]any{params, refs, limits, profile, cfg.ChannelID, cfg.Model})
	capabilityHash := sha256.Sum256(capability)
	prepared.capabilityDigest = hex.EncodeToString(capabilityHash[:])
	digest := sha256.Sum256(raw)
	prepared.Digest = hex.EncodeToString(digest[:16])
	return prepared, nil
}

func (s *Service) PreviewViralVideo(userID, id string, input ViralVideoPreviewInput) (*ViralVideoPreview, error) {
	project, err := s.repo.VideoReplicationProject(userID, id)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	if project.StoryboardRevision != input.Revision {
		return nil, creationConflict("项目已更新，请刷新后再预览")
	}
	prepared, err := s.prepareViralVideo(project)
	if err != nil {
		return nil, err
	}
	return &prepared.ViralVideoPreview, nil
}

func (s *Service) GenerateViralVideo(userID, id string, input ViralVideoGenerateInput, traceID string) (*VideoReplicationProjectView, error) {
	if err := s.requireViralVideo(); err != nil {
		return nil, err
	}
	if !videoReplicationKeyPattern.MatchString(input.IdempotencyKey) {
		return nil, BadAuthRequest("提交标识无效")
	}
	project, err := s.repo.VideoReplicationProject(userID, id)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	state := viralState(project)
	if state.RequestKey == "generate:"+input.IdempotencyKey {
		return s.VideoReplicationProject(userID, id)
	}
	release, err := s.lockViralEdit(project)
	if err != nil {
		return nil, err
	}
	defer func() { release() }()
	prepared, err := s.prepareViralVideo(project)
	if err != nil {
		return nil, err
	}
	if prepared.Revision != input.Revision || prepared.Digest != input.PreviewDigest {
		return nil, creationConflict("剧本、模型或素材配置已变化，请重新预览并确认费用")
	}
	if _, err := videoReplicationBudgetMicrocredits(input.BudgetCredits); err != nil {
		return nil, err
	}
	if input.EstimatedCredits < 0 || math.IsNaN(input.EstimatedCredits) || math.IsInf(input.EstimatedCredits, 0) {
		return nil, BadAuthRequest("预计积分无效")
	}
	if input.BudgetCredits > 0 && input.EstimatedCredits > input.BudgetCredits {
		return nil, BadAuthRequest("预计积分超过确认预算")
	}
	state.RequestKey, state.Stage = "generate:"+input.IdempotencyKey, "generating"
	state.CapabilityDigest = prepared.capabilityDigest
	plan := &VideoReplicationPlan{Strategy: VideoReplicationStrategySegmented, Model: prepared.Parameters.Model, ModelLabel: prepared.Parameters.ModelLabel, TargetSeconds: state.Options.Seconds, TaskCount: len(prepared.Segments), Continuity: "tail_frame", AudioMode: videoReplicationAudioMute, UsesFFmpegCompose: true, EstimatedCredits: input.EstimatedCredits, BudgetCredits: input.BudgetCredits, ConfirmedAt: time.Now(), StoryboardRevision: project.StoryboardRevision + 1}
	if prepared.Parameters.GenerateAudio {
		plan.AudioMode = videoReplicationAudioNative
	}
	storyboard := VideoReplicationStoryboard{Notes: "原创商品视频 · " + state.RuleVersion}
	for i, segment := range prepared.Segments {
		shotID := fmt.Sprintf("viral_%s_%d", prepared.Digest[:12], i+1)
		storyboard.Shots = append(storyboard.Shots, VideoReplicationShot{ID: shotID, Index: i, Title: fmt.Sprintf("第 %d 段", i+1), DurationSec: segment.Seconds, Prompt: segment.Prompt, Voiceover: segment.Voiceover, Subtitle: segment.Subtitle, SourceStartMs: int64(segment.Start) * 1000, SourceEndMs: int64(segment.Start+segment.Seconds) * 1000})
		plan.Segments = append(plan.Segments, VideoReplicationPlanSegment{ShotID: shotID, Seconds: segment.Seconds})
	}
	paramsJSON, _ := json.Marshal(prepared.Parameters)
	storyboardJSON, _ := json.Marshal(storyboard)
	project.ParametersJSON, project.StoryboardJSON, project.StoryboardRevision = string(paramsJSON), string(storyboardJSON), plan.StoryboardRevision
	plan.Digest = videoReplicationDigest(project)
	planJSON, _ := json.Marshal(plan)
	updated, err := s.repo.UpdateViralVideoProject(userID, id, input.Revision, map[string]any{"analysis_json": viralAnalysisJSON(state), "parameters_json": project.ParametersJSON, "storyboard_json": project.StoryboardJSON, "plan_json": string(planJSON), "plan_confirmed_at": plan.ConfirmedAt, "paused": false, "pause_reason": "", "status": model.VideoReplicationStatusGenerating, "stage": "正在提交原创视频", "progress": 0, "error": ""})
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, creationConflict("项目已更新，请重新预览")
	}
	project.PlanJSON, project.PlanConfirmedAt, project.AnalysisJSON = string(planJSON), &plan.ConfirmedAt, viralAnalysisJSON(state)
	release()
	release = func() {}
	_, failure, err := s.submitViralVideo(project, plan, input.IdempotencyKey, nil, false, traceID)
	if err != nil {
		failure = err.Error()
	}
	if failure != "" {
		_ = s.repo.UpdateVideoReplicationProject(userID, id, map[string]any{"status": model.VideoReplicationStatusFailed, "error": clipText(failure, 600), "stage": "视频提交未完成", "paused": true, "pause_reason": clipText(failure, 240)})
	}
	return s.VideoReplicationProject(userID, id)
}

// Uses the normal workbench and ledger; only creative prompt assembly differs.
func (s *Service) submitViralVideo(project *model.VideoReplicationProject, plan *VideoReplicationPlan, key string, shotIDs []string, regenerate bool, traceID string) (int, string, error) {
	checkLease, release, err := s.lockVideoReplicationBudget(project.ID)
	if errors.Is(err, errVideoReplicationBudgetBusy) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", err
	}
	defer release()
	fresh, err := s.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		return 0, "", err
	}
	confirmed, err := requireConfirmedVideoReplicationPlan(fresh)
	if err != nil {
		return 0, "", err
	}
	if confirmed.Digest != plan.Digest {
		return 0, "", creationConflict("生成方案已改变")
	}
	project, plan = fresh, confirmed
	prepared, err := s.prepareViralVideo(project)
	if err != nil {
		return 0, "", err
	}
	storyboard := videoReplicationStoryboard(project)
	if prepared.state.CapabilityDigest != prepared.capabilityDigest {
		return 0, "", creationConflict("后台模型能力、渠道或素材配置已变化，请重新预览确认")
	}
	if storyboard == nil || len(storyboard.Shots) != len(prepared.Segments) {
		return 0, "", creationConflict("视频分段方案已失效，请重新预览")
	}
	for i, segment := range prepared.Segments {
		if storyboard.Shots[i].Prompt != segment.Prompt || storyboard.Shots[i].DurationSec != segment.Seconds {
			return 0, "", creationConflict("创作规则或模型能力变化，请重新预览生成方案")
		}
	}
	runs, err := s.repo.VideoReplicationRuns(project.UserID, project.ID)
	if err != nil {
		return 0, "", err
	}
	succeeded, _ := videoReplicationChosenRuns(runs)
	for _, run := range runs {
		if videoReplicationRunActive(run.Status) {
			return 0, "", nil
		}
	}
	for i, segment := range prepared.Segments {
		shot := storyboard.Shots[i]
		if len(shotIDs) > 0 && !containsString(shotIDs, shot.ID) {
			continue
		}
		if _, ok := succeeded[shot.ID]; ok && !regenerate {
			continue
		}
		runKey := key + ":" + shot.ID
		if _, err := s.repo.VideoReplicationRunByKey(project.ID, runKey); err == nil {
			continue
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, "", err
		}
		taskRefs := []workbench.TaskReference{}
		tailFrame, tailRun := "", ""
		if i > 0 {
			previous, ok := succeeded[storyboard.Shots[i-1].ID]
			if !ok {
				return 0, "", nil
			}
			tailFrame, err = s.extractDramaTailFrame(project.UserID, previous.OutputResourceID)
			if err != nil {
				return 0, "上一段尾帧抽取失败：" + err.Error(), nil
			}
			tailRun = previous.ID
		}
		for _, ref := range prepared.refs {
			if ref.Kind == "image" && tailFrame != "" && prepared.limits.FirstFrame {
				continue
			}
			role := "reference"
			if ref.Kind == "image" && prepared.limits.FirstFrame {
				role = "first_frame"
			}
			taskRefs = append(taskRefs, workbench.TaskReference{ResourceID: ref.ResourceID, Kind: ref.Kind, Role: role})
		}
		if tailFrame != "" {
			role := "reference"
			if prepared.limits.FirstFrame {
				role = "first_frame"
			}
			taskRefs = append(taskRefs, workbench.TaskReference{ResourceID: tailFrame, Kind: "image", Role: role})
		}
		params := prepared.Parameters
		runParams, _ := json.Marshal(videoReplicationRunParameters{Seconds: segment.Seconds, Ratio: params.Ratio, Resolution: params.Resolution, Model: params.Model, ModelLabel: params.ModelLabel, VideoType: VideoReplicationTypeViral, Strategy: plan.Strategy, TailFrame: tailFrame, TailRun: tailRun})
		run := &model.VideoReplicationShotRun{ID: newID(), ProjectID: project.ID, UserID: project.UserID, ShotID: shot.ID, IdempotencyKey: runKey, Status: model.VideoReplicationRunSubmitting, Prompt: segment.Prompt, ParametersJSON: string(runParams)}
		created, err := s.repo.ReserveVideoReplicationRun(run)
		if err != nil {
			return 0, "", err
		}
		if !created {
			return 0, "", nil
		}
		parameters := map[string]any{"seconds": segment.Seconds, "ratio": params.Ratio, "resolution": params.Resolution, "generateAudio": params.GenerateAudio, "watermark": params.Watermark}
		request := WorkbenchTaskInput{VideoReplicationProjectID: project.ID, Kind: WorkbenchKindVideo, Prompt: segment.Prompt, Model: params.Model, LogicalModelID: params.LogicalModelID, ChannelID: params.ChannelID, Parameters: parameters, References: taskRefs}
		request.BillingChargeLimitMicrocredits, err = s.videoReplicationRemainingBudget(project, plan)
		if err == nil {
			err = checkLease()
		}
		if err != nil {
			_ = s.repo.UpdateVideoReplicationRun(run.ID, map[string]any{"status": model.VideoReplicationRunFailed, "error": "任务未提交：" + clipText(err.Error(), 300)})
			return 0, "", err
		}
		task, err := s.CreateWorkbenchTask(project.UserID, request, traceID, run.ID)
		if err != nil {
			_ = s.repo.UpdateVideoReplicationRun(run.ID, map[string]any{"status": model.VideoReplicationRunFailed, "error": "提交失败：" + clipText(err.Error(), 400)})
			if errors.Is(err, repository.ErrBillingChargeLimit) {
				return 0, s.pauseVideoReplicationBudget(project, plan), nil
			}
			return 0, fmt.Sprintf("第 %d 段：%s", i+1, err.Error()), nil
		}
		_ = s.repo.UpdateVideoReplicationRun(run.ID, map[string]any{"task_id": task.ID, "status": videoReplicationRunStatus(task.Status)})
		if err := s.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"paused": false, "pause_reason": "", "error": "", "status": model.VideoReplicationStatusGenerating, "stage": "原创视频生成中"}); err != nil {
			return 1, "", err
		}
		return 1, "", nil
	}
	return 0, "", nil
}

func viralGenerationFailure(storyboard *VideoReplicationStoryboard, runs []model.VideoReplicationShotRun) string {
	if storyboard == nil {
		return ""
	}
	for i, shot := range storyboard.Shots {
		var latest *model.VideoReplicationShotRun
		for j := range runs {
			if runs[j].ShotID == shot.ID && (latest == nil || runs[j].Version > latest.Version) {
				latest = &runs[j]
			}
		}
		if latest != nil && (latest.Status == model.VideoReplicationRunFailed || latest.Status == model.VideoReplicationRunCancelled) {
			return fmt.Sprintf("第 %d 段未完成：%s", i+1, strings.TrimSpace(latest.Error))
		}
	}
	return ""
}
