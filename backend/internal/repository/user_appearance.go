package repository

import (
	"sort"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) UserAppearance(userID string) (model.UserAppearance, error) {
	var value model.UserAppearance
	err := r.db.Where("user_id = ?", userID).Limit(1).Find(&value).Error
	return value, err
}

func (r *Repository) PatchUserAppearance(userID string, fields map[string]any, resourceIDs []string) (model.UserAppearance, error) {
	var value model.UserAppearance
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockProfileUser(tx, userID); err != nil {
			return err
		}
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, "id = ? AND status = ?", userID, model.UserStatusActive).Error; err != nil {
			return err
		}
		// 与清理事务按相同顺序锁定资源，避免新引用刚保存就被删除。
		sort.Strings(resourceIDs)
		for _, id := range resourceIDs {
			var resource model.Resource
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&resource, "id = ? AND user_id = ? AND status = ?", id, userID, model.ResourceStatusReady).Error; err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.UserAppearance{UserID: userID}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.UserAppearance{}).Where("user_id = ?", userID).Updates(fields).Error; err != nil {
			return err
		}
		return tx.First(&value, "user_id = ?", userID).Error
	})
	return value, err
}
