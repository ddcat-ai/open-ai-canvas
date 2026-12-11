package repository

import (
	"strings"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AgentRuntimeConfigs 列出全部已落库的执行 Agent 配置（按 key 升序）。
// 没有配置行的执行 Agent 不在这里出现——调用方据「没有这一行」报未配置。
func (r *Repository) AgentRuntimeConfigs() ([]model.AgentRuntimeConfig, error) {
	items := []model.AgentRuntimeConfig{}
	if err := r.db.Order("agent_key asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// AgentRuntimeConfig 取单个执行 Agent 的配置。
// 没有配置时返回 gorm.ErrRecordNotFound：读取侧据此报「未配置」，不造默认配置。
func (r *Repository) AgentRuntimeConfig(agentKey string) (*model.AgentRuntimeConfig, error) {
	var item model.AgentRuntimeConfig
	if err := r.db.First(&item, "agent_key = ?", strings.TrimSpace(agentKey)).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// SaveAgentRuntimeConfig 写入（存在则覆盖）单个执行 Agent 的配置。
// 覆盖语义：管理台保存的是该执行 Agent 配置的完整快照。
func (r *Repository) SaveAgentRuntimeConfig(config *model.AgentRuntimeConfig) error {
	if config == nil || strings.TrimSpace(config.AgentKey) == "" {
		return gorm.ErrInvalidData
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "agent_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"enabled", "channel_id", "default_model_key", "allowed_model_keys", "updated_by", "updated_at",
		}),
	}).Create(config).Error
}
