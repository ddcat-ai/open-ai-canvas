// 组装交给 Agent 运行时的请求：工具清单、技能、画像、记忆、功能开关、权限与模型配置。
//
// 权限由服务端按画布归属计算后下发，运行时只能在这个范围内调用工具。

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"

	agentruntime "yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
)

// EnhancedPiRequestParams 增强的 Pi 请求参数
type EnhancedPiRequestParams struct {
	UserID       string
	RunID        string
	CanvasID     string
	Prompt       string
	SystemPrompt string
	ModelID      string
	RuntimeState *cloudAgentRuntime
	Canonical    *canonicalAgentRequest
	SessionJSONL string
}

// buildEnhancedPiRequest 构建增强的 Pi 请求（核心方法）
// marshalRawItems 逐项 marshal 成 []json.RawMessage：数组字段的每个元素各自成一段
// 原生 JSON，整体 marshal 会得到一个 []byte（与 []json.RawMessage 不兼容）。
func marshalRawItems(items []map[string]any) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		out = append(out, encoded)
	}
	return out, nil
}

func (s *Service) buildEnhancedPiRequest(ctx context.Context, params EnhancedPiRequestParams) (cloudAgentPiProcessRequest, error) {
	if err := s.RequireSkillAccess(params.UserID); err != nil {
		return cloudAgentPiProcessRequest{}, err
	}
	slog.Debug("agent building request", "canvas", params.CanvasID)

	tools := s.buildCompletePiTools(params.Canonical.Tools)
	enabledSkills := s.buildSkillManifests(params.RuntimeState.Skills)
	slog.Debug("agent enabled skills", "count", len(enabledSkills))
	profile := s.buildProfileConfig(params.RuntimeState.Profile)
	features := s.buildFeaturesConfig(params.RuntimeState)

	// 7. 构建压缩策略
	contextBudget := s.cloudAgentContextBudgetForRequest(params.RuntimeState.Request)
	compaction := s.buildCompactionStrategy(params.UserID, params.CanvasID, contextBudget)

	// 8. 构建权限配置
	permissions := s.buildPermissionsConfig(params.UserID, params.RuntimeState.Request)

	// 9. 解析任务级执行配置（REQ-08）。缺省（RunConfig 为 nil）时三项全留空，由注册表
	// 走默认实现，行为与今天完全一致；配置非法直接返回错误，绝不静默回退到默认实现。
	// 解析只经注册表完成，这里不按 runtime 名字分支（D-16）。
	//
	// 四项的接线深度：
	//   - Runtime   → ProcessRequest.Runtime（Go 侧选入口文件），完整接线
	//   - Agent     → ProcessRequest.Adapter（Node 侧选 adapter 注册表），完整接线
	//   - Model     → buildModelConfig 的 modelOverride 参数（覆盖 params.ModelID），完整接线
	//   - Workspace → 校验通过后写进请求的 workspace 字段供 Node 侧可见；真正按 workspace
	//     隔离进程工作目录需要改 runtime 的 run-directory 机制（每次 run 新建临时目录），
	//     留后续票
	runtimeName, agentName, modelOverride, workspaceName := "", "", "", ""
	if requested := params.RuntimeState.Request.RunConfig; requested != nil {
		resolved, err := s.ResolveRunConfig(*requested)
		if err != nil {
			return cloudAgentPiProcessRequest{}, err
		}
		// 解析结果以操作台的路由判定为准（console.Route）：注册表解析 runtime、
		// adapter / model 归一化与工作空间白名单校验都在那一层，宿主不再自己解析一遍。
		// ResolveRunConfig 仍负责团队成员校验——它判的是成员清单，不是路由。
		route, err := s.agentConsoleFacade().Route(resolved)
		if err != nil {
			return cloudAgentPiProcessRequest{}, err
		}
		runtimeName, agentName, modelOverride, workspaceName = route.Runtime, route.Adapter, route.Model, route.Workspace
	}

	// 选 DSH 执行体时装配它的运行期事实（非敏感）。事实齐备才拉起：DSH 的模型流量
	// 与工具通道都靠这些事实落到影策的治理面上，缺项时响亮失败，不静默用默认值。
	// 其它执行形态不带这份事实，请求与子进程环境与今天逐字不变。
	var dshFacts *agentruntime.DSHRuntimeFacts
	if runtimeName == agentruntime.DSHRuntimeKey {
		facts, err := buildDshRuntimeFacts(params)
		if err != nil {
			return cloudAgentPiProcessRequest{}, err
		}
		dshFacts = facts
	}

	// 10. 组装完整请求
	// 七个 Node 原生载荷字段用 json.RawMessage 承载（Go 侧从不解析其内容，只原样转发）：
	// 既满足「协议边界不用 untyped map」的架构门禁，又让 Node 侧收到的 JSON 逐字节不变。
	// 值都是本包构造的 map/slice，marshal 失败只可能是内部构造错误，按错误返回不静默吞掉。
	enabledSkillsJSON, err := marshalRawItems(enabledSkills)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}
	featuresJSON, err := json.Marshal(features)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}

	// 11. 装配上下文（policy 层 ContextAssembler）：任务级 Model 覆盖在装配器里生效，
	// 装配失败直接报错，不把缺技能 / 缺工具 / 缺模型的空上下文发给 runtime。
	assembled, err := s.cloudAgentAssemblePiContext(ctx, params, modelOverride, profileJSON, featuresJSON, tools)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}

	// 12. 构建模型配置（模型标识来自装配结果，覆盖已由装配器应用）
	modelConfig := s.buildModelConfig(assembled.Model, params.RuntimeState, "")

	toolsJSON, err := marshalRawItems(tools)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}
	compactionJSON, err := json.Marshal(compaction)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}
	permissionsJSON, err := json.Marshal(permissions)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}
	modelConfigJSON, err := json.Marshal(modelConfig)
	if err != nil {
		return cloudAgentPiProcessRequest{}, err
	}

	request := cloudAgentPiProcessRequest{
		// 运行时实现标识：留空即默认 pi
		Runtime: runtimeName,
		// 任务级 Agent（Node 侧 adapter 注册表的 key）与工作空间标识
		Adapter:   agentName,
		Workspace: workspaceName,

		// DSH 执行形态的运行期事实（非敏感）；非 DSH 形态为 nil。
		DSH: dshFacts,

		// 会话信息：只传数据库里的快照。会话文件与工作目录由运行时在自己的
		// 临时目录里创建，独立容器里没有服务端的数据目录。
		SessionJSONL: params.SessionJSONL,

		// 标识信息
		SessionID: params.RunID,
		UserID:    params.UserID,
		CanvasID:  params.CanvasID,
		RunID:     params.RunID,

		// 对话内容（来自 policy 层装配结果）
		Prompt:       assembled.Prompt,
		SystemPrompt: assembled.SystemPrompt,

		// 核心增强：完整的上下文传递
		EnabledSkills: enabledSkillsJSON,
		Profile:       profileJSON,
		Features:      featuresJSON,

		// 配置
		Tools:       toolsJSON,
		Compaction:  compactionJSON,
		Permissions: permissionsJSON,
		Model:       modelConfigJSON,
	}

	slog.Debug("agent request built", "canvas", params.CanvasID)
	return request, nil
}

// buildCompletePiTools 返回本轮授权的平台工具（与 Go 业务执行器同一份定义）。
func (s *Service) buildCompletePiTools(canonicalTools []map[string]interface{}) []map[string]any {
	return piToolDefinitions(canonicalTools)
}

// buildProfileConfig 构建 Profile 配置
func (s *Service) buildProfileConfig(profile cloudAgentProfileSnapshot) map[string]any {
	layers := make([]map[string]any, 0, len(profile.Layers))
	for i, layer := range profile.Layers {
		layers = append(layers, map[string]any{
			"scope":    layer.Scope,
			"content":  layer.Content,
			"priority": i,
			"hash":     hashContentSHA256(layer.Content),
		})
	}

	return map[string]any{
		"revision": profile.Revision,
		"hash":     profile.Hash,
		"layers":   layers,
		"enabled":  true,
	}
}

// buildFeaturesConfig projects real tool contracts; it grants no capabilities.
func (s *Service) buildFeaturesConfig(state *cloudAgentRuntime) map[string]any {
	approvalTools := []string{}
	for _, name := range cloudAgentRegistry().Names() {
		if cloudAgentToolAllowed(state.Request, name) && agenttool.Of(name).ApprovalRequired(state.Request.PermissionMode) {
			approvalTools = append(approvalTools, name)
		}
	}
	return map[string]any{
		"planningEnabled": true, "formsEnabled": true,
		"approvalRequired": approvalTools,
	}
}

// buildPermissionsConfig is a projection of the run's server-derived authority.
// Ownership alone never enables tools excluded by read_only or context scope.
func (s *Service) buildPermissionsConfig(userID string, req CloudAgentRequest) map[string]any {
	allowed := false
	if req.CanvasID != "" && len(req.ContextScope) > 0 {
		_, err := s.repo.CanvasProjectForUser(userID, req.CanvasID)
		allowed = err == nil
	}
	writable := allowed && req.PermissionMode != "read_only"
	budget := s.cloudAgentContextBudgetForRequest(req)
	return map[string]any{
		"canReadCanvas": allowed, "canWriteCanvas": writable,
		"canCreateNodes": writable, "canMoveNodes": writable, "canManageRelations": writable,
		"canDeleteNodes": false, "canDuplicateNodes": false,
		"canInviteUsers": false, "canExportCanvas": false,
		"maxTokenBudget": budget.InputBudgetTokens, "maxSteps": cloudAgentStepLimit(req),
	}
}

// buildModelConfig 构建模型配置。
//
// modelOverride 来自任务级配置 RunConfig.Model：非空时覆盖 modelID（任务级指定优先于
// 请求里的既有模型字段）；为空则行为与今天完全一致。
func (s *Service) buildModelConfig(modelID string, state *cloudAgentRuntime, modelOverride string) map[string]any {
	if override := strings.TrimSpace(modelOverride); override != "" {
		modelID = override
	}
	budget := s.cloudAgentContextBudgetForRequest(state.Request)
	return map[string]any{
		"id":            modelID,
		"name":          modelID,
		"reasoning":     cloudAgentReasoningEnabled(state.Policy.ReasoningMode),
		"input":         cloudAgentModelInputKinds(state.Request),
		"contextWindow": budget.ContextWindowTokens,
		"maxTokens":     budget.MaxOutputTokens,
		"provider":      state.Request.ChannelID,
		"switchable":    true,
		"temperature":   0.7,
		"topP":          0.9,
	}
}

func cloudAgentModelInputKinds(req CloudAgentRequest) []string {
	if req.VisionEnabled {
		return []string{"text", "image"}
	}
	return []string{"text"}
}

// buildDshRuntimeFacts 装配 DSH 执行形态的运行期事实：系统渠道 ID、模型 SKU、后端
// origin、MCP 桥坐标与本次 run 的身份。全部是非敏感事实——密钥不在这里，API Key
// 只经进程环境注入本次 run，不进请求 JSON（D-19）。
//
// 缺任一项时响亮失败并点名缺哪一项：DSH 的模型流量（系统渠道代理）与工具通道
// （MCP 声明与执行桥）都靠这些事实落到影策的治理面上，缺了就必须停，不能用默认值顶。
func buildDshRuntimeFacts(params EnhancedPiRequestParams) (*agentruntime.DSHRuntimeFacts, error) {
	request := params.RuntimeState.Request
	facts := &agentruntime.DSHRuntimeFacts{
		BackendOrigin:   cloudAgentBackendOrigin(),
		SystemChannelID: strings.TrimSpace(request.ChannelID),
		SystemModelID:   strings.TrimSpace(request.ChannelModelKey),
		MCPBridgeCmd:    cloudAgentMCPBridgeCommand(),
		// 执行桥参数：身份由入口固定（YINGCE_MCP_USER_ID / YINGCE_MCP_RUN_ID），
		// 参数里不得含 --declare——MCP 客户端拉起的桥实例不能自己声明待执行调用。
		MCPBridgeArgs: "",
		UserID:        strings.TrimSpace(params.UserID),
		RunID:         strings.TrimSpace(params.RunID),
	}
	missing := make([]string, 0, 6)
	if facts.BackendOrigin == "" {
		missing = append(missing, "YINGCE_BACKEND_ORIGIN")
	}
	if facts.SystemChannelID == "" {
		missing = append(missing, "YINGCE_SYSTEM_CHANNEL_ID")
	}
	if facts.SystemModelID == "" {
		missing = append(missing, "YINGCE_SYSTEM_MODEL_ID")
	}
	if facts.MCPBridgeCmd == "" {
		missing = append(missing, "YINGCE_MCP_BRIDGE_CMD")
	}
	if facts.UserID == "" {
		missing = append(missing, "YINGCE_MCP_USER_ID")
	}
	if facts.RunID == "" {
		missing = append(missing, "YINGCE_MCP_RUN_ID")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("DSH 执行形态缺少运行期事实：%s", strings.Join(missing, "、"))
	}
	return facts, nil
}

// cloudAgentBackendOrigin 解析影策后端 origin：显式环境变量优先；缺省按本进程的
// 监听地址推出回环 origin——DSH 子进程与后端同机时它就是可达地址。
func cloudAgentBackendOrigin() string {
	if origin := strings.TrimSpace(os.Getenv("YINGCE_BACKEND_ORIGIN")); origin != "" {
		return strings.TrimRight(origin, "/")
	}
	address := strings.TrimSpace(os.Getenv("CANVAS_BACKEND_ADDR"))
	if address == "" {
		address = ":8080"
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// cloudAgentMCPBridgeCommand 定位 MCP 执行桥可执行文件：与本服务可执行文件同目录
// （镜像里是 /usr/local/bin/{yingce-backend,mcp-stdio}）。定位不到就返回空，由调用方
// 响亮失败——不能让 DSH 在没有执行桥的情况下静默跑起来。
func cloudAgentMCPBridgeCommand() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(executable), "mcp-stdio")
}
