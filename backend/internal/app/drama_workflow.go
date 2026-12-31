package app

import (
	"fmt"

	"yingce/backend/internal/model"
)

const (
	dramaWorkflowSetup   = "setup"
	dramaWorkflowWriting = "writing"
	dramaWorkflowReview  = "review"
	dramaWorkflowMedia   = "media"
	dramaWorkflowFinal   = "final"
	dramaWorkflowBlocked = "blocked"
)

var dramaWorkflowStageRank = map[string]int{
	model.DramaEpisodeQueued:  0,
	model.DramaEpisodeScript:  1,
	model.DramaEpisodePrompts: 2,
	model.DramaEpisodeReview:  3,
	model.DramaEpisodeVideo:   4,
	model.DramaEpisodeRender:  5,
	model.DramaEpisodeDone:    6,
}

// dramaWorkflowSnapshot 把已有的作品、分集、收件箱和队列状态聚合成项目级读模型。
// 它不改变调度策略，只统一页面对当前工作流的解释。
func dramaWorkflowSnapshot(summary DramaSummary) DramaWorkflowSnapshot {
	total := len(summary.Episodes)
	warningItems := 0
	for _, episode := range summary.Episodes {
		if episode.Warning != "" {
			warningItems++
		}
	}

	runningJobs := summary.JobCounts[model.DramaJobRunning]
	queuedJobs := summary.JobCounts[model.DramaJobQueued]
	reviewItems := 0
	for _, item := range summary.Inbox {
		if item.Kind == "review" {
			reviewItems++
		}
	}

	steps := []DramaWorkflowStep{
		dramaWorkflowStep("script", "剧本", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return dramaWorkflowStageRank[episode.Stage] >= dramaWorkflowStageRank[model.DramaEpisodePrompts]
		}),
		dramaWorkflowStep("prompts", "提示词", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.Stats.Segments > 0 && episode.Stats.PromptReady >= episode.Stats.Segments
		}),
		dramaWorkflowStep("media", "视频", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.Stats.Segments > 0 && episode.Stats.VideoReady >= episode.Stats.Segments
		}),
		dramaWorkflowStep("final", "成片", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.Stage == model.DramaEpisodeDone && !episode.FinalStale
		}),
	}

	completed := steps[len(steps)-1].Done
	progressUnits := 0
	for _, step := range steps {
		progressUnits += step.Done
	}
	progress := 0
	if total > 0 {
		progress = progressUnits * 100 / (total * len(steps))
	}

	action := summary.Production.NextAction.Action
	outcome := "in_progress"
	switch {
	case summary.InboxFailureCount > 0 || action == DramaNextActionRetryFailed:
		outcome = "failed"
		if progressUnits > 0 {
			outcome = "partial"
		}
	case action == DramaNextActionComplete && total > 0 && completed == total:
		outcome = "succeeded"
		if warningItems > 0 {
			outcome = "success_with_warning"
		}
	}
	phase, phaseLabel := dramaWorkflowPhase(action, runningJobs+queuedJobs)
	if phase == dramaWorkflowWriting || phase == dramaWorkflowReview || phase == dramaWorkflowMedia {
		preferred := map[string]string{dramaWorkflowMedia: "media", dramaWorkflowReview: "prompts"}[phase]
		if phase == dramaWorkflowReview && summary.Production.Settings.ReviewMode == DramaReviewSample && summary.Production.NextAction.NextSegmentIndex == nil {
			preferred = "final"
		}
		for index := range steps {
			if preferred != "" && steps[index].Key == preferred || preferred == "" && steps[index].State != "done" {
				steps[index].State = "active"
				break
			}
		}
	}
	markDramaWorkflowStepBlocked(steps, summary)
	return DramaWorkflowSnapshot{
		Phase:              phase,
		PhaseLabel:         phaseLabel,
		Outcome:            outcome,
		Progress:           progress,
		CompletedEpisodes:  completed,
		TotalEpisodes:      total,
		RunningJobs:        runningJobs,
		QueuedJobs:         queuedJobs,
		FailedItems:        summary.InboxFailureCount,
		WarningItems:       warningItems,
		ReviewItems:        reviewItems,
		AwaitingMediaCount: summary.Production.NextAction.AwaitingMediaCount,
		Steps:              steps,
		PrimaryAction:      summary.Production.NextAction,
	}
}

func dramaWorkflowStep(key, label string, episodes []DramaEpisodeRow, doneWhen func(DramaEpisodeRow) bool) DramaWorkflowStep {
	done := 0
	for _, episode := range episodes {
		if doneWhen(episode) {
			done++
		}
	}

	state := "todo"
	if len(episodes) > 0 && done == len(episodes) {
		state = "done"
	}
	return DramaWorkflowStep{Key: key, Label: label, State: state, Done: done, Total: len(episodes), Detail: fmt.Sprintf("%d/%d 集", done, len(episodes))}
}

func markDramaWorkflowStepBlocked(steps []DramaWorkflowStep, summary DramaSummary) {
	counts := map[string]int{}
	for _, item := range summary.Inbox {
		if item.Severity != "error" {
			continue
		}
		key := "media"
		if item.Kind == "segment_failed" && item.Media == "prompt" {
			key = "prompts"
		} else if item.Kind == "episode_error" {
			key = "script"
			if episode, found := dramaEpisodeByID(summary.Episodes, item.EpisodeID); found && (episode.Stage == model.DramaEpisodeRender || episode.Stage == model.DramaEpisodeDone) {
				key = "final"
			}
		}
		counts[key]++
	}
	for index := range steps {
		count := counts[steps[index].Key]
		if count == 0 {
			continue
		}
		steps[index].State = "blocked"
		steps[index].Detail = fmt.Sprintf("%d 项待处理", count)
	}
	if len(counts) > 0 || summary.Production.NextAction.Action == DramaNextActionResume || summary.Production.Status != model.DramaStatusPaused || summary.Production.PauseReason == "" {
		return
	}
	for index := range steps {
		if steps[index].State == "done" {
			continue
		}
		steps[index].State = "blocked"
		steps[index].Detail = summary.Production.PauseReason
		return
	}
}

func dramaWorkflowPhase(action string, activeJobs int64) (string, string) {
	switch action {
	case DramaNextActionStart:
		return dramaWorkflowSetup, "准备开始"
	case DramaNextActionComplete:
		return dramaWorkflowFinal, "全部完成"
	case DramaNextActionEditFinal:
		return dramaWorkflowFinal, "待本机合成"
	case DramaNextActionResume:
		return "paused", "制作已暂停"
	case DramaNextActionBlocked, DramaNextActionRetryFailed:
		return dramaWorkflowBlocked, "需要处理"
	case DramaNextActionReview:
		return dramaWorkflowReview, "等待确认"
	case DramaNextActionReleaseMedia:
		return dramaWorkflowMedia, "等待放行"
	}
	if activeJobs > 0 {
		return dramaWorkflowWriting, "自动制作中"
	}
	return dramaWorkflowWriting, "等待调度"
}
