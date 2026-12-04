package repository

import (
	"time"

	"yingce/backend/internal/model"
)

// RestoreDramaSegmentJob runs in the same transaction as the original task's recovery.
func (r *Repository) RestoreDramaSegmentJob(job *model.DramaJob, revision int64) error {
	if job.Kind != model.DramaJobSegmentVideo || job.TaskID == "" || (job.Status != model.DramaJobFailed && job.Status != model.DramaJobRunning) {
		return ErrDramaJobChanged
	}
	latest := r.db.Model(&model.DramaJob{}).Select("id").Where("project_id = ? AND episode_id = ? AND shot_id = ? AND kind = ?", job.ProjectID, job.EpisodeID, job.ShotID, job.Kind).Order("created_at DESC, id DESC").Limit(1)
	now := time.Now()
	result := r.db.Model(&model.DramaJob{}).Where("id = ? AND id = (?) AND task_id = ? AND status = ? AND payload_json = ?", job.ID, latest, job.TaskID, job.Status, job.PayloadJSON).
		Updates(map[string]any{"status": model.DramaJobRunning, "error": "", "finished_at": nil, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDramaJobChanged
	}
	result = r.db.Model(&model.DramaSegment{}).Where("id = ? AND project_id = ? AND episode_id = ? AND revision = ? AND video_status IN ?", job.ShotID, job.ProjectID, job.EpisodeID, revision, []string{model.DramaMediaFailed, model.DramaMediaRunning}).
		Updates(map[string]any{"video_status": model.DramaMediaRunning, "video_error": "", "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDramaJobChanged
	}
	return nil
}

func (r *Repository) DramaVideoRecoveryTasks(userID, projectID string, ids []string) (map[string]*model.Task, error) {
	result := make(map[string]*model.Task)
	if len(ids) == 0 {
		return result, nil
	}
	var rows []model.Task
	if err := r.db.Where("id IN ? AND user_id = ? AND project_id = ? AND type = ?", ids, userID, projectID, "canvas_video").Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		result[rows[i].ID] = &rows[i]
	}
	return result, nil
}
