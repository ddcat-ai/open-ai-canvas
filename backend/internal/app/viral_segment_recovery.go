package app

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
)

type ViralSegmentRetry struct {
	ShotID    string `json:"shotId"`
	AttemptID string `json:"attemptId"`
	Prompt    string `json:"prompt"`
}

type ViralCompletedSegment struct {
	Number     int    `json:"number"`
	ResourceID string `json:"resourceId"`
}

type ViralSegmentFailure struct {
	Number        int     `json:"number"`
	ShotID        string  `json:"shotId"`
	AttemptID     string  `json:"attemptId"`
	Prompt        string  `json:"prompt"`
	Reason        string  `json:"reason"`
	BillingStatus string  `json:"billingStatus"`
	RefundCredits float64 `json:"refundCredits,omitempty"`
	taskID        string
}

type ViralSegmentRecovery struct {
	Completed []ViralCompletedSegment `json:"completed"`
	Total     int                     `json:"total"`
	Failure   *ViralSegmentFailure    `json:"failure,omitempty"`
}

func (failure *ViralSegmentFailure) setBilling(order model.BillingOrder) {
	if order.Status == "" {
		failure.BillingStatus = "not_charged"
		return
	}
	failure.BillingStatus = string(order.Status)
	failure.RefundCredits = float64(order.RefundedAmountMicrocredits) / float64(CreditScale)
}

func viralSegmentFailureReason(raw string) string {
	message := strings.ToLower(raw)
	review := strings.Contains(message, "sensitive") || strings.Contains(message, "moderation") || strings.Contains(message, "safety")
	switch {
	case strings.Contains(message, "privacyinformation"), strings.Contains(message, "敏感真人"), strings.Contains(message, "真人形象"):
		return "portrait"
	case review && strings.Contains(message, "inputtext"), strings.Contains(message, "提示词未通过"):
		return "text_review"
	case review && strings.Contains(message, "inputimage"):
		return "image_review"
	case review && strings.Contains(message, "inputvideo"):
		return "video_review"
	case review && strings.Contains(message, "inputaudio"):
		return "audio_review"
	case review && strings.Contains(message, "outputvideo"):
		return "output_review"
	case strings.Contains(message, "安全审核"), strings.Contains(message, "安全检查"), strings.Contains(message, "content policy"), strings.Contains(message, "content_policy"), strings.Contains(message, "moderation"), strings.Contains(message, "sensitivecontent"):
		return "review"
	case strings.Contains(message, "尾帧抽取失败"):
		return "tail_frame"
	case strings.Contains(message, "积分不足"):
		return "credits"
	case videoReplicationTransientSubmitError(message):
		return "temporary"
	default:
		return "unknown"
	}
}

func viralSegmentRecovery(project *model.VideoReplicationProject, plan *VideoReplicationPlan, storyboard *VideoReplicationStoryboard, runs []model.VideoReplicationShotRun) *ViralSegmentRecovery {
	if videoReplicationParameters(project).ViralSource == "" || plan == nil || plan.Strategy != VideoReplicationStrategySegmented || plan.Continuity != viralContinuityTail || storyboard == nil || len(storyboard.Shots) == 0 {
		return nil
	}
	step := viralChainNext(*storyboard, runs)
	completed := step.index
	if step.complete {
		completed = len(storyboard.Shots)
	}
	chosen, _ := videoReplicationChosenRuns(runs)
	recovery := &ViralSegmentRecovery{Total: len(storyboard.Shots), Completed: make([]ViralCompletedSegment, 0, completed)}
	for index, shot := range storyboard.Shots[:completed] {
		recovery.Completed = append(recovery.Completed, ViralCompletedSegment{Number: index + 1, ResourceID: chosen[shot.ID].OutputResourceID})
	}
	if project.Status == model.VideoReplicationStatusFailed && !project.Paused && !step.complete {
		shot := storyboard.Shots[step.index]
		failure := &ViralSegmentFailure{Number: step.index + 1, ShotID: shot.ID, Prompt: shot.Prompt, Reason: viralSegmentFailureReason(firstNonEmpty(step.failure, project.Error, project.Stage))}
		if step.attempt != nil {
			failure.AttemptID, failure.taskID = step.attempt.ID, step.attempt.TaskID
			var params videoReplicationRunParameters
			_ = json.Unmarshal([]byte(step.attempt.ParametersJSON), &params)
			failure.Prompt = firstNonEmpty(params.RetryPrompt, failure.Prompt)
		}
		recovery.Failure = failure
	}
	return recovery
}

func (s *Service) retryViralSegment(project *model.VideoReplicationProject, input ViralSegmentRetry) (*VideoReplicationProjectView, error) {
	assets, err := s.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		return nil, err
	}
	plan, err := requireConfirmedVideoReplicationPlan(project, assets...)
	if err != nil {
		return nil, err
	}
	material, err := s.viralSubmitMaterial(project)
	if err != nil {
		return nil, err
	}
	runs, err := s.repo.VideoReplicationRuns(project.UserID, project.ID)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if videoReplicationRunActive(run.Status) {
			return s.VideoReplicationProject(project.UserID, project.ID)
		}
	}
	recovery := viralSegmentRecovery(project, plan, material.storyboard, runs)
	if recovery == nil || recovery.Failure == nil || recovery.Failure.ShotID != input.ShotID || recovery.Failure.AttemptID != input.AttemptID {
		return nil, &AppError{Status: 409, Code: 409, Reason: "viral_segment_changed", Message: "当前片段已变化，请重新查看作品"}
	}
	step := viralChainNext(*material.storyboard, runs)
	shot := material.storyboard.Shots[step.index]
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" || !viralPromptFits(prompt, step.prev != nil, len(material.references)+1, material.params, nil, "") {
		return nil, BadAuthRequest("请填写有效的片段提示词")
	}
	if recovery.Failure.Reason == "review" || strings.HasSuffix(recovery.Failure.Reason, "_review") || recovery.Failure.Reason == "portrait" {
		if prompt == strings.TrimSpace(recovery.Failure.Prompt) {
			return nil, BadAuthRequest("请先调整本段提示词再重试")
		}
	}
	attemptID := input.AttemptID
	if attemptID == "" && step.prev != nil {
		attemptID = step.prev.ID
	}
	// Two tabs retrying the same failed attempt reserve the same run, even with different edits.
	key := "viral-resume-" + firstNonEmpty(attemptID, "root")
	if used, err := s.repo.VideoReplicationKeyUsed(project.ID, key); err != nil {
		return nil, err
	} else if used {
		return s.VideoReplicationProject(project.UserID, project.ID)
	}
	target := viralTarget{shotID: shot.ID, prompt: prompt, seconds: shot.DurationSec, index: step.index, tail: step.prev, retryPrompt: prompt}
	submitted, failure, err := s.submitViralTarget(project, plan, material, target, key, "")
	if err != nil || failure != "" {
		if err != nil {
			if used, _ := s.repo.VideoReplicationKeyUsed(project.ID, key); used {
				return s.VideoReplicationProject(project.UserID, project.ID)
			}
			return nil, err
		}
		values := map[string]any{"status": model.VideoReplicationStatusFailed, "stage": "片段提交失败", "error": clipText(failure, 600)}
		if err := s.repo.UpdateVideoReplicationProject(project.UserID, project.ID, values); err != nil {
			return nil, err
		}
		return s.VideoReplicationProject(project.UserID, project.ID)
	}
	if submitted {
		if err := s.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"status": model.VideoReplicationStatusGenerating, "stage": "正在提交生成任务", "error": "", "progress": step.index * 100 / recovery.Total}); err != nil {
			return nil, err
		}
	}
	return s.VideoReplicationProject(project.UserID, project.ID)
}
