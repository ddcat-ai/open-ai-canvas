package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

const dramaJobCancellationMessage = "排队已取消"

func (s *Service) CancelDramaJob(userID, projectID, jobID string) (DramaJobView, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaJobView{}, err
	}
	job, err := s.repo.DramaJob(project.ID, jobID)
	if err != nil {
		return DramaJobView{}, err
	}
	if job.Status == model.DramaJobCanceled {
		return dramaJobView(*job), nil
	}
	next := *job
	now := time.Now()
	next.Status, next.FinishedAt, next.Error = model.DramaJobCanceled, &now, ""
	cancelJob := func(repo *repository.Repository) error {
		if err := applyDramaJobCancellation(repo, job); err != nil {
			return err
		}
		return repo.BindDramaJobTask(&next, job.Status, job.TaskID)
	}
	switch {
	case job.Status == model.DramaJobQueued:
		err = s.repo.Transaction(cancelJob)
	case job.Status == model.DramaJobRunning && job.TaskID != "":
		recordDramaAttempt(&next, job.TaskID, string(model.TaskStatusCancelled), dramaJobCancellationMessage, 0)
		intent := model.TaskCancellationIntent{Source: model.TaskCancellationUserRequest, ActorID: userID, RequestedAt: now}
		_, err = s.taskLifecycle().cancelTaskWithCommit(userID, job.TaskID, intent, cancelJob)
	default:
		return DramaJobView{}, dramaJobNotCancelable()
	}
	if errors.Is(err, repository.ErrDramaJobChanged) || errors.Is(err, repository.ErrTaskStateConflict) {
		return DramaJobView{}, dramaJobNotCancelable()
	}
	if err != nil {
		return DramaJobView{}, err
	}
	s.wakeDramaScheduler()
	return dramaJobView(next), nil
}

func dramaJobNotCancelable() error {
	return &AppError{Status: 409, Code: 409, Reason: "drama_job_not_cancelable", Message: "作业已离开队列，请刷新后查看状态"}
}

func applyDramaJobCancellation(repo *repository.Repository, job *model.DramaJob) error {
	var payload dramaRevisionPayload
	switch job.Kind {
	case model.DramaJobSegmentPrompt, model.DramaJobSegmentVideo, model.DramaJobCastImage, model.DramaJobScript:
		if job.PayloadJSON != "" {
			if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
				return err
			}
		}
	}
	switch job.Kind {
	case model.DramaJobSegmentPrompt, model.DramaJobSegmentVideo:
		segment, err := repo.DramaSegment(job.ProjectID, job.ShotID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if job.PayloadJSON != "" && payload.Revision != segment.Revision {
			if job.Status != model.DramaJobQueued {
				return nil
			}
			payload.PreviousWork = nil
		}
		field, errorField, status := "prompt_status", "prompt_error", segment.PromptStatus
		if job.Kind == model.DramaJobSegmentVideo {
			field, errorField, status = "video_status", "video_error", segment.VideoStatus
		}
		if status == "" || mediaBusyStatus(status) {
			fields := map[string]any{field: model.DramaMediaSkipped, errorField: ""}
			if previous := payload.PreviousWork; previous != nil {
				if previous.Status != "" && !mediaBusyStatus(previous.Status) {
					fields[field], fields[errorField] = previous.Status, previous.Error
				}
				if previous.VideoModelJSON != nil {
					fields["video_model_json"] = *previous.VideoModelJSON
				}
			} else if job.Kind == model.DramaJobSegmentVideo && segment.VideoResourceID != "" {
				fields[field] = model.DramaMediaStale
			} else if job.Kind == model.DramaJobSegmentPrompt && strings.TrimSpace(firstNonEmpty(segment.VideoPromptOverride, segment.VideoPrompt)) != "" {
				fields[field], fields[errorField] = model.DramaPromptConflict, "已撤出撰写队列，请核对并保存已有提示词"
			}
			_, err = repo.UpdateDramaSegmentRevision(segment.ID, segment.Revision, fields)
		}
		return err
	case model.DramaJobCastImage:
		cast, err := repo.DramaCast(job.ProjectID, job.CastID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil || job.PayloadJSON != "" && payload.Revision != cast.Revision {
			return err
		}
		if cast.ImageStatus == "" || mediaBusyStatus(cast.ImageStatus) {
			_, err = repo.UpdateDramaCastRevision(cast.ID, cast.Revision, map[string]any{"image_status": model.DramaMediaSkipped})
		}
		return err
	case model.DramaJobScript:
		episode, err := repo.DramaEpisode(job.ProjectID, job.EpisodeID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil || episode.Stage != model.DramaEpisodeScript || job.PayloadJSON != "" && payload.Revision != episode.Revision {
			return err
		}
		_, err = repo.UpdateDramaEpisodeIfRevision(episode.ID, episode.Revision, map[string]any{"error": dramaJobCancellationMessage})
		return err
	case model.DramaJobBible, model.DramaJobPlan:
		status, err := repo.DramaProductionStatusForUpdate(job.ProjectID)
		if err != nil || status != model.DramaStatusRunning {
			return err
		}
		return repo.UpdateDramaProduction(job.ProjectID, map[string]any{"status": model.DramaStatusPaused, "pause_reason": ""})
	}
	return nil
}
