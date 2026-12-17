package app

// Agent 运行时管理台（后端）：候选清单 + 逐个配置 + 可用性判定。
//
// 三层分工：
//
//	runtime 包   —— 候选清单（内置执行体 + 适配 CLI，含未接入候选）与 CLI 可用性探测；
//	repository   —— 配置读写（没有配置行 = 未配置，不造默认）；
//	app          —— 汇总清单、校验写入、组装对外视图。
//
// 本票只交付「清单 + 配置面」：既有 run 执行路径不动，运行期如何消费这份配置
// 由后续票承接（画布侧的执行 Agent 选项改由本配置驱动也不在本票）。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// AgentRuntimeStatus 是清单项的可用性状态闭集。每一项都有可读原因（见 Reason）。
type AgentRuntimeStatus string

const (
	// AgentRuntimeStatusAvailable 表示配置齐备、依赖满足，可以真正执行。
	AgentRuntimeStatusAvailable AgentRuntimeStatus = "available"
	// AgentRuntimeStatusCLIMissing 表示依赖的 CLI 没装（PATH 上找不到）。
	AgentRuntimeStatusCLIMissing AgentRuntimeStatus = "cli_missing"
	// AgentRuntimeStatusVersionUnsupported 表示 CLI 版本过低或版本探测不出结果。
	AgentRuntimeStatusVersionUnsupported AgentRuntimeStatus = "version_unsupported"
	// AgentRuntimeStatusNotIntegrated 表示该执行体只是候选：适配器尚未接入生产路径。
	AgentRuntimeStatusNotIntegrated AgentRuntimeStatus = "not_integrated"
	// AgentRuntimeStatusModelUnconfigured 表示没有绑定渠道或没有默认模型。
	AgentRuntimeStatusModelUnconfigured AgentRuntimeStatus = "model_unconfigured"
	// AgentRuntimeStatusDisabled 表示管理员停用了该执行 Agent。
	AgentRuntimeStatusDisabled AgentRuntimeStatus = "disabled"
)

// AgentRuntimeView 是管理台一行执行 Agent 的读模型。
type AgentRuntimeView struct {
	// Key 是执行 Agent 的标识（与候选清单同命名空间）。
	Key string `json:"key"`
	// DisplayName 是展示名。
	DisplayName string `json:"displayName"`
	// Type 是执行体类型：builtin（内置执行体）或 cli（适配 CLI）。
	Type string `json:"type"`
	// Integration 是接入状态：ready（已接入生产路径）或 pending（候选，尚未接入）。
	Integration string `json:"integration"`
	// AdapterKey 是 Node 侧适配器 key；内置执行体为空。
	AdapterKey string `json:"adapterKey,omitempty"`
	// Entry 是内置执行体的入口文件；CLI 型为空。
	Entry string `json:"entry,omitempty"`
	// CLICommand 是适配 CLI 依赖的命令；内置执行体为空。
	CLICommand string `json:"cliCommand,omitempty"`
	// MinVersion 是该 CLI 适配要求的最低版本。
	MinVersion string `json:"minVersion,omitempty"`
	// DetectedVersion 是本次探测到的 CLI 版本（探测不到时为空）。
	DetectedVersion string `json:"detectedVersion,omitempty"`
	// Description 是展示用说明。
	Description string `json:"description,omitempty"`
	// Configured 表示这一项是否已有落库配置（false = 未配置）。
	Configured bool `json:"configured"`
	// Enabled 是管理员配置的启用状态。
	Enabled bool `json:"enabled"`
	// ChannelID 是绑定的受管渠道；空 = 未绑定。
	ChannelID string `json:"channelId"`
	// ChannelName 是绑定渠道的展示名（渠道已删除时为空）。
	ChannelName string `json:"channelName,omitempty"`
	// DefaultModelKey 是默认模型 key；空 = 未配置。
	DefaultModelKey string `json:"defaultModelKey"`
	// AllowedModelKeys 是允许被选到的模型范围；空数组 = 不额外限制。
	AllowedModelKeys []string `json:"allowedModelKeys"`
	// Status 是可用性状态闭集。
	Status AgentRuntimeStatus `json:"status"`
	// Reason 是可读原因（管理台直接展示）。
	Reason string `json:"reason"`
	// UpdatedAt / UpdatedBy 是最后一次配置修改的时间与管理员。
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	UpdatedBy string     `json:"updatedBy,omitempty"`
}

// AgentRuntimeList 是管理台清单的读模型。
type AgentRuntimeList struct {
	Runtimes []AgentRuntimeView `json:"runtimes"`
}

// AgentRuntimeConfigRequest 是管理台写入单个执行 Agent 配置的请求体。
//
// 指针语义：nil = 本次不提交该字段（保持现值）；非 nil = 显式改写（含显式清空）。
type AgentRuntimeConfigRequest struct {
	Enabled          *bool     `json:"enabled,omitempty"`
	ChannelID        *string   `json:"channelId,omitempty"`
	DefaultModelKey  *string   `json:"defaultModelKey,omitempty"`
	AllowedModelKeys *[]string `json:"allowedModelKeys,omitempty"`
}

// agentRuntimeConfigState 是配置写入的「生效值」：本次提交与既有配置合并后的结果。
type agentRuntimeConfigState struct {
	Enabled          bool
	ChannelID        string
	DefaultModelKey  string
	AllowedModelKeys []string
}

// AdminAgentRuntimes 返回管理员可见的全部可选执行 Agent 清单：
// 候选清单（含尚未接入的候选）+ 落库配置 + 可用性判定。
//
// CLI 探测并行且各自有超时上限：探测失败不得让整个清单挂起。
func (s *Service) AdminAgentRuntimes(actor *model.User) (*AgentRuntimeList, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	descriptors := runtime.ListRuntimeDescriptors()
	configs, err := s.repo.AgentRuntimeConfigs()
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]model.AgentRuntimeConfig, len(configs))
	for _, config := range configs {
		byKey[config.AgentKey] = config
	}
	probes := runtime.ProbeRuntimeCLIs(context.Background(), descriptors, runtime.ProbeOptions{})
	views := make([]AgentRuntimeView, 0, len(descriptors))
	for _, descriptor := range descriptors {
		config, configured := byKey[descriptor.Key]
		view := s.agentRuntimeView(descriptor, &config, configured, probes[descriptor.Key])
		views = append(views, view)
	}
	return &AgentRuntimeList{Runtimes: views}, nil
}

// UpdateAgentRuntimeConfig 写入单个执行 Agent 的配置（启用状态 / 渠道 / 默认模型 /
// 允许模型范围），落库后即时生效。
//
// 校验失败给可读原因，不静默忽略：渠道必须存在、模型必须属于该渠道、
// 默认模型必须在允许模型集合内。
func (s *Service) UpdateAgentRuntimeConfig(actor *model.User, agentKey string, req AgentRuntimeConfigRequest) (*AgentRuntimeView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(agentKey)
	descriptor, ok := runtime.RuntimeDescriptorByKey(key)
	if !ok {
		return nil, NotFound(fmt.Sprintf("未知的执行 Agent %q", agentKey))
	}
	existing, err := s.agentRuntimeConfigOrZero(key)
	if err != nil {
		return nil, err
	}
	effective := agentRuntimeConfigState{
		Enabled:          existing.Enabled,
		ChannelID:        existing.ChannelID,
		DefaultModelKey:  existing.DefaultModelKey,
		AllowedModelKeys: append([]string{}, existing.AllowedModelKeys...),
	}
	if req.Enabled != nil {
		effective.Enabled = *req.Enabled
	}
	if req.ChannelID != nil {
		effective.ChannelID = strings.TrimSpace(*req.ChannelID)
	}
	if req.DefaultModelKey != nil {
		effective.DefaultModelKey = strings.TrimSpace(*req.DefaultModelKey)
	}
	if req.AllowedModelKeys != nil {
		effective.AllowedModelKeys = uniqueNonEmpty(*req.AllowedModelKeys)
	}
	if err := s.validateAgentRuntimeConfig(effective); err != nil {
		return nil, err
	}
	record := &model.AgentRuntimeConfig{
		AgentKey:         key,
		Enabled:          effective.Enabled,
		ChannelID:        effective.ChannelID,
		DefaultModelKey:  effective.DefaultModelKey,
		AllowedModelKeys: effective.AllowedModelKeys,
		UpdatedBy:        actor.ID,
	}
	if err := s.repo.SaveAgentRuntimeConfig(record); err != nil {
		return nil, err
	}
	stored, err := s.repo.AgentRuntimeConfig(key)
	if err != nil {
		return nil, err
	}
	probe := runtime.ProbeRuntimeCLI(context.Background(), descriptor, runtime.ProbeOptions{})
	view := s.agentRuntimeView(descriptor, stored, true, probe)
	return &view, nil
}

// agentRuntimeConfigOrZero 取既有配置；没有配置行时返回零值配置（未配置），
// 不由读取侧造默认配置。
func (s *Service) agentRuntimeConfigOrZero(agentKey string) (*model.AgentRuntimeConfig, error) {
	config, err := s.repo.AgentRuntimeConfig(agentKey)
	if err == nil {
		return config, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &model.AgentRuntimeConfig{AgentKey: agentKey}, nil
	}
	return nil, err
}

// validateAgentRuntimeConfig 校验配置写入的生效值。
// 校验失败给可读原因（渠道不存在 / 模型不属于该渠道 / 默认模型不在允许集合内），
// 不静默忽略任何一项。
func (s *Service) validateAgentRuntimeConfig(state agentRuntimeConfigState) error {
	channelID := strings.TrimSpace(state.ChannelID)
	defaultModel := strings.TrimSpace(state.DefaultModelKey)
	allowed := uniqueNonEmpty(state.AllowedModelKeys)
	if channelID == "" {
		if defaultModel != "" {
			return BadAuthRequest("未选择渠道时不能设置默认模型")
		}
		if len(allowed) > 0 {
			return BadAuthRequest("未选择渠道时不能设置允许模型范围")
		}
		return nil
	}
	channel, err := s.repo.AdminSystemChannel(channelID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return BadAuthRequest(fmt.Sprintf("渠道 %q 不存在", channelID))
		}
		return err
	}
	models, err := s.repo.ChannelModels(channelID, true)
	if err != nil {
		return err
	}
	// 同一渠道下模型 key 唯一（见 idx_channel_model_key_active）。
	enabledByKey := make(map[string]bool, len(models))
	for _, item := range models {
		enabledByKey[item.ModelKey] = item.Enabled
	}
	if defaultModel != "" {
		enabled, exists := enabledByKey[defaultModel]
		switch {
		case !exists:
			return BadAuthRequest(fmt.Sprintf("默认模型 %q 不属于渠道 %q", defaultModel, channel.Name))
		case !enabled:
			return BadAuthRequest(fmt.Sprintf("默认模型 %q 在渠道 %q 中已停用", defaultModel, channel.Name))
		}
	}
	for _, modelKey := range allowed {
		enabled, exists := enabledByKey[modelKey]
		switch {
		case !exists:
			return BadAuthRequest(fmt.Sprintf("允许模型 %q 不属于渠道 %q", modelKey, channel.Name))
		case !enabled:
			return BadAuthRequest(fmt.Sprintf("允许模型 %q 在渠道 %q 中已停用", modelKey, channel.Name))
		}
	}
	if defaultModel != "" && len(allowed) > 0 {
		contained := false
		for _, modelKey := range allowed {
			if modelKey == defaultModel {
				contained = true
				break
			}
		}
		if !contained {
			return BadAuthRequest(fmt.Sprintf("默认模型 %q 不在允许模型范围内（当前允许：%s）", defaultModel, strings.Join(allowed, "、")))
		}
	}
	return nil
}

// agentRuntimeView 汇总单项执行 Agent 的读模型（候选描述 + 配置 + 探测结果）。
func (s *Service) agentRuntimeView(descriptor runtime.RuntimeDescriptor, config *model.AgentRuntimeConfig, configured bool, probe runtime.CLIAvailability) AgentRuntimeView {
	view := AgentRuntimeView{
		Key:              descriptor.Key,
		DisplayName:      descriptor.DisplayName,
		Type:             string(descriptor.Type),
		Integration:      string(descriptor.Integration),
		AdapterKey:       descriptor.AdapterKey,
		Entry:            descriptor.Entry,
		CLICommand:       descriptor.CLICommand,
		MinVersion:       descriptor.MinVersion,
		DetectedVersion:  probe.Version,
		Description:      descriptor.Description,
		Configured:       configured,
		AllowedModelKeys: []string{},
	}
	if config != nil {
		view.Enabled = config.Enabled
		view.ChannelID = config.ChannelID
		view.DefaultModelKey = config.DefaultModelKey
		view.AllowedModelKeys = append(view.AllowedModelKeys, config.AllowedModelKeys...)
		view.UpdatedBy = config.UpdatedBy
		if !config.UpdatedAt.IsZero() {
			updatedAt := config.UpdatedAt
			view.UpdatedAt = &updatedAt
		}
		if config.ChannelID != "" {
			if channel, err := s.repo.AdminSystemChannel(config.ChannelID); err == nil {
				view.ChannelName = channel.Name
			}
		}
	}
	view.Status, view.Reason = agentRuntimeStatus(descriptor, view, probe)
	return view
}

// agentRuntimeStatus 判定清单项的可用性状态与可读原因。
//
// 「从未配置」与「配置后被停用」是两种状态：没有配置行 = 未配置（不是被停用）。
// 判定顺序（取第一个阻断项作为状态，全部阻断项汇总进原因）：
// 未配置 → 已停用 → CLI 未安装 → 版本不满足 → 适配器未接入 → 未配置渠道与模型 → 可用。
func agentRuntimeStatus(descriptor runtime.RuntimeDescriptor, view AgentRuntimeView, probe runtime.CLIAvailability) (AgentRuntimeStatus, string) {
	blockers := []string{}
	switch {
	case !view.Configured:
		blockers = append(blockers, "尚未配置（未启用、未绑定渠道与模型）")
	case !view.Enabled:
		blockers = append(blockers, "该执行 Agent 已停用")
	}
	if descriptor.Type == runtime.RuntimeTypeCLI && probe.Status != runtime.CLIAvailabilityAvailable {
		blockers = append(blockers, probe.Reason)
	}
	if descriptor.Integration == runtime.RuntimeIntegrationPending {
		blockers = append(blockers, "适配器尚未接入生产路径")
	}
	if view.Configured && (view.ChannelID == "" || view.DefaultModelKey == "") {
		blockers = append(blockers, "尚未配置渠道与默认模型")
	}
	if len(blockers) == 0 {
		return AgentRuntimeStatusAvailable, "配置齐备，可以执行"
	}
	status := AgentRuntimeStatusModelUnconfigured
	switch {
	case !view.Configured:
		status = AgentRuntimeStatusModelUnconfigured
	case !view.Enabled:
		status = AgentRuntimeStatusDisabled
	case descriptor.Type == runtime.RuntimeTypeCLI && probe.Status == runtime.CLIAvailabilityMissing:
		status = AgentRuntimeStatusCLIMissing
	case descriptor.Type == runtime.RuntimeTypeCLI && probe.Status != runtime.CLIAvailabilityAvailable:
		status = AgentRuntimeStatusVersionUnsupported
	case descriptor.Integration == runtime.RuntimeIntegrationPending:
		status = AgentRuntimeStatusNotIntegrated
	}
	return status, strings.Join(blockers, "；")
}
