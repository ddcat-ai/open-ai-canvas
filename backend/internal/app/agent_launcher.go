package app

import (
	"errors"
	"log"
	"strings"

	"gorm.io/gorm"

	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// AgentLauncherAvailable 报告 Agent 入口（挂件 agent-launcher）当前是否可用。
//
// 它是执行体配置的投影，不是第二套开关：feature_availability 里没有「Agent」这一项，
// Agent 的运行期控制只有「Agent 运行时」页里每个执行体的启用配置。派生规则与 run 的准入
// 同一口径（见 cloud_agent_runtime_binding.go）：
//
//   - 默认执行体没有被显式停用 → 可用。未配置也算可用：未配置 = 走默认链路，与今天一致，
//     所以全新部署开箱就有 Agent；
//   - 默认执行体被显式停用时，只要还有一个已接入生产路径的执行体处于「已启用且绑定了
//     渠道与默认模型」→ 仍可用（点名它仍能跑）；
//   - 两者都不成立 = 管理员把能跑的执行体都关了 → Agent 入口收起。
//
// 只读落库配置，不探测 CLI：这个投影随 /features 每次进页面都会算，探测是管理台清单的事。
func (s *Service) AgentLauncherAvailable() bool {
	configs, err := s.repo.AgentRuntimeConfigs()
	if err != nil {
		// 读不到配置就不收起入口：投影失败只应退回「今天的行为」，不该让 Agent 凭空消失。
		log.Printf("agent launcher availability read failed: %v", err)
		return true
	}
	return agentLauncherAvailable(configs)
}

// agentLauncherAvailable 是投影本体（纯函数，判据可以直接覆盖各档配置）。
func agentLauncherAvailable(configs []model.AgentRuntimeConfig) bool {
	byKey := make(map[string]model.AgentRuntimeConfig, len(configs))
	for _, config := range configs {
		byKey[config.AgentKey] = config
	}
	if config, configured := byKey[runtime.DefaultRuntime()]; !configured || config.Enabled {
		return true
	}
	_, _, usable := firstUsableAgentRuntime(configs)
	return usable
}

// firstUsableAgentRuntime 按候选清单的确定性顺序（内置执行体在前、CLI 在后、组内按 key
// 升序，即 ListRuntimeDescriptors 的排序）找第一个「已接入生产路径 + 已启用 + 绑定渠道
// 与默认模型」的执行体。挂件投影与不点名 run 的自动回落共用这一个判定：管理员看管理台
// 清单（同一份候选顺序）就能预知入口为什么可见、回落会落在谁身上。
func firstUsableAgentRuntime(configs []model.AgentRuntimeConfig) (string, *model.AgentRuntimeConfig, bool) {
	byKey := make(map[string]model.AgentRuntimeConfig, len(configs))
	for _, config := range configs {
		byKey[config.AgentKey] = config
	}
	for _, descriptor := range runtime.ListRuntimeDescriptors() {
		if descriptor.Integration != runtime.RuntimeIntegrationReady {
			continue
		}
		if config, configured := byKey[descriptor.Key]; configured && runtimeConfigBound(&config) {
			return descriptor.Key, &config, true
		}
	}
	return "", nil, false
}

// runtimeConfigBound 报告一份执行体配置是否「已启用且绑定了渠道与默认模型」——
// 点名它的 run 能跑起来的最小条件（与 applyAgentRuntimeBinding 同一口径）。
func runtimeConfigBound(config *model.AgentRuntimeConfig) bool {
	return config.Enabled && strings.TrimSpace(config.ChannelID) != "" && strings.TrimSpace(config.DefaultModelKey) != ""
}

// defaultAgentRuntimeDisabled 判断默认执行体是否被管理员显式停用。
//
// 没有配置行不算停用（未配置 = 走默认链路，与今天一致）。读失败同样不算：这条判定只会
// 拦 run，读不到配置时放行并记日志，不让一次读失败拦掉今天能跑的 run。
func (s *Service) defaultAgentRuntimeDisabled() bool {
	stored, err := s.repo.AgentRuntimeConfig(runtime.DefaultRuntime())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false
	}
	if err != nil {
		log.Printf("default agent runtime config read failed: %v", err)
		return false
	}
	return !stored.Enabled
}
