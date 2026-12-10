package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

// 爆款策划按顺序生成片段。上一段的最后一帧优先作为下一段的首帧，
// 只支持参考模式的通道用尾帧参考，保留商品图、参考视频和参考音频。

const (
	viralContinuityTail        = "tail_reference"
	viralContinuityIndependent = "independent"
)

func viralTailFrameFits(segmentCount, imageCount, maxReferenceImages, otherReferenceCount int, limits ...int) bool {
	total := 20
	if len(limits) > 0 && limits[0] > 0 {
		total = min(total, limits[0])
	}
	return segmentCount > 1 && maxReferenceImages > imageCount && imageCount+otherReferenceCount < total
}

// viralTailRule 是衔接段提示词开头的规则；n 是尾帧在参考图里的序号。
func viralTailRule(n int) string {
	frame := "指定首帧"
	if n > 0 {
		frame = fmt.Sprintf("@图片%d", n)
	}
	return fmt.Sprintf("【衔接上一段】%s 是上一段视频的最后一帧，以这个画面开场，从同一动作状态接着拍。继承人物、服装、商品、场景和光线，不重演开场、不重复上一句台词。商品外观仍以商品图为准。尾帧不提供声音；按本段已写明的说话者、台词、语气与声音设计生成，主要对白清楚可辨，不自行重启音乐或添加开场音效。", frame)
}

// viralVideoProfile 读取所选渠道模型真实的视频能力（时长档位、提示词上限）；读不到时返回 nil，由任务准入兜底。
func (s *Service) viralVideoProfile(cfg providerConfig) *VideoCapabilityConfig {
	item, err := s.repo.ChannelModelByKey(cfg.ChannelID, providerChannelModelKey(cfg))
	if err != nil {
		return nil
	}
	profile, err := DecodeModelCapabilityConfig(item.CapabilityConfigJSON)
	if err != nil || profile == nil || profile.Video == nil {
		return nil
	}
	normalized, err := NormalizeModelCapabilityConfigForModel("video", string(item.Protocol), firstNonEmpty(item.ProviderModelKey, item.ModelKey), profile)
	if err != nil || normalized == nil || normalized.Video == nil {
		return nil
	}
	return normalized.Video
}

// viralVideoSeconds 返回模型允许的单段秒数；空表示不限制。
func viralVideoSeconds(profile *VideoCapabilityConfig) []int {
	if profile == nil {
		return nil
	}
	if profile.Duration.Selection == "enum" {
		return append([]int{}, profile.Duration.Values...)
	}
	step := max(profile.Duration.Step, 1)
	values := []int{}
	for value := max(profile.Duration.Min, 1); value <= profile.Duration.Max; value += step {
		values = append(values, value)
	}
	return values
}

func viralSecondsLabel(values []int) string {
	if len(values) > 3 && values[len(values)-1]-values[0] == len(values)-1 {
		return fmt.Sprintf("%d–%d", values[0], values[len(values)-1])
	}
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprint(value))
	}
	return strings.Join(parts, "/")
}

// viralFinalPrompt 是某段提交给模型的完整提示词（衔接说明、模型引用写法、反提示词都算上），用于提交前按模型上限校验。
func viralFinalPrompt(prompt string, chained bool, tailIndex int, params VideoReplicationParameters) string {
	if chained {
		prompt = viralTailRule(tailIndex) + "\n" + prompt
	}
	prompt = viralModelPrompt(prompt, params)
	negative := videoReplicationKnowledgeNegative(videoReplicationModelFamily(params))
	if params.ViralReviewPlan != nil && params.ViralReviewPlan.Inputs != nil && viralStyledMedium(params.ViralReviewPlan.Inputs.CreativeBrief) {
		negative = "保持选定媒介；禁止角色外观漂移、商品标识变形、无因果的肢体变化、非设计的闪烁和文字水印。"
	}
	if negative != "" && !strings.Contains(prompt, negative) {
		prompt = strings.TrimSpace(prompt) + "\n" + negative
	}
	return prompt
}

// viralRunTail 返回这个版本衔接的上一段版本 ID（第 1 段为空）。
func viralRunTail(run model.VideoReplicationShotRun) string {
	var params videoReplicationRunParameters
	_ = json.Unmarshal([]byte(run.ParametersJSON), &params)
	return params.TailRun
}

// viralLatestRun 返回某段版本号最大的画面版本。
func viralLatestRun(runs []model.VideoReplicationShotRun, shotID string) (model.VideoReplicationShotRun, bool) {
	var latest model.VideoReplicationShotRun
	found := false
	for _, run := range runs {
		if run.Kind != "voice" && run.ShotID == shotID && (!found || run.Version > latest.Version) {
			latest, found = run, true
		}
	}
	return latest, found
}

type viralChainStep struct {
	complete bool
	index    int
	prev     *model.VideoReplicationShotRun
	// tried 表示这一段已经按同一个上一段版本提交过；failure 是这些尝试都结束且没有成功时的原因。
	tried   bool
	failure string
	attempt *model.VideoReplicationShotRun
}

// viralChainNext 找出链条上第一段需要（重新）生成的片段：没有采用版本，或采用版本衔接的不是当前采用的上一段。
func viralChainNext(storyboard VideoReplicationStoryboard, runs []model.VideoReplicationShotRun) viralChainStep {
	chosen, _ := videoReplicationChosenRuns(runs)
	var prev *model.VideoReplicationShotRun
	for index, shot := range storyboard.Shots {
		prevID := ""
		if prev != nil {
			prevID = prev.ID
		}
		run, ok := chosen[shot.ID]
		// 整体重新生成时旧版本仍是成功的：比采用版本更新、衔接同一上一段却没成功的尝试优先，免得失败被旧成片掩盖。
		if latest, found := viralLatestRun(runs, shot.ID); found && latest.Status != model.VideoReplicationRunSucceeded && viralRunTail(latest) == prevID && (!ok || latest.Version > run.Version) {
			ok = false
		}
		if ok && viralRunTail(run) == prevID {
			current := run
			prev = &current
			continue
		}
		step := viralChainStep{index: index, prev: prev}
		if latest, found := viralLatestRun(runs, shot.ID); found && viralRunTail(latest) == prevID && (!ok || latest.Version > run.Version) {
			step.tried = true
			step.attempt = &latest
			if latest.Status == model.VideoReplicationRunFailed || latest.Status == model.VideoReplicationRunCancelled {
				step.failure = firstNonEmpty(latest.Error, "生成失败")
			}
		}
		return step
	}
	return viralChainStep{complete: true}
}

// submitViralChain 提交链条上的下一段。force（用户点击生成 / 重新生成）时即使这一段按同一尾帧失败过也再提交；
// restart 时从第 1 段整体重来。后台同步以 force=false 调用：失败过的段不自动重试，由用户决定。
func (s *Service) submitViralChain(project *model.VideoReplicationProject, plan *VideoReplicationPlan, key string, force, restart bool, traceID string) (int, string, error) {
	material, err := s.viralSubmitMaterial(project)
	if err != nil {
		return 0, "", err
	}
	runs, err := s.repo.VideoReplicationRuns(project.UserID, project.ID)
	if err != nil {
		return 0, "", err
	}
	for _, run := range runs {
		if run.Kind != "voice" && videoReplicationRunActive(run.Status) {
			return 0, "", nil
		}
	}
	step := viralChainNext(*material.storyboard, runs)
	if restart {
		step = viralChainStep{index: 0}
	} else if step.complete || (step.tried && !force) {
		return 0, "", nil
	}
	shot := material.storyboard.Shots[step.index]
	target := viralTarget{shotID: shot.ID, prompt: shot.Prompt, seconds: shot.DurationSec, index: step.index, tail: step.prev}
	ok, failure, err := s.submitViralTarget(project, plan, material, target, key, traceID)
	if ok {
		return 1, failure, err
	}
	return 0, failure, err
}

// advanceViralChain 是同步流程里的续接：没有进行中的任务时提交下一段；
// 返回新提交数、链条是否还没走完（未走完不能合成），以及需要报给用户的失败。
func (s *Service) advanceViralChain(project *model.VideoReplicationProject, plan *VideoReplicationPlan, storyboard VideoReplicationStoryboard, active int) (int, bool, string) {
	runs, err := s.repo.VideoReplicationRuns(project.UserID, project.ID)
	if err != nil {
		return 0, true, ""
	}
	step := viralChainNext(storyboard, runs)
	if step.complete {
		return 0, false, ""
	}
	if active > 0 || project.Paused {
		return 0, true, ""
	}
	if step.tried {
		if step.failure != "" {
			return 0, true, fmt.Sprintf("第 %d 段生成失败：%s", step.index+1, step.failure)
		}
		return 0, true, ""
	}
	prevID := "root"
	if step.prev != nil {
		prevID = step.prev.ID
	}
	// 同一个上一段版本只续接一次：多个后端实例 / 前端轮询并发同步时按幂等键去重。
	submitted, failure, err := s.submitViralChain(project, plan, "chain-"+prevID, false, false, "")
	if err != nil {
		failure = err.Error()
	}
	if failure != "" {
		return submitted, true, fmt.Sprintf("第 %d 段提交失败：%s", step.index+1, failure)
	}
	return submitted, true, ""
}
