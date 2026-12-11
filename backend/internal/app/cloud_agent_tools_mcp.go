package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	agenttool "yingce/backend/internal/agent/tool"
	mcpintegration "yingce/backend/internal/integrations/mcp"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentHandleMCPListTools(_ *repository.Repository, userID string, _ *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	var args struct {
		ConnectionID string `json:"connectionId"`
		ToolName     string `json:"toolName"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("MCP 服务不可用")
	}
	connections, err := svc.mcpDomain().AvailableTools(userID, args.ConnectionID, args.ToolName)
	return map[string]any{"connections": connections, "requiresApproval": true, "untrustedData": true}, err
}

func cloudAgentDecodeMCPCall(call cloudAgentCall) (mcpintegration.ToolCall, error) {
	var args mcpintegration.ToolCall
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return args, cloudAgentJSONArgumentError(err)
	}
	if args.ConnectionID == "" || args.ToolName == "" || args.Revision <= 0 {
		return args, BadAuthRequest("MCP 调用必须包含连接、版本和工具名")
	}
	return args, nil
}

func cloudAgentPreviewMCPCall(repo *repository.Repository, userID, _ string, call cloudAgentCall) (cloudAgentApprovalPreview, error) {
	args, err := cloudAgentDecodeMCPCall(call)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	connection, err := mcpintegration.AuthorizeCall(repo, userID, args)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	return cloudAgentApprovalPreview{
		Kind: "mcp", Title: "确认调用外部 MCP 工具",
		Description: fmt.Sprintf("将通过「%s」调用 %s；此操作可能读取或修改外部系统。", connection.Name, args.ToolName),
		Items:       []cloudAgentApprovalPreviewItem{{Operation: "mcp_call", Summary: connection.Name + " / " + args.ToolName, Details: []string{fmt.Sprintf("连接配置版本：%d", args.Revision), "仅本次操作获授权，具体参数见调用详情"}}},
	}, nil
}

func cloudAgentHandleMCPCall(_ *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	if !cloudAgentMCPCallApproved(state, call) {
		return nil, Forbidden("MCP 外部工具必须先取得本次调用的明确审批")
	}
	args, err := cloudAgentDecodeMCPCall(call)
	if err != nil {
		return nil, err
	}
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("MCP 服务不可用")
	}
	return svc.mcpDomain().Call(context.Background(), userID, state.RuntimeRunID, call.ID, args, func(run *model.CloudAgentExecution) error {
		// The caller's snapshot may predate cancellation or a new approval. Check
		// the locked durable checkpoint immediately before claiming external IO.
		current, err := cloudAgentDecode(run)
		if err != nil {
			return err
		}
		if (run.Status != "running" && run.Status != "queued") ||
			!cloudAgentMCPCallApproved(&current, call) || current.Approval.ID != state.Approval.ID ||
			current.CallIndex < 0 || current.CallIndex >= len(current.Calls) ||
			current.Calls[current.CallIndex].ID != call.ID || !cloudAgentToolCallsEquivalent(current.Calls[current.CallIndex], call) {
			return Forbidden("MCP 调用审批或运行状态已变化，本次操作未执行")
		}
		return nil
	})
}

func cloudAgentMCPCallApproved(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return state != nil && state.Request.PermissionMode != "read_only" && state.Approval != nil &&
		state.Approval.Decision == "approve" && state.Approval.Call.ID == call.ID &&
		cloudAgentToolCallsEquivalent(state.Approval.Call, call) && state.Approval.CallHash == cloudAgentApprovalCallHash(call)
}

// ── 影策工具面的 MCP 暴露面（第一版）─────────────────────────────────────────
//
// MCP 只是传输皮：清单从 cloudAgentToolHandlers() 的执行器形状与 internal/agent/tool
// 的 Policy 派生，执行一律转给既有执行面 executeCloudAgentRuntimeTool——权限、审批、
// 计费、画布写入都不在这里重写。

// CloudAgentMCPTool 描述一个可经 MCP 暴露的影策工具。
type CloudAgentMCPTool struct {
	Name             string          `json:"name"`
	Description      string          `json:"description,omitempty"`
	InputSchema      json.RawMessage `json:"inputSchema,omitempty"`
	RequiresApproval bool            `json:"requiresApproval"`
	ReadOnly         bool            `json:"readOnly"`
}

// cloudAgentMCPTool 判定一个工具是否进入第一版白名单并给出能力标注。
//
// 口径全部来自既有元数据，不新增工具名清单：
//   - Pipeline 执行器（看图、媒体生成）第一版不暴露；
//   - 只读：Policy 为 KindRead 且执行器只有 Read 入口；
//   - 画布读写：canvas_ 前缀且带 Write / PageWrite 入口；
//   - 其余（会话控制、临时资源、短剧 / 工作区 / 渠道写入）不暴露。
//
// RequiresApproval 取「任何权限模式下都必须先审批」：媒体类总是审批，写入类在
// AlwaysApprove 时总是审批。request_approval 模式下所有写入都要审批，那是运行级
// 判定，由 ExecuteCloudAgentMCPTool 按本轮权限模式再拦一次。
func cloudAgentMCPTool(name string) (CloudAgentMCPTool, bool) {
	binding, known := cloudAgentRegistry().Lookup(name)
	if !known {
		return CloudAgentMCPTool{}, false
	}
	policy, registered := agenttool.Get(name)
	if !registered || binding.Handler.Pipeline != cloudAgentToolDirect {
		return CloudAgentMCPTool{}, false
	}
	hasWrite := binding.Handler.Write != nil || binding.Handler.PageWrite != nil
	hasPreview := binding.Handler.Preview != nil || binding.Handler.PagePreview != nil
	readOnly := policy.Kind == agenttool.KindRead && !hasWrite && !hasPreview
	if !readOnly && !(isCanvasTool(name) && hasWrite) {
		return CloudAgentMCPTool{}, false
	}
	return CloudAgentMCPTool{
		Name:             name,
		Description:      binding.Definition.Description,
		InputSchema:      binding.Definition.Parameters,
		RequiresApproval: policy.Media() || (policy.Write() && policy.AlwaysApprove),
		ReadOnly:         readOnly,
	}, true
}

// CloudAgentMCPTools 返回第一版白名单：只读 + 画布读写；审批类标注 requiresApproval。
func (s *Service) CloudAgentMCPTools() []CloudAgentMCPTool {
	names := cloudAgentRegistry().Names()
	sort.Strings(names)
	tools := make([]CloudAgentMCPTool, 0, len(names))
	for _, name := range names {
		if tool, exposed := cloudAgentMCPTool(name); exposed {
			tools = append(tools, tool)
		}
	}
	return tools
}

// cloudAgentMCPArguments 把 MCP 传入的参数规范化成执行面比较用的 JSON 对象文本。
func cloudAgentMCPArguments(raw json.RawMessage) (string, error) {
	data := bytes.TrimSpace(raw)
	if len(data) == 0 || string(data) == "null" {
		return "{}", nil
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return "", BadAuthRequest("MCP 工具参数必须是 JSON 对象")
	}
	normalized, err := json.Marshal(object)
	if err != nil {
		return "", BadAuthRequest("MCP 工具参数无法规范化")
	}
	return string(normalized), nil
}

// ExecuteCloudAgentMCPTool 把 MCP 工具调用转给既有执行面 executeCloudAgentRuntimeTool。
// requiresApproval 的工具在此拒绝自动放行（返回明确错误），审批仍走影策既有链路。
//
// MCP 不携带调用身份：调用 ID 取自该 run 当前声明的那一次工具调用，工具名与参数由
// MCP 客户端给出，因此既有执行面的 cloudAgentToolCallsEquivalent 仍会校验「名称与
// 参数必须与模型声明的调用一致」——MCP 只能驱动这一次已声明的调用，不能凭空执行。
func (s *Service) ExecuteCloudAgentMCPTool(ctx context.Context, userID, runID, toolName string, arguments json.RawMessage) (any, error) {
	userID, runID, toolName = strings.TrimSpace(userID), strings.TrimSpace(runID), strings.TrimSpace(toolName)
	if userID == "" || runID == "" {
		return nil, BadAuthRequest("MCP 工具调用缺少用户或运行标识")
	}
	if toolName == "" {
		return nil, BadAuthRequest("MCP 工具调用缺少工具名")
	}
	encoded, err := cloudAgentMCPArguments(arguments)
	if err != nil {
		return nil, err
	}
	tool, exposed := cloudAgentMCPTool(toolName)
	if !exposed {
		return nil, BadAuthRequest(fmt.Sprintf("工具 %s 不在 MCP 暴露白名单内", toolName))
	}
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return nil, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	// 审批仍走影策既有链路：静态标注或本轮权限模式要求审批的工具一律不执行，也不
	// 在这里创建审批卡——那会让 MCP 客户端挂着一个没人能批的暂停。
	if tool.RequiresApproval || agenttool.Of(toolName).ApprovalRequired(state.Request.PermissionMode) {
		return nil, Forbidden(fmt.Sprintf("工具 %s 需要审批，MCP 层不自动放行；请在影策内完成审批", toolName))
	}
	if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return nil, BadAuthRequest(fmt.Sprintf("运行 %s 当前没有待执行的工具调用", runID))
	}
	call := state.Calls[state.CallIndex]
	call.Function.Name = toolName
	call.Function.Arguments = encoded
	return s.executeCloudAgentRuntimeTool(ctx, userID, runID, call)
}

// cloudAgentMCPRequest 是 Node 侧 MCP server 与本进程之间的行协议请求。
//
// 请求体里没有用户 / 运行身份字段：身份由桥进程入口固定（见 cmd/mcp-stdio）。
// CallID 只在 declare 操作里出现——它是模型已声明那一次调用的 ID，不是身份。
type cloudAgentMCPRequest struct {
	ID        json.RawMessage `json:"id,omitempty"`
	Op        string          `json:"op"`
	Tool      string          `json:"tool,omitempty"`
	CallID    string          `json:"callId,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// cloudAgentMCPResponse 是行协议应答；失败时只带错误文本，不带部分结果。
type cloudAgentMCPResponse struct {
	ID     json.RawMessage     `json:"id,omitempty"`
	OK     bool                `json:"ok"`
	Tools  []CloudAgentMCPTool `json:"tools,omitempty"`
	Result any                 `json:"result,omitempty"`
	Error  string              `json:"error,omitempty"`
}

// ServeCloudAgentMCPStdio 以行分隔 JSON 处理 Node 侧的 list / call 请求。
// 用户与运行身份由调用方固定，不接受请求体声明——MCP 客户端不能自报身份。
func (s *Service) ServeCloudAgentMCPStdio(ctx context.Context, userID, runID string, in io.Reader, out io.Writer) error {
	return s.serveCloudAgentMCPStdio(ctx, userID, runID, in, out, false, 0)
}

// ServeCloudAgentMCPCallStdio 是 MCP server 侧桥实例的入口：与 ServeCloudAgentMCPStdio
// 同协议、同闸，但**不开启声明通道**（MCP 客户端不能自己声明待执行调用），并允许 call
// 在 declareWait 内有界等待声明落库——声明与调用是两条独立通道，谁先到没有保证；等待
// 只把竞态收成有界窗口，超时仍由既有闸拒绝。
func (s *Service) ServeCloudAgentMCPCallStdio(ctx context.Context, userID, runID string, in io.Reader, out io.Writer, declareWait time.Duration) error {
	return s.serveCloudAgentMCPStdio(ctx, userID, runID, in, out, false, declareWait)
}

// ServeCloudAgentMCPDeclareStdio 是声明侧桥实例的入口：只多接受 {"op":"declare"}，
// 把观察到的模型工具调用登记成 run 的待执行调用。它不执行任何工具。
func (s *Service) ServeCloudAgentMCPDeclareStdio(ctx context.Context, userID, runID string, in io.Reader, out io.Writer) error {
	return s.serveCloudAgentMCPStdio(ctx, userID, runID, in, out, true, 0)
}

func (s *Service) serveCloudAgentMCPStdio(ctx context.Context, userID, runID string, in io.Reader, out io.Writer, allowDeclare bool, declareWait time.Duration) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	encoder := json.NewEncoder(out)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var request cloudAgentMCPRequest
		if err := json.Unmarshal(line, &request); err != nil {
			if err := encoder.Encode(cloudAgentMCPResponse{Error: "MCP 桥请求不是合法 JSON"}); err != nil {
				return err
			}
			continue
		}
		if err := encoder.Encode(s.cloudAgentMCPDispatch(ctx, userID, runID, request, allowDeclare, declareWait)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Service) cloudAgentMCPDispatch(ctx context.Context, userID, runID string, request cloudAgentMCPRequest, allowDeclare bool, declareWait time.Duration) cloudAgentMCPResponse {
	response := cloudAgentMCPResponse{ID: request.ID}
	switch request.Op {
	case "list":
		response.OK, response.Tools = true, s.CloudAgentMCPTools()
	case "declare":
		if !allowDeclare {
			response.Error = "MCP 桥实例未开启声明通道"
			break
		}
		if err := s.DeclareCloudAgentMCPToolCall(ctx, userID, runID, request.CallID, request.Tool, request.Arguments); err != nil {
			response.Error = cloudAgentSafeToolError(err)
			break
		}
		response.OK = true
	case "call":
		s.awaitCloudAgentMCPDeclaration(ctx, userID, runID, request.Tool, declareWait)
		result, err := s.ExecuteCloudAgentMCPTool(ctx, userID, runID, request.Tool, request.Arguments)
		if err != nil {
			response.Error = cloudAgentSafeToolError(err)
			break
		}
		response.OK, response.Result = true, result
	default:
		response.Error = fmt.Sprintf("未知的 MCP 桥操作: %s", request.Op)
	}
	return response
}

// DeclareCloudAgentMCPToolCall 把「模型已声明的待执行调用」登记进 run 的待执行队列并把
// CallIndex 指向它。它是 ExecuteCloudAgentMCPTool 那道「必须指向已声明调用」闸的输入
// 来源，不是闸的替代品：闸本身一行未改，白名单仍由 cloudAgentMCPTool 判定（不在暴露面
// 内的工具连声明都不接受），审批仍由执行面判定，这里不创建审批卡。
//
// 身份由调用方（桥进程入口）固定，不从声明内容里读。
func (s *Service) DeclareCloudAgentMCPToolCall(ctx context.Context, userID, runID, callID, toolName string, arguments json.RawMessage) error {
	userID, runID, callID, toolName = strings.TrimSpace(userID), strings.TrimSpace(runID), strings.TrimSpace(callID), strings.TrimSpace(toolName)
	if userID == "" || runID == "" {
		return BadAuthRequest("MCP 声明缺少用户或运行标识")
	}
	if callID == "" {
		return BadAuthRequest("MCP 声明缺少调用 ID")
	}
	if toolName == "" {
		return BadAuthRequest("MCP 声明缺少工具名")
	}
	if _, exposed := cloudAgentMCPTool(toolName); !exposed {
		return BadAuthRequest(fmt.Sprintf("工具 %s 不在 MCP 暴露白名单内", toolName))
	}
	encoded, err := cloudAgentMCPArguments(arguments)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 8; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}
		if cloudAgentRunTerminal(run.Status) {
			return BadAuthRequest(fmt.Sprintf("运行 %s 已结束，不能再声明工具调用", runID))
		}
		err = s.repo.MutateCloudAgent(userID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			state, decodeErr := cloudAgentDecode(current)
			if decodeErr != nil {
				return decodeErr
			}
			if cloudAgentRunTerminal(current.Status) {
				return BadAuthRequest(fmt.Sprintf("运行 %s 已结束，不能再声明工具调用", runID))
			}
			declared := false
			for index := range state.Calls {
				if state.Calls[index].ID != callID {
					continue
				}
				// 同一 callID 重复声明是幂等的（重试 / 重复的 declare 行）：只把 CallIndex
				// 重新指向它，不追加第二份。
				state.Calls[index].Function.Name, state.Calls[index].Function.Arguments = toolName, encoded
				state.CallIndex = index
				declared = true
				break
			}
			if !declared {
				call := cloudAgentCall{ID: callID}
				call.Function.Name, call.Function.Arguments = toolName, encoded
				state.Calls = append(state.Calls, call)
				state.CallIndex = len(state.Calls) - 1
			}
			// 声明不碰 state.Approval：待审批的调用仍按既有语义停在执行面，这里既不批准
			// 也不清空它。
			return cloudAgentSave(current, &state)
		})
		if errors.Is(err, repository.ErrCreationConflict) {
			time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
			continue
		}
		return err
	}
	return fmt.Errorf("declare MCP tool call %s: %w", toolName, repository.ErrCreationConflict)
}

// awaitCloudAgentMCPDeclaration 在 call 之前有界等待「已声明的待执行调用」落库。
// 只读状态、不判定任何闸：等不到就照常交给 ExecuteCloudAgentMCPTool，由它按既有闸
// 拒绝（白名单 / 已声明调用 / 审批）。
func (s *Service) awaitCloudAgentMCPDeclaration(ctx context.Context, userID, runID, toolName string, wait time.Duration) {
	if wait <= 0 {
		return
	}
	deadline := time.Now().Add(wait)
	for {
		if s.cloudAgentMCPDeclaredCallMatches(userID, runID, toolName) {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Service) cloudAgentMCPDeclaredCallMatches(userID, runID, toolName string) bool {
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return false
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return false
	}
	if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return false
	}
	return state.Calls[state.CallIndex].Function.Name == toolName
}
