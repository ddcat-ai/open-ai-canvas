package repository

import (
	"fmt"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func (r *Repository) EnqueueResourceDeletionJob(job *model.ResourceDeletionJob) error {
	return r.db.Create(job).Error
}

func (r *Repository) ClaimNextResourceDeletionJob(owner string, leaseDuration time.Duration) (*model.ResourceDeletionJob, error) {
	const available = "(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND next_attempt_at <= ?"
	now := time.Now()
	job := &model.ResourceDeletionJob{}
	claimed, err := claimNextRow(r, job, func(job *model.ResourceDeletionJob) string { return job.ID }, now, available,
		[]any{model.ResourceDeletionStatusPending, model.ResourceDeletionStatusProcessing, now, now},
		"next_attempt_at asc, created_at asc",
		func(now time.Time) map[string]any {
			return map[string]any{
				"status":           model.ResourceDeletionStatusProcessing,
				"attempts":         gorm.Expr("attempts + ?", 1),
				"lease_owner":      owner,
				"lease_expires_at": now.Add(leaseDuration),
				"updated_at":       now,
			}
		})
	if err != nil {
		return nil, fmt.Errorf("领取资源删除作业失败：%w", err)
	}
	return claimed, nil
}

func (r *Repository) CompleteResourceDeletionJob(id string, owner string) error {
	return r.db.Where("id = ? AND lease_owner = ?", id, owner).Delete(&model.ResourceDeletionJob{}).Error
}

func (r *Repository) RetryResourceDeletionJob(id string, owner string, lastError string, nextAttemptAt time.Time) error {
	return r.db.Model(&model.ResourceDeletionJob{}).
		Where("id = ? AND lease_owner = ?", id, owner).
		Updates(map[string]any{
			"status":           model.ResourceDeletionStatusPending,
			"last_error":       lastError,
			"next_attempt_at":  nextAttemptAt,
			"lease_owner":      "",
			"lease_expires_at": nil,
			"updated_at":       time.Now(),
		}).Error
}
