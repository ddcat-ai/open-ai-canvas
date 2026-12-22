package repository

import (
	"time"

	"gorm.io/gorm/clause"

	"yingce/backend/internal/model"
)

func (r *Repository) UserZenoBinding(userID string) (*model.UserZenoBinding, error) {
	var binding model.UserZenoBinding
	if err := r.db.Where("user_id = ?", userID).First(&binding).Error; err != nil {
		return nil, err
	}
	return &binding, nil
}

func (r *Repository) UserZenoBindingByZenoUserID(zenoUserID int64) (*model.UserZenoBinding, error) {
	var binding model.UserZenoBinding
	if err := r.db.Where("zeno_user_id = ?", zenoUserID).First(&binding).Error; err != nil {
		return nil, err
	}
	return &binding, nil
}

func (r *Repository) UpsertUserZenoBinding(binding *model.UserZenoBinding) error {
	now := time.Now()
	if binding.CreatedAt.IsZero() {
		binding.CreatedAt = now
	}
	binding.UpdatedAt = now
	if binding.LastSyncedAt.IsZero() {
		binding.LastSyncedAt = now
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"zeno_user_id",
			"zeno_email",
			"zeno_username",
			"encrypted_keys_json",
			"last_synced_at",
			"updated_at",
		}),
	}).Create(binding).Error
}

func (r *Repository) DeleteUserZenoBinding(userID string) error {
	return r.db.Where("user_id = ?", userID).Delete(&model.UserZenoBinding{}).Error
}
