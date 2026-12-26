package repository

import (
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func (r *Repository) UserAgentLessons(userID, status string, limit int) ([]model.AgentLesson, error) {
	query := r.db.Model(&model.AgentLesson{}).Where("author_user_id = ?", strings.TrimSpace(userID))
	if trimmed := strings.TrimSpace(status); trimmed != "" {
		query = query.Where("status = ?", trimmed)
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var lessons []model.AgentLesson
	err := query.Order("updated_at DESC").Limit(limit).Find(&lessons).Error
	return lessons, err
}

// UserAgentLessonsPage 按 id 游标升序翻页读取用户全部条目，不受单页 500 条上限截断。
func (r *Repository) UserAgentLessonsPage(userID, afterID string, limit int) ([]model.AgentLesson, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	query := r.db.Model(&model.AgentLesson{}).Where("author_user_id = ?", strings.TrimSpace(userID))
	if strings.TrimSpace(afterID) != "" {
		query = query.Where("id > ?", strings.TrimSpace(afterID))
	}
	var lessons []model.AgentLesson
	err := query.Order("id ASC").Limit(limit).Find(&lessons).Error
	return lessons, err
}

func (r *Repository) AgentLessonForUser(userID, id string) (*model.AgentLesson, error) {
	var lesson model.AgentLesson
	query := r.db.Where("id = ?", strings.TrimSpace(id))
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		query = query.Where("author_user_id = ?", trimmed)
	}
	if err := query.First(&lesson).Error; err != nil {
		return nil, err
	}
	return &lesson, nil
}

const cloudAgentLessonScanMax = 500

func (r *Repository) ApprovedAgentLessons(userID string, limit int) ([]model.AgentLesson, error) {
	if limit <= 0 || limit > cloudAgentLessonScanMax {
		limit = cloudAgentLessonScanMax
	}
	var lessons []model.AgentLesson
	err := r.db.Where("author_user_id = ? AND status = ?", strings.TrimSpace(userID), model.AgentLessonStatusApproved).
		Order("hits DESC, updated_at DESC").Limit(limit).Find(&lessons).Error
	return lessons, err
}

func (r *Repository) CountAgentLessonsByAuthor(userID, status string) (int64, error) {
	query := r.db.Model(&model.AgentLesson{}).Where("author_user_id = ?", strings.TrimSpace(userID))
	if trimmed := strings.TrimSpace(status); trimmed != "" {
		query = query.Where("status = ?", trimmed)
	}
	var count int64
	err := query.Count(&count).Error
	return count, err
}

func (r *Repository) ExpirePendingAgentLessons(userID string, createdBefore, updatedAt time.Time, limit int) (int64, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	query := r.db.Model(&model.AgentLesson{}).Select("id").
		Where("status = ? AND created_at <= ?", model.AgentLessonStatusPending, createdBefore)
	if userID = strings.TrimSpace(userID); userID != "" {
		query = query.Where("author_user_id = ?", userID)
	}
	var ids []string
	if err := query.Order("created_at ASC").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	update := r.db.Model(&model.AgentLesson{}).
		Where("id IN ? AND status = ?", ids, model.AgentLessonStatusPending).
		Updates(map[string]any{"status": model.AgentLessonStatusExpired, "updated_at": updatedAt})
	return update.RowsAffected, update.Error
}

func (r *Repository) AdminAgentLessons(status, userID, keyword string, limit int) ([]model.AgentLesson, error) {
	query := r.db.Model(&model.AgentLesson{})
	if trimmed := strings.TrimSpace(status); trimmed != "" {
		query = query.Where("status = ?", trimmed)
	}
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		query = query.Where("author_user_id = ?", trimmed)
	}
	if trimmed := strings.TrimSpace(keyword); trimmed != "" {
		like := "%" + trimmed + "%"
		query = query.Where(
			"topic LIKE ? OR situation LIKE ? OR lesson LIKE ? OR author_user_id LIKE ? OR author_user_id IN (SELECT id FROM users WHERE username LIKE ? OR display_name LIKE ?)",
			like, like, like, like, like, like,
		)
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var lessons []model.AgentLesson
	err := query.Order("updated_at DESC").Limit(limit).Find(&lessons).Error
	return lessons, err
}

func (r *Repository) SetAgentLessonStatus(userID, id, status string) error {
	query := r.db.Model(&model.AgentLesson{}).Where("id = ?", strings.TrimSpace(id))
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		query = query.Where("author_user_id = ?", trimmed)
	}
	result := query.Update("status", status)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) DeleteAgentLesson(userID, id string) error {
	query := r.db.Where("id = ?", strings.TrimSpace(id))
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		query = query.Where("author_user_id = ?", trimmed)
	}
	result := query.Delete(&model.AgentLesson{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// DeleteAgentLessonByID removes a lesson regardless of author for admin moderation.
func (r *Repository) DeleteAgentLessonByID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return gorm.ErrRecordNotFound
	}
	result := r.db.Where("id = ?", id).Delete(&model.AgentLesson{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) SaveAgentLesson(lesson *model.AgentLesson) error {
	return r.db.Save(lesson).Error
}

func (r *Repository) BumpAgentLessonHits(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	query := r.db.Model(&model.AgentLesson{}).Where("id IN ?", ids)
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		query = query.Where("author_user_id = ?", trimmed)
	}
	return query.UpdateColumn("hits", gorm.Expr("hits + 1")).Error
}

func (r *Repository) BumpAgentLessonInjected(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if strings.TrimSpace(userID) == "" {
		return gorm.ErrRecordNotFound
	}
	return r.db.Model(&model.AgentLesson{}).
		Where("author_user_id = ? AND id IN ? AND status = ?", strings.TrimSpace(userID), ids, model.AgentLessonStatusApproved).
		UpdateColumn("injected", gorm.Expr("injected + 1")).Error
}

func (r *Repository) AgentMemorySetting(userID string) (*model.AgentMemorySetting, error) {
	var setting model.AgentMemorySetting
	err := r.db.Where("user_id = ?", strings.TrimSpace(userID)).First(&setting).Error
	if err != nil {
		return nil, err
	}
	return &setting, nil
}

func (r *Repository) SaveAgentMemorySetting(setting *model.AgentMemorySetting) error {
	return r.db.Save(setting).Error
}

func (r *Repository) ScheduledAgentMemorySettings(limit int) ([]model.AgentMemorySetting, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.AgentMemorySetting
	err := r.db.Where("compact_interval IN ?", []string{
		model.AgentMemoryCompactIntervalDaily,
		model.AgentMemoryCompactIntervalWeekly,
		model.AgentMemoryCompactIntervalMonthly,
	}).Order("last_compact_at IS NULL DESC, last_compact_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}
