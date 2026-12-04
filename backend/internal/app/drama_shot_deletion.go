package app

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"log/slog"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func (s *Service) ScheduleDramaShotDeletion(userID, projectID, shotID string) (time.Time, error) {
	if _, _, err := s.dramaForUser(userID, projectID); err != nil {
		return time.Time{}, err
	}
	unlock, err := s.lockDramaSchedule(projectID)
	if err != nil {
		return time.Time{}, err
	}
	defer unlock()
	shot, err := s.repo.DramaShot(projectID, shotID)
	if err != nil {
		return time.Time{}, err
	}
	if shot.DeleteAfter != nil {
		return *shot.DeleteAfter, nil
	}
	jobs, err := s.repo.DramaJobsByStatus(projectID, model.DramaJobRunning)
	if err != nil {
		return time.Time{}, err
	}
	for _, job := range jobs {
		if job.EpisodeID == shot.EpisodeID && (job.Kind == model.DramaJobScript || job.Kind == model.DramaJobSegmentPrompt || job.Kind == model.DramaJobSegmentVideo) {
			if job.Kind == model.DramaJobScript {
				return time.Time{}, NewAppError(409, "本集正在重写分镜，请在完成后删除")
			}
			seg, err := s.repo.DramaSegment(projectID, job.ShotID)
			if err != nil {
				return time.Time{}, err
			}
			if seg.SegmentIndex == shot.SegmentIndex {
				return time.Time{}, NewAppError(409, "本段任务正在执行，请在完成后删除")
			}
		}
	}
	deadline := time.Now().UTC().Add(5 * time.Second)
	return deadline, s.repo.MarkDramaShotDeletion(*shot, deadline)
}

func (s *Service) UndoDramaShotDeletion(userID, projectID, shotID string) error {
	if _, _, err := s.dramaForUser(userID, projectID); err != nil {
		return err
	}
	ok, err := s.repo.UndoDramaShotDeletion(projectID, shotID, time.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		return NewAppError(409, "撤销时间已结束或镜头已恢复")
	}
	s.wakeDramaScheduler()
	return nil
}

func (s *Service) finishDramaShotDeletions(ctx context.Context) {
	shots, err := s.repo.DueDramaShotDeletions(time.Now().UTC())
	if err != nil {
		slog.Warn("load pending shot deletions", "error", err)
		return
	}
	for _, shot := range shots {
		unlock, acquired, err := s.coordinator.Acquire(ctx, "drama:"+shot.ProjectID, 1, dramaLeaseTTL)
		if err != nil || !acquired {
			continue
		}
		current, err := s.repo.DramaShot(shot.ProjectID, shot.ID)
		if err == nil && current.DeleteAfter != nil && !current.DeleteAfter.After(time.Now()) {
			err = s.repo.DeleteDramaShot(*current)
		}
		unlock()
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Warn("finish shot deletion", "shot", shot.ID, "error", err)
		}
	}
}

func (s *Service) InsertFirstDramaShot(userID, projectID, episodeID string) (model.DramaShot, error) {
	_, p, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return model.DramaShot{}, err
	}
	unlock, err := s.lockDramaSchedule(projectID)
	if err != nil {
		return model.DramaShot{}, err
	}
	defer unlock()
	ep, err := s.repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		return model.DramaShot{}, err
	}
	if ep.ShotCount != 0 || ep.Stage != model.DramaEpisodePrompts {
		return model.DramaShot{}, NewAppError(409, "只可在已清空的分集中新建首镜")
	}
	shot := model.DramaShot{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, CastIDsJSON: "[]", PropIDsJSON: "[]", Transition: production.TransitionCut, DurationMs: parseDramaSettings(p.SettingsJSON).Storyboard.ShotMs(0, "")}
	if err := s.repo.InsertDramaSegmentShot(shot); err != nil {
		return model.DramaShot{}, err
	}
	return shot, s.reopenDrama(p)
}
