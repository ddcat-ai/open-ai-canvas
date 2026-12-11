package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"yingce/backend/internal/agent/dramagon"
	"yingce/backend/internal/platform"
)

// agentWorkspaceDirectory 是工作空间白名单根在数据目录下的固定子目录：工作空间只在
// 这里分配，宿主其它路径都不是候选（照 run-directories 的隔离先例：目录由服务自己
// 掌握，不接受调用方给的任意宿主路径）。
const agentWorkspaceDirectory = "agent-workspaces"

// CloudAgentRunConfig 是 run 创建请求里的任务级配置（对应 dramagon.RunConfig）。
// 字段全部可选；缺省时 ResolveRunConfig 返回零值配置，行为与今天完全一致。
type CloudAgentRunConfig struct {
	Runtime   string `json:"runtime,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	// Team 是团队模式的成员清单（票 01-13）。缺省为空即今天的单会话链路；
	// 非空时由宿主编排：每个成员独立执行，成员之间只经 mailbox 协作。
	Team []CloudAgentTeamMember `json:"team,omitempty"`
}

// CloudAgentTeamMember 是一个团队成员的任务级配置：形状沿用 DSH 的 agents 列表
// （每个成员一条 id / role / adapter / model / workspace）。字段全是标识与名字，
// 不携带任何指向其它成员的可调用引用（D-05）。
type CloudAgentTeamMember struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Adapter   string `json:"adapter"`
	Model     string `json:"model"`
	Workspace string `json:"workspace,omitempty"`
}

// agentWorkspaceRoots 返回允许分配工作空间的根目录列表。没有数据目录就没有白名单：
// 调用方拿不到任何根，workspace 非空即被拒绝（fail-closed，不退化成任意宿主路径）。
func (s *Service) agentWorkspaceRoots() []string {
	dataDir := strings.TrimSpace(s.dataDir)
	if dataDir == "" {
		return nil
	}
	return []string{filepath.Join(dataDir, agentWorkspaceDirectory)}
}

// ResolveRunConfig 把请求里的配置解析成 dramagon.RunConfig：
//   - 配置全空 → 返回零值 RunConfig（IsZero=true），不触碰任何既有默认链路
//   - runtime 非空 → 校验它能被注册表解析（未知即报错，不静默回退）
//   - workspace 非空 → 校验在白名单根下
//   - team 非空 → 校验成员清单（角色闭集、ID 唯一、至少一个 manager 与一个 worker）
//
// 校验本身在 dramagon.RunConfig.Validate 里完成（runtime 经注册表解析、workspace 经
// 白名单根解析），本方法不按 runtime 名字分支；失败一律返回零值配置，让调用方无法
// 拿着半份配置继续走默认链路。团队配置与四项同属任务级配置：建 run 之前必须一起过
// 校验，非法团队不得静默退化成单会话。
func (s *Service) ResolveRunConfig(input CloudAgentRunConfig) (dramagon.RunConfig, error) {
	config := dramagon.RunConfig{
		Runtime:   input.Runtime,
		Agent:     input.Agent,
		Model:     input.Model,
		Workspace: input.Workspace,
	}
	if err := config.Validate(s.agentWorkspaceRoots()); err != nil {
		return dramagon.RunConfig{}, err
	}
	if _, err := s.ResolveTeamMembers(input); err != nil {
		return dramagon.RunConfig{}, err
	}
	// 校验通过后落成规范化值：注册表按 trim 后的名字解析，空白不该带进配置。
	return dramagon.RunConfig{
		Runtime:   strings.TrimSpace(config.Runtime),
		Agent:     strings.TrimSpace(config.Agent),
		Model:     strings.TrimSpace(config.Model),
		Workspace: strings.TrimSpace(config.Workspace),
	}, nil
}

// cloudAgentTeamMaxMembers 返回生效的成员数上限：系统设置里的团队成员上限，缺省 8。
// 上限是后端配置（管理台可调），前端不写死成员数上限。
func (s *Service) cloudAgentTeamMaxMembers() int {
	if s == nil || s.repo == nil {
		return platform.DefaultRuntimeAgentTeamMembers
	}
	policy, err := s.RuntimePolicy()
	if err != nil || policy.Task.AgentTeamMaxMembers <= 0 {
		return platform.DefaultRuntimeAgentTeamMembers
	}
	return policy.Task.AgentTeamMaxMembers
}

// ResolveTeamMembers 校验并归一化任务级团队配置，返回 dramagon.Member 列表。
// 缺省（未配置团队）返回 nil：调用方据此走今天的单会话链路，零语义变化。
func (s *Service) ResolveTeamMembers(input CloudAgentRunConfig) ([]dramagon.Member, error) {
	if len(input.Team) == 0 {
		return nil, nil
	}
	limit := s.cloudAgentTeamMaxMembers()
	if len(input.Team) > limit {
		return nil, fmt.Errorf("团队成员最多 %d 个，当前 %d 个", limit, len(input.Team))
	}
	members := make([]dramagon.Member, 0, len(input.Team))
	seen := make(map[string]bool, len(input.Team))
	managers, workers := 0, 0
	for _, raw := range input.Team {
		id := strings.TrimSpace(raw.ID)
		if err := validateCloudAgentID(id, "团队成员 ID", 80); err != nil {
			return nil, err
		}
		if seen[id] {
			return nil, fmt.Errorf("团队成员 ID 重复：%s", id)
		}
		seen[id] = true
		role := strings.TrimSpace(raw.Role)
		switch dramagon.Role(role) {
		case dramagon.RoleManager:
			managers++
		case dramagon.RoleWorker:
			workers++
		case dramagon.RolePeer:
		default:
			return nil, fmt.Errorf("团队成员 %s 的角色 %q 无效（manager / worker / peer）", id, raw.Role)
		}
		adapter := strings.TrimSpace(raw.Adapter)
		if err := validateCloudAgentID(adapter, "团队成员 adapter", 80); err != nil {
			return nil, err
		}
		model := strings.TrimSpace(raw.Model)
		if err := validateCloudAgentID(model, "团队成员模型", 160); err != nil {
			return nil, err
		}
		// 成员工作空间与任务级 workspace 走同一套白名单：只接受白名单根下的相对名字。
		workspace := strings.TrimSpace(raw.Workspace)
		if err := (dramagon.RunConfig{Workspace: workspace}).Validate(s.agentWorkspaceRoots()); err != nil {
			return nil, fmt.Errorf("团队成员 %s 的工作空间无效：%w", id, err)
		}
		members = append(members, dramagon.Member{ID: id, Role: dramagon.Role(role), Adapter: adapter, Model: model, Workspace: workspace})
	}
	if managers == 0 || workers == 0 {
		return nil, errors.New("团队配置需要至少一个 manager 与一个 worker")
	}
	return members, nil
}
