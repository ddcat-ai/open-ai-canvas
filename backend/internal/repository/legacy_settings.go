package repository

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// CreateSystemSettingIfMissing never overwrites a policy saved concurrently by an administrator.
func (r *Repository) CreateSystemSettingIfMissing(setting *model.SystemSetting, event *model.AdminAuditEvent) (bool, error) {
	created := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(setting)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		if event != nil {
			if err := New(tx).AppendAdminAudit(event); err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	return created && err == nil, err
}
