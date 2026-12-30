package app

import "yingce/backend/internal/model"

const (
	DramaNextActionStart        = "start"
	DramaNextActionResume       = "resume"
	DramaNextActionReleaseMedia = "release_media"
	DramaNextActionReview       = "review"
	DramaNextActionEditFinal    = "edit_final"
	DramaNextActionRetryFailed  = "retry_failed"
	DramaNextActionWait         = "wait"
	DramaNextActionComplete     = "complete"
	DramaNextActionBlocked      = "blocked"
)

func dramaNextAction(summary DramaSummary) DramaNextAction {
	action := DramaNextAction{
		Action:             DramaNextActionWait,
		Reason:             "正在准备下一步",
		FailedCount:        summary.InboxFailureCount,
		AwaitingMediaCount: countAwaitingDramaMedia(summary.Episodes),
	}
	action.RecoverableCount = action.FailedCount

	if summary.Production.Status == model.DramaStatusDraft {
		action.Action = DramaNextActionStart
		action.Reason = "准备开始生成剧本与分镜"
		action.RecoverableCount = 0
		return action
	}

	if summary.Production.Status == model.DramaStatusPaused && summary.Production.PauseReason == dramaBudgetPauseReason {
		action.Action = DramaNextActionBlocked
		action.Reason = summary.Production.PauseReason
		action.RecoverableCount = 0
		return action
	}

	if summary.Production.Status == model.DramaStatusPaused && (summary.Production.PauseReason == "" || summary.Production.PauseReason == dramaCreditsReason) {
		action.Action, action.Reason = DramaNextActionResume, firstNonEmpty(summary.Production.PauseReason, "制作已暂停，继续后会从当前进度接着制作")
		action.RecoverableCount = 0
		return action
	}
	if action.FailedCount > 0 || summary.Production.Status == model.DramaStatusPaused && summary.Production.PauseReason != "" {
		action.Action = DramaNextActionRetryFailed
		action.Reason = formatDramaUserError(summary.Production.PauseReason, "paused")
		if action.Reason == "" {
			for _, item := range summary.Inbox {
				if item.Severity == "error" {
					action.Reason = item.Title + " · " + item.Detail
					break
				}
			}
		}
		if action.Reason == "" {
			action.Reason = "重试后从当前进度继续"
		}
		return action
	}

	if item, ok := firstDramaInboxItem(summary.Inbox, "review"); ok {
		action.Action = DramaNextActionReview
		action.Reason = item.Detail
		action.RequiresConfirmation = true
		action.NextEpisodeID = item.EpisodeID
		action.NextEpisodeNumber = item.EpisodeNumber
		if item.Media == "prompt" {
			action.NextSegmentIndex = &item.SegmentIndex
		}
		if action.NextEpisodeID != "" {
			if episode, found := dramaEpisodeByID(summary.Episodes, action.NextEpisodeID); found {
				action.NextEpisodeNumber = episode.Number
			}
		}
		return action
	}

	if action.AwaitingMediaCount > 0 {
		action.Action = DramaNextActionReleaseMedia
		action.Reason = "确认后可开始生成提示词已就绪的段"
		action.RequiresConfirmation = true
		if episode, ok := firstDramaAwaitingEpisode(summary.Episodes); ok {
			action.NextEpisodeID = episode.ID
			action.NextEpisodeNumber = episode.Number
		}
		return action
	}

	for _, episode := range summary.Episodes {
		if episode.Stage == model.DramaEpisodeRender {
			action.Action, action.Reason = DramaNextActionEditFinal, "段视频已就绪，可在本机剪辑并保存本集成片"
			action.NextEpisodeID, action.NextEpisodeNumber = episode.ID, episode.Number
			return action
		}
	}
	if summary.Production.Status == model.DramaStatusCompleted {
		action.Action = DramaNextActionComplete
		action.Reason = "全部集已完成"
		action.RecoverableCount = 0
		return action
	}

	activeJobs := summary.JobCounts[model.DramaJobQueued] + summary.JobCounts[model.DramaJobRunning]
	if activeJobs > 0 {
		action.Action = DramaNextActionWait
		action.Reason = "正在处理任务，完成后会自动继续"
		action.RecoverableCount = 0
		return action
	}

	action.RecoverableCount = 0
	return action
}

func countAwaitingDramaMedia(episodes []DramaEpisodeRow) int {
	count := 0
	for _, episode := range episodes {
		if episode.AwaitingMedia {
			count++
		}
	}
	return count
}

func firstDramaAwaitingEpisode(episodes []DramaEpisodeRow) (DramaEpisodeRow, bool) {
	for _, episode := range episodes {
		if episode.AwaitingMedia {
			return episode, true
		}
	}
	return DramaEpisodeRow{}, false
}

func firstDramaInboxItem(items []DramaInboxItem, kind string) (DramaInboxItem, bool) {
	for _, item := range items {
		if item.Kind == kind {
			return item, true
		}
	}
	return DramaInboxItem{}, false
}

func dramaEpisodeByID(episodes []DramaEpisodeRow, id string) (DramaEpisodeRow, bool) {
	for _, episode := range episodes {
		if episode.ID == id {
			return episode, true
		}
	}
	return DramaEpisodeRow{}, false
}
