package repository

import (
	"database/sql"
	"errors"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrDatabaseBackupConflict = errors.New("database backup state changed")

func (r *Repository) BackupSQLDB() (*sql.DB, error) { return r.db.DB() }

func (r *Repository) SaveDatabaseBackupSetting(next *model.SystemSetting, expected string, exists bool) error {
	if !exists {
		result := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(next)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDatabaseBackupConflict
		}
		return nil
	}
	result := r.db.Model(&model.SystemSetting{}).Where("key = ? AND value_json = ?", next.Key, expected).
		Updates(map[string]any{"value_json": next.ValueJSON, "updated_by": next.UpdatedBy, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDatabaseBackupConflict
	}
	return nil
}

func (r *Repository) CreateDatabaseBackup(job *model.DatabaseBackup) (bool, error) {
	result := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(job)
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) DatabaseBackupSlotExists(slot string) (bool, error) {
	var count int64
	err := r.db.Model(&model.DatabaseBackup{}).Where("schedule_slot = ?", slot).Count(&count).Error
	return count > 0, err
}

func (r *Repository) DatabaseBackup(id string) (*model.DatabaseBackup, error) {
	var job model.DatabaseBackup
	if err := r.db.First(&job, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &job, nil
}

func (r *Repository) DatabaseBackups(limit int) ([]model.DatabaseBackup, error) {
	items := []model.DatabaseBackup{}
	err := r.db.Order("created_at desc, id desc").Limit(limit).Find(&items).Error
	return items, err
}

func (r *Repository) ClaimDatabaseBackup(owner, fingerprint string, now time.Time, ttl time.Duration) (*model.DatabaseBackup, error) {
	var job model.DatabaseBackup
	if fingerprint == "" {
		return nil, gorm.ErrRecordNotFound
	}
	if err := r.db.Where("status = ? AND key_fingerprint = ?", "queued", fingerprint).Order("created_at, id").First(&job).Error; err != nil {
		return nil, err
	}
	result := r.db.Model(&model.DatabaseBackup{}).Where("id = ? AND status = ?", job.ID, "queued").
		Updates(map[string]any{"status": "exporting", "lease_owner": owner, "lease_expires_at": now.Add(ttl), "started_at": now, "updated_at": now})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, ErrDatabaseBackupConflict
	}
	return r.DatabaseBackup(job.ID)
}

func (r *Repository) RenewDatabaseBackup(id, owner string, now time.Time, ttl time.Duration) (bool, error) {
	result := r.db.Model(&model.DatabaseBackup{}).Where("id = ? AND lease_owner = ? AND status IN ? AND lease_expires_at > ? AND cancel_requested = ?", id, owner, []string{"exporting", "uploading"}, now, false).
		Updates(map[string]any{"lease_expires_at": now.Add(ttl), "updated_at": now})
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) UpdateOwnedDatabaseBackup(id, owner string, values map[string]any) error {
	values["updated_at"] = time.Now().UTC()
	result := r.db.Model(&model.DatabaseBackup{}).Where("id = ? AND lease_owner = ? AND status IN ? AND lease_expires_at > ?", id, owner, []string{"exporting", "uploading"}, time.Now().UTC()).Updates(values)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDatabaseBackupConflict
	}
	return nil
}

func (r *Repository) CancelDatabaseBackup(id string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.DatabaseBackup{}).Where("id = ? AND status = ?", id, "queued").Updates(map[string]any{"status": "cancelled", "active_slot": nil, "cancel_requested": true, "finished_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		return tx.Model(&model.DatabaseBackup{}).Where("id = ? AND status IN ?", id, []string{"exporting", "uploading"}).Update("cancel_requested", true).Error
	})
}

func (r *Repository) FinishOwnedDatabaseBackup(id, owner, status, detail string) (*model.DatabaseBackup, error) {
	result := r.db.Model(&model.DatabaseBackup{}).Where("id = ? AND lease_owner = ? AND status IN ? AND lease_expires_at > ?", id, owner, []string{"exporting", "uploading"}, time.Now().UTC()).Updates(map[string]any{
		"status":      gorm.Expr("CASE WHEN cancel_requested = ? THEN ? ELSE ? END", true, "cancelled", status),
		"error":       gorm.Expr("CASE WHEN cancel_requested = ? THEN ? ELSE ? END", true, "备份已取消", detail),
		"active_slot": nil, "lease_owner": "", "lease_expires_at": nil, "finished_at": time.Now().UTC(), "updated_at": time.Now().UTC(),
	})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, ErrDatabaseBackupConflict
	}
	return r.DatabaseBackup(id)
}

func (r *Repository) RecoverExpiredDatabaseBackups(now time.Time) error {
	return r.db.Model(&model.DatabaseBackup{}).Where("status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)", []string{"exporting", "uploading"}, now).
		Updates(map[string]any{"status": "interrupted", "active_slot": nil, "finished_at": now, "error": "备份执行进程已退出或租约已失效", "lease_owner": "", "lease_expires_at": nil}).Error
}

func (r *Repository) DatabaseBackupRetentionCandidates() ([]model.DatabaseBackup, error) {
	items := []model.DatabaseBackup{}
	err := r.db.Where("status IN ? AND (local_available = ? OR remote_available = ?)", []string{"succeeded", "failed", "cancelled", "interrupted"}, true, true).
		Order("created_at desc, id desc").Find(&items).Error
	return items, err
}

func (r *Repository) UpdateDatabaseBackupRetention(id string, values map[string]any) error {
	return r.db.Model(&model.DatabaseBackup{}).Where("id = ? AND active_slot IS NULL", id).Updates(values).Error
}

func (r *Repository) DatabaseBackupUploadCleanupCandidates() ([]model.DatabaseBackup, error) {
	items := []model.DatabaseBackup{}
	err := r.db.Where("status IN ? AND remote_available = ? AND object_key <> '' AND storage_location_id <> '' AND updated_at <= ?", []string{"failed", "cancelled", "interrupted"}, false, time.Now().UTC().Add(-5*time.Minute)).Order("updated_at").Limit(1).Find(&items).Error
	return items, err
}

func (r *Repository) DatabaseBackupArtifactRecoveryCandidates(owner string) ([]model.DatabaseBackup, error) {
	items := []model.DatabaseBackup{}
	err := r.db.Where("status IN ? AND local_owner = ? AND artifact_reconciled = ? AND filename <> ''", []string{"succeeded", "failed", "cancelled", "interrupted"}, owner, false).Order("created_at").Limit(20).Find(&items).Error
	return items, err
}
