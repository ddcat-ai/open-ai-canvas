package repository

import (
	"strings"
	"yingce/backend/internal/model"
)

type CanvasDirectoryEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (r *Repository) AgentCanvasDirectory(userID, search string, offset, limit int) ([]CanvasDirectoryEntry, int64, error) {
	query := r.db.Model(&model.CanvasProject{}).Where("user_id = ?", userID)
	if search != "" {
		query = query.Where("lower(title) LIKE ?", "%"+strings.ToLower(search)+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []CanvasDirectoryEntry{}
	err := query.Select("id", "title").Order("updated_at desc, id asc").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, total, err
}

// CanvasProjectMetadataForUser reads only fields needed to validate a cached
// canvas representation, avoiding the large JSON body when the caller's ETag
// is still current.
func (r *Repository) CanvasProjectMetadataForUser(userID string, id string) (*model.CanvasProject, error) {
	var project model.CanvasProject
	if err := r.db.Select("id", "user_id", "project_id", "title", "revision", "created_at", "updated_at").
		First(&project, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &project, nil
}
