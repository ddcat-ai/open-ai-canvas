// 用户分组与分组渠道绑定的持久化。分组本身和渠道绑定必须在同一事务内写入，
// 避免出现“分组已限制渠道但绑定尚未落库”的窗口把用户的模型目录清空。
package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// ErrUserGroupInUse 表示分组仍有用户，不能删除。
var ErrUserGroupInUse = errors.New("user group in use")

func (r *Repository) UserGroups() ([]model.UserGroup, error) {
	var groups []model.UserGroup
	err := r.db.Order("sort_order asc").Order("created_at asc").Order("id asc").Find(&groups).Error
	return groups, err
}

func (r *Repository) UserGroup(id string) (*model.UserGroup, error) {
	var group model.UserGroup
	if err := r.db.First(&group, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

func (r *Repository) UserGroupByCode(code string) (*model.UserGroup, error) {
	var group model.UserGroup
	if err := r.db.First(&group, "code = ?", code).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

func (r *Repository) UserGroupChannels() ([]model.UserGroupChannel, error) {
	var rows []model.UserGroupChannel
	err := r.db.Order("group_id asc").Order("channel_id asc").Find(&rows).Error
	return rows, err
}

// SaveUserGroupWithChannels 创建或更新分组，并整体替换其渠道绑定。
func (r *Repository) SaveUserGroupWithChannels(group *model.UserGroup, channelIDs []string, create, preservePromotion bool) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		group.UpdatedAt = now
		if create {
			group.CreatedAt = now
			if err := tx.Create(group).Error; err != nil {
				return err
			}
		} else {
			update := tx.Model(group).Select("*").Omit("CreatedAt")
			if preservePromotion {
				update = update.Omit("CreatedAt", "FreeImagePromotionJSON")
			}
			result := update.Updates(group)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		if err := tx.Where("group_id = ?", group.ID).Delete(&model.UserGroupChannel{}).Error; err != nil {
			return err
		}
		if len(channelIDs) == 0 {
			return nil
		}
		rows := make([]model.UserGroupChannel, 0, len(channelIDs))
		for _, channelID := range channelIDs {
			rows = append(rows, model.UserGroupChannel{GroupID: group.ID, ChannelID: channelID, CreatedAt: now})
		}
		return tx.Create(&rows).Error
	})
}

// DeleteUserGroup 在同一事务内确认分组没有用户后删除分组和绑定；默认分组由 service 层禁止删除。
func (r *Repository) DeleteUserGroup(id string, code string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&model.UserGroup{}, "id = ?", id).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.User{}).Where("user_group = ?", code).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrUserGroupInUse
		}
		used, err := membershipReferencesGroup(tx, code)
		if err != nil {
			return err
		}
		if used {
			return ErrUserGroupInUse
		}
		if err := tx.Where("group_id = ?", id).Delete(&model.UserGroupChannel{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.UserGroup{}, "id = ?", id).Error
	})
}

func (r *Repository) CountGroupPromotionModels(logicalIDs, channelIDs []string) (int64, error) {
	var logicalCount, channelCount int64
	if len(logicalIDs) > 0 {
		err := r.db.Model(&model.LogicalModel{}).Where("id IN ? AND capability = ? AND archived_at IS NULL", logicalIDs, "image").Count(&logicalCount).Error
		if err != nil {
			return 0, err
		}
	}
	if len(channelIDs) > 0 {
		err := r.db.Model(&model.ChannelModel{}).
			Joins("JOIN model_channels ON model_channels.id = channel_models.channel_id AND model_channels.deleted_at IS NULL").
			Where("channel_models.id IN ? AND channel_models.capability = ? AND model_channels.scope = ?", channelIDs, "image", model.ChannelScopeSystem).
			Count(&channelCount).Error
		if err != nil {
			return 0, err
		}
	}
	return logicalCount + channelCount, nil
}

// UserGroupUserCounts 返回每个分组编码的用户数；空编码原样返回，由调用方归入默认分组。
func (r *Repository) UserGroupUserCounts() (map[string]int64, error) {
	var rows []struct {
		UserGroup string
		Count     int64
	}
	if err := r.db.Model(&model.User{}).Select("user_group, count(*) as count").Group("user_group").Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]int64, len(rows))
	for _, row := range rows {
		result[row.UserGroup] += row.Count
	}
	return result, nil
}
