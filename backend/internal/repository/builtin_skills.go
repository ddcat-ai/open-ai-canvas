package repository

import (
	"errors"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type BuiltinSkillOrigin struct {
	Owner  string
	Source int
}

func (r *Repository) RetireBuiltinSkillCatalog(key string, idsByOwner map[BuiltinSkillOrigin][]string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		marker := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.SystemSetting{Key: key, ValueJSON: "true", UpdatedBy: "yingce-system"})
		if marker.Error != nil || marker.RowsAffected == 0 {
			return marker.Error
		}
		for origin, ids := range idsByOwner {
			if err := tx.Model(&model.Skill{}).Where("id IN ? AND owner_id = ? AND source = ? AND source_type = 'builtin' AND status = ? AND admin_info_edited_at IS NULL AND admin_content_edited_at IS NULL", ids, origin.Owner, origin.Source, model.SkillStatusEnabled).UpdateColumn("status", model.SkillStatusRetired).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Repository) CreateSeedSkillWithPackage(skill *model.Skill, version *model.SkillVersion, files []model.SkillFile) (bool, error) {
	inserted := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(skill)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		var tombstones int64
		if err := tx.Model(&model.BuiltinSkillTombstone{}).Where("skill_id = ?", skill.ID).Count(&tombstones).Error; err != nil {
			return err
		}
		if tombstones != 0 {
			return tx.Delete(skill).Error
		}
		if err := tx.Create(version).Error; err != nil {
			return err
		}
		if err := tx.Create(&files).Error; err != nil {
			return err
		}
		inserted = true
		return nil
	})
	return inserted, err
}

func (r *Repository) UpdateCuratedSkillInfo(skill model.Skill) error {
	return r.db.Model(&model.Skill{}).Where("id = ? AND owner_id = ? AND source = ? AND source_type = 'github' AND admin_info_edited_at IS NULL", skill.ID, skill.OwnerID, skill.Source).
		Where("name <> ? OR description <> ? OR tag <> ?", skill.Name, skill.Description, skill.Tag).
		Updates(map[string]any{"name": skill.Name, "description": skill.Description, "tag": skill.Tag}).Error
}

func (r *Repository) BackfillBuiltinSkillShowcase(skill model.Skill) error {
	return r.db.Model(&model.Skill{}).
		Where("id = ? AND owner_id = ? AND source = ? AND source_type = ? AND admin_info_edited_at IS NULL", skill.ID, skill.OwnerID, skill.Source, skill.SourceType).
		Where("COALESCE(TRIM(showcase_media_json), '') IN ('', '[]', 'null')").
		UpdateColumn("showcase_media_json", skill.ShowcaseMediaJSON).Error
}

func (r *Repository) UpdateBuiltinSkill(skill *model.Skill, columns []string) error {
	return r.db.Model(&model.Skill{}).Where("id = ? AND owner_id = ? AND source = ? AND source_type = 'builtin'", skill.ID, skill.OwnerID, skill.Source).Select(columns).Updates(skill).Error
}

func (r *Repository) BuiltinSkillTombstoned(skillID string) (bool, error) {
	var count int64
	if err := r.db.Model(&model.BuiltinSkillTombstone{}).Where("skill_id = ?", skillID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Repository) DeleteBuiltinSkill(skillID string, actorID string) error {
	now := time.Now().UTC()
	return r.db.Transaction(func(tx *gorm.DB) error {
		var locked model.Skill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, "id = ?", skillID).Error; err != nil {
			return err
		}
		if err := tx.Delete(&model.SkillCurationAssignment{}, "skill_id = ?", skillID).Error; err != nil {
			return err
		}
		if err := tx.Delete(&model.SkillCurationRootAssignment{}, "skill_id = ?", skillID).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "skill_id"}}, DoUpdates: clause.AssignmentColumns([]string{"deleted_by", "deleted_at"})}).Create(&model.BuiltinSkillTombstone{SkillID: skillID, DeletedBy: actorID, DeletedAt: now}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&model.UserSkillState{}, "skill_id = ?", skillID).Error; err != nil {
			return err
		}
		var versions []model.SkillVersion
		if err := tx.Where("skill_id = ?", skillID).Find(&versions).Error; err != nil {
			return err
		}
		versionIDs := make([]string, 0, len(versions))
		for _, version := range versions {
			versionIDs = append(versionIDs, version.ID)
		}
		if len(versionIDs) > 0 {
			if err := tx.Delete(&model.SkillFile{}, "skill_version_id IN ?", versionIDs).Error; err != nil {
				return err
			}
		}
		if err := tx.Delete(&model.SkillVersion{}, "skill_id = ?", skillID).Error; err != nil {
			return err
		}
		result := tx.Delete(&model.Skill{}, "id = ?", skillID)
		if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return result.Error
		}
		return nil
	})
}
