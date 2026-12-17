package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/agent/contract"
	"yingce/backend/internal/agent/dramagon/policy"
	"yingce/backend/internal/prompts"
)

const (
	cloudAgentCompilerVersion  = "cloud-agent-policy-compiler/v6"
	cloudAgentDefaultReasoning = "off"
)

type cloudAgentPolicySnapshot struct {
	SystemPolicyID       string `json:"systemPolicyId"`
	SystemPolicyVersion  int    `json:"systemPolicyVersion"`
	SystemPolicyHash     string `json:"systemPolicyHash"`
	MediaPolicyID        string `json:"mediaPolicyId"`
	MediaPolicyVersion   int    `json:"mediaPolicyVersion"`
	MediaPolicyHash      string `json:"mediaPolicyHash"`
	CapabilitySetVersion string `json:"capabilitySetVersion"`
	CapabilitySetHash    string `json:"capabilitySetHash"`
	ReasoningMode        string `json:"reasoningMode"`
	CompilerVersion      string `json:"compilerVersion"`
	ProfileRevision      string `json:"profileRevision,omitempty"`
	ProfileHash          string `json:"profileHash,omitempty"`
}

type cloudAgentProfileSnapshot struct {
	Revision string              `json:"revision"`
	Hash     string              `json:"hash"`
	Layers   []AgentProfileLayer `json:"layers"`
}

func cloudAgentReasoningMode(req CloudAgentRequest) string {
	mode := strings.ToLower(strings.TrimSpace(req.ReasoningMode))
	if validCloudAgentReasoningMode(mode) {
		return mode
	}
	return cloudAgentDefaultReasoning
}

func validCloudAgentReasoningMode(mode string) bool {
	return isThinkingLevel(mode) || mode == ThinkingIntentAuto || mode == ThinkingIntentDeep
}

func cloudAgentReasoningEnabled(mode string) bool {
	return validCloudAgentReasoningMode(mode) && mode != ThinkingLevelOff
}

// cloudAgentThinkingLevel 把运行策略的思考意图转成任务的 thinkingLevel：
// off = 关闭（不能关闭的模型降到最低档），auto = 模型默认，deep = 模型支持的最高档（不含 max）。
// 显式档位原样交给模型能力解析，不能退回 SDK 的默认 medium。
// forceOff 用于空输出/超时升级重试：同样发 off，由模型能力决定能否真的关闭。
func cloudAgentThinkingLevel(mode string, forceOff bool) string {
	if forceOff {
		return ThinkingLevelOff
	}
	if validCloudAgentReasoningMode(mode) {
		return mode
	}
	return ThinkingLevelOff
}

func cloudAgentCapabilityGuide() string {
	var b strings.Builder
	b.WriteString("节点能力速查（由服务端能力注册表生成，只用于自主路由，不是工具授权）：\n")
	for _, descriptor := range canvasCapabilityRegistry.List() {
		b.WriteString("- ")
		b.WriteString(descriptor.Label)
		b.WriteString("（")
		b.WriteString(descriptor.Type)
		b.WriteString("）：")
		b.WriteString(descriptor.Purpose)
		if variant := descriptor.Variant; variant != nil {
			fmt.Fprintf(&b, " 画布识别：type=%s 且 workflowKind=%s，读取结果 kind=%s；不能用 add_node 新建。", variant.BaseType, variant.WorkflowKind, descriptor.Type)
		}
		if len(descriptor.GoodFor) > 0 {
			b.WriteString(" 适合：")
			b.WriteString(strings.Join(descriptor.GoodFor, "、"))
			b.WriteString("。")
		}
		if len(descriptor.NotIdealFor) > 0 {
			b.WriteString(" 不适合：")
			b.WriteString(strings.Join(descriptor.NotIdealFor, "、"))
			b.WriteString("。")
		}
		if len(descriptor.Tradeoffs) > 0 {
			b.WriteString(" 维护取舍：")
			b.WriteString(strings.Join(descriptor.Tradeoffs, "；"))
			b.WriteString("。")
		}
		connection, _ := json.Marshal(map[string]any{
			"inputKind": descriptor.InputKind, "canSource": descriptor.Connection.CanSource,
			"canTarget": descriptor.Connection.CanTarget, "canReference": descriptor.Connection.CanReference,
			"acceptedInputKinds": descriptor.Connection.AcceptedInputKinds,
			"rejectedInputKinds": descriptor.Connection.RejectedInputKinds,
			"maxInputCount":      descriptor.Connection.MaxInputCount,
		})
		b.WriteString(" 连线能力：")
		b.Write(connection)
		b.WriteString("\n")
	}
	return b.String()
}

// compileCloudAgentPolicies 编译行为合同、能力速查和本轮执行事实。
func compileCloudAgentPolicies(req CloudAgentRequest, agentName string, canvasSummary string, profile cloudAgentProfileSnapshot, anchors ...cloudAgentCreativeAnchor) (string, cloudAgentPolicySnapshot, error) {
	system, media, err := prompts.LoadAgentPolicies()
	if err != nil {
		return "", cloudAgentPolicySnapshot{}, err
	}
	mode := cloudAgentReasoningMode(req)
	capabilityHash := cloudAgentCapabilitySetHash()
	snapshot := cloudAgentPolicySnapshot{
		SystemPolicyID: system.ID, SystemPolicyVersion: system.Version, SystemPolicyHash: system.Hash,
		MediaPolicyID: media.ID, MediaPolicyVersion: media.Version, MediaPolicyHash: media.Hash,
		CapabilitySetVersion: cloudAgentCapabilitySetVersion, CapabilitySetHash: capabilityHash,
		ReasoningMode: mode, CompilerVersion: cloudAgentCompilerVersion,
		ProfileRevision: profile.Revision, ProfileHash: profile.Hash,
	}
	var b strings.Builder
	b.WriteString(system.Text)
	b.WriteString("\n\n")
	b.WriteString(cloudAgentCapabilityGuide())
	// Behavior belongs to versioned policies; the compiler only projects facts.
	context := map[string]any{
		"source": "server_snapshot", "permissionMode": req.PermissionMode,
		"agentIdentity": map[string]string{"name": firstNonEmpty(strings.TrimSpace(agentName), defaultCanvasAppearance().AgentName)},
		"reasoningMode": mode,
		"budget": map[string]any{
			"maxCredits": req.Budget.MaxCredits, "maxSteps": cloudAgentStepLimit(req),
			"maxGenerationTasks": req.Budget.MaxGenerationTasks, "maxVideoSeconds": req.Budget.MaxVideoSeconds,
		},
		"maxToolCalls": cloudAgentMaxToolCalls, "maxOutputBytes": cloudAgentMaxOutputBytes,
	}
	if strings.TrimSpace(canvasSummary) != "" {
		// Callers may provide a catalog for policy-contract tests or other
		// isolated compilation paths. The production run path deliberately
		// passes an empty value and places the catalog in canonical messages so
		// the stable system prefix remains cacheable.
		context["canvasSummary"] = canvasSummary
	}
	if len(anchors) > 0 {
		// User intent remains in user messages, never frozen into system context.
		context["referenceCandidates"] = anchors[0].ReferenceAssets
	}
	layers := make([]map[string]any, 0, len(profile.Layers))
	for _, layer := range profile.Layers {
		layers = append(layers, map[string]any{"scope": layer.Scope, "revision": layer.Revision, "hash": layer.Hash, "characters": utf8.RuneCountInString(layer.Content)})
	}
	context["profileLayers"] = layers
	encoded, err := json.Marshal(context)
	if err != nil {
		return "", cloudAgentPolicySnapshot{}, fmt.Errorf("encode Agent execution context: %w", err)
	}
	b.WriteString("\n\n本轮执行上下文：\n")
	b.Write(encoded)
	text := strings.TrimSpace(b.String())
	if text == "" {
		return "", cloudAgentPolicySnapshot{}, fmt.Errorf("compiled Agent policy is empty")
	}
	return text, snapshot, nil
}

// ---------------------------------------------------------------------------
// Dramagon policy 层的宿主装配（票 01-14）。
//
// 三个实现各有一个宿主消费点，缺一不可：
//   - ContextAssembler → 请求构建（buildEnhancedPiRequest）：模型覆盖与装配校验在这里生效
//   - Acceptance       → run 收尾（completeCloudAgentPiRun / failPiRunner）：verdict 以事件写回
//   - Recovery         → 失败终态（failPiRunner）：给出恢复计划
//
// 策略层只判断、不执行：验收不改写结果，恢复不碰进程（终止进程是 console 层的职责）。
// ---------------------------------------------------------------------------

// cloudAgentRecoveryMaxAttempts 是可恢复失败最多再试几次。第一版只规划不执行，
// 这个上限决定计划里的 MaxAttempts，不会让宿主自动重跑。
const cloudAgentRecoveryMaxAttempts = 2

// cloudAgentRunPolicy 是宿主对 policy 三实现的装配结果。
type cloudAgentRunPolicy struct {
	assembler  policy.ContextAssembler
	acceptance policy.Acceptance
	recovery   policy.Recovery
}

// newCloudAgentRunPolicy 装配三实现。sessionAvailable 由宿主提供：这次失败有没有可续接
// 的会话，它决定恢复计划是 Resume 还是 Retry。
func newCloudAgentRunPolicy(source policy.AssemblySource, sessionAvailable func(policy.Failure) bool) (cloudAgentRunPolicy, error) {
	recovery, err := policy.NewRecovery(policy.RecoveryPolicy{
		MaxAttempts:      cloudAgentRecoveryMaxAttempts,
		SessionAvailable: sessionAvailable,
	})
	if err != nil {
		return cloudAgentRunPolicy{}, err
	}
	return cloudAgentRunPolicy{
		assembler:  policy.NewAssembler(source),
		acceptance: policy.NewAcceptance(),
		recovery:   recovery,
	}, nil
}

// cloudAgentAssemblePiContext 在请求构建时消费 ContextAssembler：技能、工具、会话与模型
// 覆盖在这里装配，装配失败直接返回错误——不把缺技能 / 缺工具 / 缺模型的空上下文发给 runtime。
func (s *Service) cloudAgentAssemblePiContext(
	ctx context.Context,
	params EnhancedPiRequestParams,
	modelOverride string,
	profileJSON, featuresJSON []byte,
	tools []map[string]any,
) (policy.AssembledContext, error) {
	descriptors, err := cloudAgentToolDescriptors(tools)
	if err != nil {
		return policy.AssembledContext{}, err
	}
	budget := s.cloudAgentContextBudgetForRequest(params.RuntimeState.Request)
	runPolicy, err := newCloudAgentRunPolicy(policy.AssemblySource{
		Prompt:       params.Prompt,
		SystemPrompt: params.SystemPrompt,
		Profile:      profileJSON,
		Features:     featuresJSON,
		DefaultModel: params.ModelID,
	}, nil)
	if err != nil {
		return policy.AssembledContext{}, err
	}
	return runPolicy.assembler.Assemble(ctx, policy.AssembleInput{
		RunID:         params.RunID,
		UserID:        params.UserID,
		CanvasID:      params.CanvasID,
		SessionJSONL:  params.SessionJSONL,
		Skills:        cloudAgentSkillManifests(params.RuntimeState.Skills),
		Tools:         descriptors,
		ModelOverride: modelOverride,
		Budget: policy.Budget{
			MaxContextTokens: int64(budget.ContextWindowTokens),
			MaxOutputTokens:  int64(budget.MaxOutputTokens),
			MaxToolCalls:     cloudAgentMaxToolCalls,
		},
	})
}

// cloudAgentAcceptRun 在 run 收尾消费 Acceptance：把运行状态投影成 contract 事件流交给
// 策略层判定。宿主不替策略层下结论，只提供它有权威状态的证据。
func (s *Service) cloudAgentAcceptRun(ctx context.Context, runID, sessionJSONL string, state *cloudAgentRuntime, success bool, failure string) (policy.Verdict, error) {
	if state == nil {
		return policy.Verdict{}, errors.New("missing Agent runtime state")
	}
	runPolicy, err := newCloudAgentRunPolicy(policy.AssemblySource{}, nil)
	if err != nil {
		return policy.Verdict{}, err
	}
	return runPolicy.acceptance.Check(ctx, policy.RunResult{
		RunID:   runID,
		Success: success,
		Events:  cloudAgentContractEvents(state, success),
		Session: policy.NewSessionHandle(runID, sessionJSONL),
		Error:   failure,
	})
}

// cloudAgentPlanRecovery 在失败终态消费 Recovery：只规划不执行。
func (s *Service) cloudAgentPlanRecovery(ctx context.Context, userID, runID string, cause error, attempt int, budgetExhausted bool) (policy.RecoveryPlan, error) {
	runPolicy, err := newCloudAgentRunPolicy(policy.AssemblySource{}, func(policy.Failure) bool {
		return s.cloudAgentSessionAvailable(userID, runID)
	})
	if err != nil {
		return policy.RecoveryPlan{}, err
	}
	message := ""
	if cause != nil {
		message = cause.Error()
	}
	return runPolicy.recovery.Plan(ctx, policy.Failure{
		RunID:   runID,
		Kind:    cloudAgentFailureKind(cause, budgetExhausted),
		Message: message,
		Attempt: attempt,
	})
}

// cloudAgentSessionAvailable 报告这次失败有没有可续接的会话快照。
func (s *Service) cloudAgentSessionAvailable(userID, runID string) bool {
	if s == nil || s.repo == nil || userID == "" || runID == "" {
		return false
	}
	saved, err := s.repo.CloudAgentPiSession(userID, runID)
	return err == nil && saved != nil && saved.SessionJSONL != ""
}

// cloudAgentContractEvents 把运行状态投影成 contract 事件流：助手输出、最后一次错误与收尾。
// 宿主只投影它有权威状态的证据，不替策略层臆造事件。
func cloudAgentContractEvents(state *cloudAgentRuntime, success bool) []contract.Event {
	events := make([]contract.Event, 0, 3)
	if state.PiAssistantResponses > 0 {
		events = append(events, contract.Event{
			Kind:    contract.EventMessageEnd,
			Message: fmt.Sprintf("assistant responses: %d", state.PiAssistantResponses),
		})
	}
	if state.LastError != "" {
		events = append(events, contract.Event{Kind: contract.EventError, Message: state.LastError})
	}
	if success {
		events = append(events, contract.Event{Kind: contract.EventSettled})
	}
	return events
}

// cloudAgentVerdictPayload 把验收结论写成事件载荷：三态取值 + 两个布尔位 + 理由。
func cloudAgentVerdictPayload(verdict policy.Verdict) map[string]any {
	return map[string]any{
		"verdict":     verdict.State(),
		"accepted":    verdict.Accepted,
		"needsReview": verdict.NeedsReview,
		"reason":      verdict.Reason,
	}
}

// cloudAgentRecoveryPayload 把恢复计划写成事件载荷。
func cloudAgentRecoveryPayload(plan policy.RecoveryPlan) map[string]any {
	return map[string]any{
		"action":      string(plan.Action),
		"maxAttempts": plan.MaxAttempts,
		"reason":      plan.Reason,
	}
}

// cloudAgentFailureKind 把宿主错误归类成 policy 失败类别；分类只影响恢复计划，不影响
// 本轮的失败终态。无法分类一律 unknown（不自动重试）。
func cloudAgentFailureKind(cause error, budgetExhausted bool) policy.FailureKind {
	if budgetExhausted {
		return policy.FailureBudget
	}
	if cause == nil {
		return policy.FailureUnknown
	}
	if agentStorageCapacityError(cause) {
		return policy.FailureInternal
	}
	switch agentModelErrorReason(cause) {
	case agentModelFailureTimeout, agentModelFailureReset, agentModelFailureRefused,
		agentModelFailureEOF, agentModelFailureDNS, agentModelFailureTransient, agentModelFailureCancelled:
		return policy.FailureTransport
	case agentModelFailurePermanent:
		return policy.FailureProvider
	case agentModelFailureEmpty, agentModelFailureArguments, agentModelFailureStepTimeout:
		return policy.FailureInternal
	case agentModelFailureSubmission:
		// 提交结果不确定：自动重试可能重复计费，不自动重试。
		return policy.FailureUnknown
	}
	return policy.FailureUnknown
}

// cloudAgentSkillManifests 把本轮技能投影成策略层的技能清单（ID 是装配的必需项）。
func cloudAgentSkillManifests(skills []cloudAgentSkill) []policy.SkillManifest {
	out := make([]policy.SkillManifest, 0, len(skills))
	for _, skill := range skills {
		out = append(out, policy.SkillManifest{ID: skill.ID, Name: skill.Name, Description: skill.Description})
	}
	return out
}

// cloudAgentToolDescriptors 把本轮工具投影成 contract 工具描述（名字是装配的必需项）。
func cloudAgentToolDescriptors(tools []map[string]any) ([]contract.ToolDescriptor, error) {
	out := make([]contract.ToolDescriptor, 0, len(tools))
	for _, tool := range tools {
		descriptor := contract.ToolDescriptor{
			Name:        stringValue(tool["name"]),
			Description: stringValue(tool["description"]),
		}
		if parameters := tool["parameters"]; parameters != nil {
			raw, err := json.Marshal(parameters)
			if err != nil {
				return nil, fmt.Errorf("encode tool %q parameters: %w", descriptor.Name, err)
			}
			descriptor.InputSchema = raw
		}
		out = append(out, descriptor)
	}
	return out, nil
}
