// Package policy 定义 Dramagon runtime 的策略层：上下文装配、验收与恢复。
//
// 这是 D-02 四层结构（adapters / contract / console / policy）的第四层，也是本 phase
// 最后补齐的一层。本包只立**边界与合同**，不搬既有实现——当前影策的上下文装配、结果
// 验收与失败恢复逻辑分散在 internal/app 的 cloud_agent_pi_* 文件里，把它们迁进本包是
// 动核心装配链路的独立重构，留后续票。本包的价值在于：让「策略层有哪些职责、每个职责
// 的输入输出是什么」成为机器可查的合同，而不是散落在调用链里的隐式约定。
//
// 与其它三层的关系：
//   - adapters/ 厂商差异（DSH / 后续 CLI）——策略层不认识具体厂商
//   - contract/ 事件流、工具、会话 handle、fence——策略层消费 contract 的类型
//   - console/  进程治理、工作空间、并发、路由、预算、团队编排——策略层不碰进程
//
// 本包不得 import internal/app / internal/service（架构门禁）。
package policy

import (
	"context"

	"yingce/backend/internal/agent/contract"
)

// ContextAssembler 装配一次 run 的上下文：会话、技能、记忆、工具与模型配置。
//
// 装配结果必须可序列化进 runtime 请求；装配失败要返回错误，不静默降级成空上下文
// （空上下文会让 Agent 在缺少技能/工具的情况下运行，且无人知道）。
type ContextAssembler interface {
	// Assemble 按输入装配上下文。返回的 AssembledContext 由调用方写入 runtime 请求。
	Assemble(ctx context.Context, input AssembleInput) (AssembledContext, error)
}

// AssembleInput 是装配的输入：一次 run 的身份与已授权范围。
type AssembleInput struct {
	// RunID / UserID / CanvasID 标识这次 run 的归属；权限由调用方按归属算好后传入，
	// 本层不重新做鉴权。
	RunID    string
	UserID   string
	CanvasID string
	// SessionJSONL 是会话快照；为空表示新会话。
	SessionJSONL string
	// Skills 是本轮授权的技能清单；Tools 是本轮授权的工具描述。
	Skills []SkillManifest
	Tools  []contract.ToolDescriptor
	// ModelOverride 来自任务级配置（RunConfig.Model）；空表示沿用调用方的模型。
	ModelOverride string
	// Budget 是这次 run 的预算上限；零值表示不限制。
	Budget Budget
}

// SkillManifest 是一个技能在上下文里的形态。
type SkillManifest struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// Budget 是一次 run 的预算上限（console 层的预算职责在这里被策略层消费）。
type Budget struct {
	// MaxContextTokens 是上下文窗口上限；0 表示沿用模型默认。
	MaxContextTokens int64
	// MaxOutputTokens 是单次回复上限；0 表示沿用模型默认。
	MaxOutputTokens int64
	// MaxToolCalls 是工具调用次数上限；0 表示不限制。
	MaxToolCalls int
}

// AssembledContext 是装配结果：可直接序列化进 runtime 请求的上下文载荷。
type AssembledContext struct {
	// Prompt / SystemPrompt 是本轮对话内容。
	Prompt       string
	SystemPrompt string
	// Skills / Tools / Profile / Features 是交给 runtime 的上下文载荷。
	Skills   []SkillManifest
	Tools    []contract.ToolDescriptor
	Profile  []byte
	Features []byte
	// Model 是模型标识；已应用 ModelOverride。
	Model string
	// Session 是会话句柄；新会话时为零值。
	Session contract.SessionHandle
}

// Acceptance 验收一次 run 的结果是否达标。
//
// 验收是**策略判断**，不是执行：它不重跑、不改写结果，只给出结论与理由。
type Acceptance interface {
	// Check 判定结果。verdict 为 Rejected 时 reason 必须能直接展示给用户。
	Check(ctx context.Context, result RunResult) (Verdict, error)
}

// RunResult 是一次 run 的结果摘要。
type RunResult struct {
	RunID   string
	Success bool
	// Events 是这次 run 收到的事件流（contract 事件），供验收按事件判断。
	Events []contract.Event
	// Session 是结束时的会话句柄；供后续恢复用。
	Session contract.SessionHandle
	// Error 是失败原因；Success 为 true 时为空。
	Error string
}

// Verdict 是验收结论。
type Verdict struct {
	// Accepted 为 true 表示结果达标可交付。
	Accepted bool
	// Reason 是判定理由；Rejected 时必填。
	Reason string
	// NeedsReview 为 true 表示结果不确定，需要人工确认（不是拒绝）。
	NeedsReview bool
}

// Recovery 规划一次失败后的恢复动作。
//
// 恢复只**规划**，不执行：执行由 console 层（进程治理）负责。这样策略层的恢复决策
// 可以被单独测试，也不会绕过进程治理的不变量（杀前确认身份等）。
type Recovery interface {
	// Plan 按失败原因给出恢复计划。返回 NoRecovery 表示不恢复（交人工）。
	Plan(ctx context.Context, failure Failure) (RecoveryPlan, error)
}

// Failure 是一次失败的可分类描述。
type Failure struct {
	RunID string
	// Kind 是失败类别；决定可恢复性。
	Kind FailureKind
	// Message 是原始失败信息。
	Message string
	// Attempt 是第几次尝试（从 1 起）。
	Attempt int
}

// FailureKind 是失败类别闭集。
type FailureKind string

const (
	// FailureTransport 是传输层失败（连接断、超时）——可重试。
	FailureTransport FailureKind = "transport"
	// FailureProvider 是上游明确返回失败终态——重试同一请求无意义。
	FailureProvider FailureKind = "provider"
	// FailureBudget 是预算耗尽——不重试，需用户决策。
	FailureBudget FailureKind = "budget"
	// FailurePolicy 是策略拒绝（工具未授权、权限不足）——不重试。
	FailurePolicy FailureKind = "policy"
	// FailureInternal 是内部错误——有限次重试。
	FailureInternal FailureKind = "internal"
	// FailureUnknown 是无法分类的失败——不自动重试。
	FailureUnknown FailureKind = "unknown"
)

// RecoveryPlan 是恢复计划。
type RecoveryPlan struct {
	// Action 是恢复动作。
	Action RecoveryAction
	// MaxAttempts 是这次恢复最多再试几次；Action 为 Retry 时必填。
	MaxAttempts int
	// Reason 是决策理由（写进 run 日志供排查）。
	Reason string
}

// RecoveryAction 是恢复动作闭集。
type RecoveryAction string

const (
	// RecoveryRetry 重试同一请求（可能换 session 续接）。
	RecoveryRetry RecoveryAction = "retry"
	// RecoveryResume 从 session 句柄续接后重试。
	RecoveryResume RecoveryAction = "resume"
	// RecoveryDegrade 降级（换模型 / 缩上下文）后重试。
	RecoveryDegrade RecoveryAction = "degrade"
	// RecoveryNone 不自动恢复，交人工。
	RecoveryNone RecoveryAction = "none"
)
