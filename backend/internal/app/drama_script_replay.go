package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 已结算的分镜先重放结果，应用成功后再清除集错误。重复点击重试也必须保留原版本。
func retryDramaScriptResults(repo *repository.Repository, userID, projectID string) ([]string, error) {
	episodes, err := repo.FailedDramaScriptEpisodes(projectID)
	if err != nil {
		return nil, err
	}
	var keepEpisodes []string
	for _, episode := range episodes {
		legacyTiming := strings.Contains(episode.Error, "场内镜头不足以支撑所选时长档位") || strings.Contains(episode.Error, "按场景分段并计入模型档位后至少需")
		job, err := repo.LatestDramaJob(projectID, model.DramaJobScript, episode.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if legacyTiming {
				keepEpisodes = append(keepEpisodes, episode.ID)
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		var payload dramaRevisionPayload
		if job.PayloadJSON != "" {
			if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
				return nil, err
			}
		}
		if legacyTiming {
			payload.TimingFailed = true
		}
		if !payload.TimingFailed {
			if job.TaskID == "" || (job.Status != model.DramaJobFailed && job.Status != model.DramaJobRunning) {
				continue
			}
			status, err := repo.TaskStatus(job.TaskID)
			if err != nil {
				return nil, err
			}
			if status != model.TaskStatusSucceeded {
				continue
			}
		}
		keepEpisodes = append(keepEpisodes, episode.ID)
		if job.Status != model.DramaJobFailed || episode.Error != truncateRunes(job.Error, 300) || job.PayloadJSON == "" || episode.Revision != payload.Revision ||
			episode.RewriteReviewRequired != (payload.Rewrite != nil) {
			continue
		}
		err = repo.WithDramaEpisodeRevision(projectID, episode.ID, episode.Revision, func(locked *repository.Repository) error {
			return replayDramaScript(locked, userID, job, payload)
		})
		if err != nil && !errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) && !errors.Is(err, repository.ErrDramaJobChanged) {
			return nil, err
		}
	}
	return keepEpisodes, nil
}

func replayDramaScript(repo *repository.Repository, userID string, job *model.DramaJob, payload dramaRevisionPayload) error {
	var attempts []DramaJobAttempt
	if job.AttemptsJSON == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(job.AttemptsJSON), &attempts); err != nil {
		return err
	}
	var attempt DramaJobAttempt
	for _, candidate := range slices.Backward(attempts) {
		if candidate.TaskID != "" {
			attempt = candidate
			break
		}
	}
	if attempt.TaskID == "" || attempt.Status != string(model.TaskStatusSucceeded) || (job.TaskID != "" && job.TaskID != attempt.TaskID) {
		return nil
	}
	task, err := repo.TaskForUser(userID, attempt.TaskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if task.Type != "canvas_text" || task.Operation != "text" || task.Status != model.TaskStatusSucceeded || !dramaTaskMatchesJob(task, job) {
		return nil
	}
	if payload.TimingFailed {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		job.PayloadJSON = string(encoded)
	}
	previousTask := job.TaskID
	job.TaskID, job.Status, job.Error, job.FinishedAt = task.ID, model.DramaJobRunning, "", nil
	job.CostMicrocredits = attempt.CostMicrocredits
	return repo.BindDramaJobTask(job, model.DramaJobFailed, previousTask)
}

func dramaTaskMatchesJob(task *model.Task, job *model.DramaJob) bool {
	if task.ProjectID != job.ProjectID {
		return false
	}
	var input struct {
		Metadata struct {
			Source     string `json:"source"`
			ProjectID  string `json:"domainProjectId"`
			EpisodeID  string `json:"episodeId"`
			ShotID     string `json:"shotId"`
			DramaJobID string `json:"dramaJobId"`
		} `json:"metadata"`
	}
	return json.Unmarshal([]byte(task.InputJSON), &input) == nil && input.Metadata.Source == "drama_production" &&
		input.Metadata.ProjectID == job.ProjectID && input.Metadata.EpisodeID == job.EpisodeID &&
		input.Metadata.ShotID == job.ShotID && input.Metadata.DramaJobID == job.ID
}
