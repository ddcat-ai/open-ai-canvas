package repository

import (
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func (r *Repository) CreateBridgeArtifact(row *model.BridgeArtifact) error {
	return r.db.Create(row).Error
}

func (r *Repository) BridgeArtifactByID(id string) (*model.BridgeArtifact, error) {
	var row model.BridgeArtifact
	if err := r.db.First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repository) BridgeArtifactForUser(userID, id string) (*model.BridgeArtifact, error) {
	var row model.BridgeArtifact
	if err := r.db.First(&row, "id = ? AND user_id = ? AND status != ?", id, userID, "deleted").Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repository) BridgeArtifactsForUser(userID string, limit int) ([]model.BridgeArtifact, error) {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	var rows []model.BridgeArtifact
	err := r.db.Where("user_id = ? AND status != ?", userID, "deleted").
		Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *Repository) UpdateBridgeArtifactFields(id string, fields map[string]any) error {
	return r.db.Model(&model.BridgeArtifact{}).Where("id = ?", id).Updates(fields).Error
}

func (r *Repository) CreateBridgeSessionGrant(row *model.BridgeSessionGrant) error {
	return r.db.Create(row).Error
}

func (r *Repository) BridgeSessionGrantForUser(userID, id string) (*model.BridgeSessionGrant, error) {
	var row model.BridgeSessionGrant
	if err := r.db.First(&row, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repository) BridgeSessionGrantsForUser(userID string, limit int) ([]model.BridgeSessionGrant, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var rows []model.BridgeSessionGrant
	err := r.db.Where("user_id = ?", userID).
		Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *Repository) ActiveBridgeSessionGrantsForUser(userID string, now time.Time) ([]model.BridgeSessionGrant, error) {
	var rows []model.BridgeSessionGrant
	err := r.db.Where("user_id = ? AND revoked_at IS NULL AND expires_at > ? AND used_jobs < max_jobs", userID, now).
		Order("created_at DESC").Find(&rows).Error
	return rows, err
}

func (r *Repository) UpdateBridgeSessionGrantFields(id string, fields map[string]any) error {
	return r.db.Model(&model.BridgeSessionGrant{}).Where("id = ?", id).Updates(fields).Error
}

func (r *Repository) ConsumeBridgeSessionGrant(id string, now time.Time) (bool, error) {
	res := r.db.Model(&model.BridgeSessionGrant{}).
		Where("id = ? AND revoked_at IS NULL AND expires_at > ? AND used_jobs < max_jobs", id, now).
		Updates(map[string]any{
			"used_jobs":  gorm.Expr("used_jobs + 1"),
			"updated_at": now,
		})
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) CountActiveBridgeJobsForDevice(deviceID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.BridgeJob{}).
		Where("device_id = ? AND execution_phase IN ?", deviceID, []string{
			"offered", "prepared", "awaiting_local_elevation", "start_authorized", "starting", "submitted", "running",
		}).Count(&count).Error
	return count, err
}

func (r *Repository) QueuedBridgeJobsForDevice(deviceID string, limit int) ([]model.BridgeJob, error) {
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	var rows []model.BridgeJob
	err := r.db.Where("device_id = ? AND execution_phase = ?", deviceID, "queued").
		Order("created_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *Repository) QueuedBridgeDeviceIDs(limit int) ([]string, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var ids []string
	err := r.db.Model(&model.BridgeJob{}).
		Distinct("device_id").
		Where("execution_phase = ?", "queued").
		Limit(limit).Pluck("device_id", &ids).Error
	return ids, err
}
