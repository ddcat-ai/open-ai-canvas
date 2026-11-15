package repository

import "yingce/backend/internal/model"

// Only project identity is read, including archived history, for public task projection.
func (r *Repository) EcommerceProjectIDsForUser(userID string, ids []string) (map[string]bool, error) {
	result := make(map[string]bool)
	if len(ids) == 0 {
		return result, nil
	}
	var owned []string
	if err := r.db.Unscoped().Model(&model.EcommerceProject{}).Where("user_id = ? AND id IN ?", userID, ids).Pluck("id", &owned).Error; err != nil {
		return nil, err
	}
	for _, id := range owned {
		result[id] = true
	}
	return result, nil
}
