package migrationguard

import (
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

type ActiveTaskGroup struct {
	LogicalModelID string
	Status         string
	Count          int64
}

type ActiveTasksError struct {
	Groups []ActiveTaskGroup
}

func (e *ActiveTasksError) Error() string {
	parts := make([]string, 0, len(e.Groups))
	for _, group := range e.Groups {
		parts = append(parts, fmt.Sprintf("%s/%s=%d", group.LogicalModelID, group.Status, group.Count))
	}
	return strings.Join(parts, ", ")
}

func (e *ActiveTasksError) Count() int64 {
	var total int64
	for _, group := range e.Groups {
		total += group.Count
	}
	return total
}

func MigrationAdmin(db *gorm.DB) (*model.User, error) {
	var actor model.User
	if err := db.Where("role = ?", model.UserRoleAdmin).Order("created_at asc").First(&actor).Error; err != nil {
		return nil, fmt.Errorf("需要现有管理员作为迁移审计主体：%w", err)
	}
	return &actor, nil
}

func EnsureNoActiveTasks(db *gorm.DB, logicalModelIDs []string) error {
	ids := make([]string, 0, len(logicalModelIDs))
	seen := make(map[string]bool, len(logicalModelIDs))
	for _, id := range logicalModelIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	var groups []ActiveTaskGroup
	if err := db.Model(&model.Task{}).
		Select("logical_model_id, status, count(*) AS count").
		Where("logical_model_id IN ? AND status IN ?", ids, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).
		Group("logical_model_id, status").
		Scan(&groups).Error; err != nil {
		return fmt.Errorf("检查待迁移模型的活跃任务失败：%w", err)
	}
	if len(groups) == 0 {
		return nil
	}
	return &ActiveTasksError{Groups: groups}
}

func DecodeLegacyModelIDs(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("解析旧模型 ID 列表失败：%w", err)
	}
	return ids, nil
}
