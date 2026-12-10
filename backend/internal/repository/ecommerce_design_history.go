package repository

import "yingce/backend/internal/model"

func (r *Repository) RecentEcommerceRecognitionTasks(userID string, limit int) ([]model.Task, error) {
	var tasks []model.Task
	err := r.db.Select("input_json", "result_json").Where("user_id = ? AND type = ? AND status = ?", userID, "canvas_text", model.TaskStatusSucceeded).
		Where("input_json LIKE ?", `%"stage":"package-recognition"%`).Order("created_at desc, id desc").Limit(limit).Find(&tasks).Error
	return tasks, err
}

func (r *Repository) RecentEcommerceDesignProjects(userID string, limit int) ([]model.EcommerceProject, error) {
	var projects []model.EcommerceProject
	err := r.db.Select("id", "draft_json", "plan_json").Where("user_id = ? AND plan_json <> ?", userID, "").Order("created_at desc, id desc").Limit(limit).Find(&projects).Error
	return projects, err
}
