package repository

import (
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Prevent background updates from overwriting concurrent administrator edits.
func (r *Repository) CompareAndSwapEcommerceSkill(key, previous, next string) (bool, error) {
	if previous == "" {
		result := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.SystemSetting{Key: key, ValueJSON: next})
		return result.RowsAffected == 1, result.Error
	}
	result := r.db.Model(&model.SystemSetting{}).Where("key = ? AND value_json = ?", key, previous).Update("value_json", next)
	return result.RowsAffected == 1, result.Error
}
