package repository

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// EcommerceImageStates avoids fetching prompts, references and result bodies on every poll.
func (r *Repository) EcommerceImageStates(userID string, ids []string) (map[string]model.TaskStatus, error) {
	var rows []model.Task
	if err := r.db.Select("id", "status").Where("user_id = ? AND id IN ?", userID, ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, gorm.ErrRecordNotFound
	}
	states := make(map[string]model.TaskStatus, len(ids))
	for _, row := range rows {
		states[row.ID] = row.Status
	}
	return states, nil
}
