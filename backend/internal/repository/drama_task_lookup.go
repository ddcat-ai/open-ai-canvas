package repository

import (
	"time"
	"yingce/backend/internal/model"
)

// Failed tasks can also have a live manual provider query lease.
func (r *Repository) QueueDramaTaskLookup(task *model.Task, stage, originalID string) error {
	now := time.Now()
	result := r.db.Model(&model.Task{}).Where("id = ? AND user_id = ? AND project_id = ? AND status = ? AND COALESCE(poll_stage, '') = ? AND COALESCE(provider_request_id, '') = ? AND COALESCE(media_recovery_json, '') = '' AND (lease_expires_at IS NULL OR lease_expires_at <= ?)", task.ID, task.UserID, task.ProjectID, model.TaskStatusFailed, task.PollStage, task.ProviderRequestID, now).Updates(map[string]any{"status": model.TaskStatusQueued, "provider_request_id": originalID, "stage": "等待查询原视频任务", "poll_stage": stage, "completed_at": nil, "next_poll_at": nil, "error": "", "lease_owner": "", "lease_expires_at": nil, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

func (r *Repository) AdvanceDramaTaskLookup(task *model.Task, stage string) error {
	result := taskLeaseWriter(r.db.Model(&model.Task{}), task.LeaseOwner).Where("id = ? AND status = ? AND poll_stage = ?", task.ID, model.TaskStatusRunning, task.PollStage).Update("poll_stage", stage)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	task.PollStage = stage
	return nil
}
