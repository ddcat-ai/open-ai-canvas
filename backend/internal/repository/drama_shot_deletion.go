package repository

import (
	"time"
	"yingce/backend/internal/model"
)

func (r *Repository) MarkDramaShotDeletion(shot model.DramaShot, deadline time.Time) error {
	return r.db.Model(&shot).Where("project_id = ? AND delete_after IS NULL", shot.ProjectID).Update("delete_after", deadline).Error
}

func (r *Repository) UndoDramaShotDeletion(projectID, shotID string, now time.Time) (bool, error) {
	result := r.db.Model(&model.DramaShot{}).Where("project_id = ? AND id = ? AND delete_after > ?", projectID, shotID, now).Update("delete_after", nil)
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) PendingDramaShotEpisodes(projectID string) (map[string]bool, error) {
	var ids []string
	err := r.db.Model(&model.DramaShot{}).Where("project_id = ? AND delete_after IS NOT NULL", projectID).Distinct().Pluck("episode_id", &ids).Error
	result := make(map[string]bool, len(ids))
	for _, id := range ids {
		result[id] = true
	}
	return result, err
}

func (r *Repository) DueDramaShotDeletions(now time.Time) ([]model.DramaShot, error) {
	var shots []model.DramaShot
	err := r.db.Where("delete_after <= ?", now).Order("delete_after").Limit(100).Find(&shots).Error
	return shots, err
}
