package model

import "time"

// AgentRuntimeConfig 是管理员为每个可选执行 Agent 落库的配置。
//
// 「没配置」与「配置成空」是两种状态：行不存在 = 未配置（清单如实报未配置，
// 读取侧不造默认配置）；行存在但字段为空 = 管理员明确清空。两者不由读取侧补默认值。
type AgentRuntimeConfig struct {
	// AgentKey 是执行 Agent 的标识，与 runtime 候选清单的 key 同一命名空间。
	AgentKey string `gorm:"primaryKey;size:64" json:"agentKey"`
	// Enabled 决定该执行 Agent 是否可被选用。
	Enabled bool `gorm:"not null;default:false" json:"enabled"`
	// ChannelID 是绑定的受管渠道；空 = 未绑定渠道。
	ChannelID string `gorm:"size:36;index" json:"channelId"`
	// DefaultModelKey 是该执行 Agent 的默认模型；必须是 ChannelID 下的模型 key，空 = 未配置。
	DefaultModelKey string `gorm:"size:120" json:"defaultModelKey"`
	// AllowedModelKeys 是允许被选到的模型范围；空数组 = 不额外限制（该渠道全部模型可选）。
	AllowedModelKeys []string `gorm:"serializer:json;type:text;not null;default:'[]'" json:"allowedModelKeys"`
	// UpdatedBy 是最后修改该配置的管理员 ID。
	UpdatedBy string    `gorm:"size:36" json:"updatedBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TableName 固定表名：候选执行 Agent 的配置表。
func (AgentRuntimeConfig) TableName() string { return "agent_runtime_configs" }
