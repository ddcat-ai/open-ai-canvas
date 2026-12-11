package app

// run 的两件事，同一个入口：任务级模型归一 + 执行 Agent 配置绑定。
//
// 1. 任务级模型归一
//
//    runConfig.Model 是任务级模型覆盖。它的形态有两种：裸模型键（"glm-5"）与
//    前端选项的编码形态（"渠道::模型"）。运行时按**裸模型键**匹配模型标识——Pi 的
//    /model 会拿 modelId 与运行配置比对，不一致直接 422。所以编码形态必须在这里
//    归一，否则「在面板里选一个任务级模型」会让整轮 run 失败。
//
//    归一之后还要绑定到本轮运行的渠道：任务级模型决定这次真的用哪个模型，
//    运行配置的渠道模型键必须跟着它走，否则运行时用的模型与校验期望的模型不是同一个。
//
// 2. 执行 Agent 配置绑定
//
//    run 点名了某个执行 Agent 且它**已有配置行**时，渠道与模型由配置决定：渠道取
//    配置里的渠道；模型必须在配置的允许范围内，请求没带模型就用配置的默认模型。
//    越界一律拒绝并给可读原因，不静默改写。
//
//    「没有配置行」= 该执行 Agent 未配置：不绑定，其余行为与今天逐字一致。
//    「配置了但没绑渠道/默认模型」是阻断项：管理员显式配置过的执行体不允许退回到
//    「前端随便传」的链路——那正是配置形同虚设的形态。
//
//    没点名任何执行体的 run 走默认执行体链路：默认执行体没有配置行或仍启用时与今天一致；
//    被显式停用则自动回落——按候选清单的确定性顺序取第一个「已接入 + 已启用 + 绑定齐备」
//    的执行体，渠道与模型仍由它的配置决定（与点名 run 同一条绑定路径，见
//    firstUsableAgentRuntime）；连可用的执行体都没有才拒绝。否则「停用默认执行体」
//    对默认不点名的面板等于把整个 Agent 打死，而挂件投影在同一配置下判定入口可见。

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// cloudAgentChannelModelSeparator 是前端渠道模型选项值的分隔符（渠道::模型）。
const cloudAgentChannelModelSeparator = "::"

// agentRuntimeKeyForRun 从任务级执行配置解析出「本次点名了哪个执行 Agent」。
// 返回空串表示没点名任何执行体（走默认链路）。
//
// 解析顺序：`runConfig.Agent` 优先（适配 CLI 型，值是 Node 侧 adapter key，按候选清单的
// AdapterKey 反查执行 Agent 的 key），其次 `runConfig.Runtime`（内置执行体）。
func agentRuntimeKeyForRun(runConfig *CloudAgentRunConfig) string {
	if runConfig == nil {
		return ""
	}
	agent := strings.TrimSpace(runConfig.Agent)
	if agent != "" {
		for _, descriptor := range runtime.ListRuntimeDescriptors() {
			if descriptor.AdapterKey != "" && descriptor.AdapterKey == agent {
				return descriptor.Key
			}
		}
		// adapter key 不在候选清单里：没有配置行可查，按「没点名已知执行体」处理。
		return ""
	}
	return strings.TrimSpace(runConfig.Runtime)
}

// agentRuntimeDisplayName 取执行 Agent 的展示名（候选清单里的 displayName）；查不到时
// 退回 key，不让报错文案出现裸标识串。
func agentRuntimeDisplayName(key string) string {
	if descriptor, ok := runtime.RuntimeDescriptorByKey(key); ok {
		return descriptor.DisplayName
	}
	return key
}

// cloudAgentTaskModel 是任务级模型覆盖的归一结果。
type cloudAgentTaskModel struct {
	// Model 是归一后的裸模型键；空 = 本轮没有任务级模型覆盖。
	Model string
	// Channel 是任务级模型自带的渠道（编码形态才有）；空 = 未指定渠道。
	Channel string
}

// parseCloudAgentTaskModel 归一任务级模型覆盖。
//
// 编码形态（"渠道::模型"）拆成渠道与模型；裸模型键只带模型。两种形态都接受：
// 前端选项值天然是编码形态，任务级配置契约（CloudAgentRunConfig.Model）写的是裸模型键。
func parseCloudAgentTaskModel(runConfig *CloudAgentRunConfig) cloudAgentTaskModel {
	if runConfig == nil {
		return cloudAgentTaskModel{}
	}
	raw := strings.TrimSpace(runConfig.Model)
	if raw == "" {
		return cloudAgentTaskModel{}
	}
	channel, model, found := strings.Cut(raw, cloudAgentChannelModelSeparator)
	if !found {
		return cloudAgentTaskModel{Model: raw}
	}
	return cloudAgentTaskModel{Model: strings.TrimSpace(model), Channel: strings.TrimSpace(channel)}
}

// writeCloudAgentTaskModel 把归一后的任务级模型写回请求。
//
// 写回的是**副本**：调用方持有的 RunConfig 指针不该被这次绑定改写。
func writeCloudAgentTaskModel(req *CloudAgentRequest, model string) {
	if req.RunConfig == nil || model == "" {
		return
	}
	copied := *req.RunConfig
	copied.Model = model
	req.RunConfig = &copied
}

// agentRuntimeConfigForRun 取本次点名到的执行 Agent 的配置。
// configured=false 表示该执行 Agent 没有配置行（未配置）：读取侧不造默认配置。
func (s *Service) agentRuntimeConfigForRun(runConfig *CloudAgentRunConfig) (key string, config *model.AgentRuntimeConfig, configured bool, err error) {
	key = agentRuntimeKeyForRun(runConfig)
	if key == "" {
		return "", nil, false, nil
	}
	stored, err := s.repo.AgentRuntimeConfig(key)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return key, nil, false, nil
		}
		return "", nil, false, err
	}
	return key, stored, true, nil
}

// applyAgentRuntimeBinding 归一任务级模型并按执行 Agent 的落库配置绑定渠道与模型。
//
// 判定顺序（取第一个阻断项即拒绝，理由都带可读原因）：
// 任务级模型与逻辑模型互斥 → 执行 Agent 已停用（没点名时看默认执行体）→ 未绑定渠道与默认模型 →
// 任务级模型不属于生效渠道 → 模型不在允许范围 → 模型不属于生效渠道或已停用。
//
// 写入请求：渠道、渠道模型键、模型标识与任务级模型覆盖一起落成同一个值，
// run 落库的就是这次真正用的模型；下游按渠道模型目录取上下文预算与计费口径时
// 看到的也是同一个值。写入是请求与配置的纯函数，同一请求重放得到同一绑定。
func (s *Service) applyAgentRuntimeBinding(req *CloudAgentRequest) error {
	task := parseCloudAgentTaskModel(req.RunConfig)
	if task.Model != "" && strings.TrimSpace(req.LogicalModelID) != "" {
		return BadAuthRequest("任务级模型与逻辑模型不能同时指定")
	}
	key, config, configured, err := s.agentRuntimeConfigForRun(req.RunConfig)
	if err != nil {
		return err
	}
	if !configured {
		// 没点名执行体 = 走默认执行体链路。默认执行体没有配置行或仍启用时与今天一致；
		// 被显式停用则自动回落到其余可用的执行体（确定性顺序取第一个能跑的，渠道与模型
		// 由它的配置决定），连可用的都没有才拒绝——否则「停用默认执行体」对默认不点名的
		// 面板等于把整个 Agent 打死，而挂件投影在同一配置下判定入口可见。
		if key == "" && s.defaultAgentRuntimeDisabled() {
			configs, err := s.repo.AgentRuntimeConfigs()
			if err != nil {
				return err
			}
			fallbackKey, fallbackConfig, usable := firstUsableAgentRuntime(configs)
			if !usable {
				return BadAuthRequest(fmt.Sprintf("默认执行 Agent %s 已被管理员停用，且没有其他可用的执行体", agentRuntimeDisplayName(runtime.DefaultRuntime())))
			}
			return s.bindConfiguredAgentRuntime(req, task, fallbackKey, fallbackConfig)
		}
		return s.applyCloudAgentTaskModelOnly(req, task)
	}
	return s.bindConfiguredAgentRuntime(req, task, key, config)
}

// bindConfiguredAgentRuntime 是「执行体已有配置行」时的唯一绑定动作：渠道与默认模型取
// 配置，模型来源优先级为任务级模型 > 请求里的渠道模型键 > 配置默认模型，越界一律拒绝并
// 给可读原因。点名 run 与自动回落共用这一条路径，回落不发明新语义。
func (s *Service) bindConfiguredAgentRuntime(req *CloudAgentRequest, task cloudAgentTaskModel, key string, config *model.AgentRuntimeConfig) error {
	display := agentRuntimeDisplayName(key)
	if !config.Enabled {
		return BadAuthRequest(fmt.Sprintf("执行 Agent %s 已被管理员停用", display))
	}
	channelID := strings.TrimSpace(config.ChannelID)
	defaultModel := strings.TrimSpace(config.DefaultModelKey)
	if channelID == "" || defaultModel == "" {
		return BadAuthRequest(fmt.Sprintf("执行 Agent %s 尚未绑定渠道与默认模型，无法执行", display))
	}
	if strings.TrimSpace(req.LogicalModelID) != "" {
		return BadAuthRequest(fmt.Sprintf("执行 Agent %s 已绑定受管渠道，不接受逻辑模型", display))
	}
	// 模型来源优先级：任务级模型 > 请求里的渠道模型键 > 配置里的默认模型。
	// 请求里的主模型来自别的渠道时不采用——配置的渠道优先，改用配置的默认模型。
	resolved := defaultModel
	switch {
	case task.Model != "":
		if task.Channel != "" && task.Channel != channelID {
			return BadAuthRequest(fmt.Sprintf("模型 %s 属于渠道 %s，而执行 Agent %s 绑定的是渠道 %s", task.Model, task.Channel, display, channelID))
		}
		resolved = task.Model
	case strings.TrimSpace(req.ChannelModelKey) != "":
		requested := strings.TrimSpace(req.ChannelModelKey)
		requestedChannel := strings.TrimSpace(req.ChannelID)
		if requestedChannel == "" || requestedChannel == channelID {
			resolved = requested
		}
	}
	allowed := uniqueNonEmpty(config.AllowedModelKeys)
	if len(allowed) > 0 && !containsAgentRuntimeModel(allowed, resolved) {
		return BadAuthRequest(fmt.Sprintf("模型 %s 不在执行 Agent %s 的允许范围内（当前允许：%s）", resolved, display, strings.Join(allowed, "、")))
	}
	// 模型必须属于绑定渠道且处于启用状态：与配置写入时的校验同一份真相
	// （repo.ChannelModelByKey 只查 enabled=true 的行）。
	if _, err := s.repo.ChannelModelByKey(channelID, resolved); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return BadAuthRequest(fmt.Sprintf("模型 %s 不属于渠道 %s 或已停用", resolved, channelID))
		}
		return err
	}
	req.ChannelID = channelID
	req.ChannelModelKey = resolved
	req.Model = resolved
	req.LogicalModelID = ""
	writeCloudAgentTaskModel(req, resolved)
	return nil
}

// applyCloudAgentTaskModelOnly 是「执行 Agent 未配置」时的唯一动作：归一任务级模型。
//
// 该执行 Agent 没有配置行 → 不绑定渠道与模型范围，其余行为与今天逐字一致。
// 只把任务级模型落到请求的渠道模型键上，并要求它属于本轮运行的渠道：
// 跨渠道的模型今天会被运行时的模型标识校验拒掉，这里给可读原因。
func (s *Service) applyCloudAgentTaskModelOnly(req *CloudAgentRequest, task cloudAgentTaskModel) error {
	if task.Model == "" {
		return nil
	}
	channelID := strings.TrimSpace(req.ChannelID)
	if task.Channel != "" && channelID != "" && task.Channel != channelID {
		return BadAuthRequest(fmt.Sprintf("任务级模型 %s 属于渠道 %s，本轮运行使用渠道 %s", task.Model, task.Channel, channelID))
	}
	if channelID != "" {
		if _, err := s.repo.ChannelModelByKey(channelID, task.Model); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return BadAuthRequest(fmt.Sprintf("任务级模型 %s 不属于本轮运行的渠道 %s 或已停用", task.Model, channelID))
			}
			return err
		}
	}
	req.ChannelModelKey = task.Model
	req.Model = task.Model
	writeCloudAgentTaskModel(req, task.Model)
	return nil
}

// containsAgentRuntimeModel 判断模型 key 是否在允许集合内。
func containsAgentRuntimeModel(allowed []string, model string) bool {
	for _, item := range allowed {
		if item == model {
			return true
		}
	}
	return false
}
