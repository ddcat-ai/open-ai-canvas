package repository

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *Repository) ListDramaSettingsPresets(userID string) ([]model.DramaSettingsPreset, error) {
	var presets []model.DramaSettingsPreset
	err := r.db.Where("user_id = ?", userID).Order("updated_at DESC, id DESC").Find(&presets).Error
	return presets, err
}

func (r *Repository) CreateDramaSettingsPreset(preset *model.DramaSettingsPreset) error {
	return r.dramaSettingsPresetWriteError(r.db.Create(preset).Error)
}

func (r *Repository) RenameDramaSettingsPreset(userID, id, name string) (model.DramaSettingsPreset, error) {
	var preset model.DramaSettingsPreset
	result := r.db.Model(&preset).Clauses(clause.Returning{}).Where("user_id = ? AND id = ?", userID, id).Update("name", name)
	if result.Error == nil && result.RowsAffected == 0 {
		return preset, gorm.ErrRecordNotFound
	}
	return preset, r.dramaSettingsPresetWriteError(result.Error)
}

func (r *Repository) dramaSettingsPresetWriteError(err error) error {
	if translator, ok := r.db.Dialector.(gorm.ErrorTranslator); ok && err != nil {
		return translator.Translate(err)
	}
	return err
}

func (r *Repository) DeleteDramaSettingsPreset(userID, id string) error {
	result := r.db.Delete(&model.DramaSettingsPreset{}, "user_id = ? AND id = ?", userID, id)
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}
