package policy

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"yingce/backend/internal/agent/contract"
)

// TestPolicyContractsAreSatisfiable 断言三个策略接口各自可被一个最小实现满足——
// 接口定义若自相矛盾（例如返回值类型不完整、参数无法构造），这里会编译失败。
// 本包只立边界不搬实现，所以测试只验证「合同可实现」，不验证任何业务行为。
func TestPolicyContractsAreSatisfiable(t *testing.T) {
	var (
		_ ContextAssembler = stubAssembler{}
		_ Acceptance       = stubAcceptance{}
		_ Recovery         = stubRecovery{}
	)

	// 三个接口的最小实现必须真的能跑通一次调用（不是只满足签名）。
	if _, err := (stubAssembler{}).Assemble(context.Background(), AssembleInput{RunID: "r1"}); err != nil {
		t.Fatalf("stub assembler returned error: %v", err)
	}
	verdict, err := (stubAcceptance{}).Check(context.Background(), RunResult{RunID: "r1", Success: true})
	if err != nil || !verdict.Accepted {
		t.Fatalf("stub acceptance should accept a successful run: %+v (%v)", verdict, err)
	}
	plan, err := (stubRecovery{}).Plan(context.Background(), Failure{RunID: "r1", Kind: FailureBudget, Attempt: 1})
	if err != nil || plan.Action != RecoveryNone {
		t.Fatalf("budget failure must not auto-retry: %+v (%v)", plan, err)
	}
}

// TestPolicyFailureKindsAreClosed 断言失败类别闭集：新增类别必须同步这里，
// 避免「未分类失败被当成可重试」这类隐式约定漂移。
func TestPolicyFailureKindsAreClosed(t *testing.T) {
	kinds := []FailureKind{
		FailureTransport, FailureProvider, FailureBudget,
		FailurePolicy, FailureInternal, FailureUnknown,
	}
	seen := map[FailureKind]bool{}
	for _, kind := range kinds {
		if kind == "" {
			t.Fatal("failure kind must not be empty")
		}
		if seen[kind] {
			t.Fatalf("duplicate failure kind %q", kind)
		}
		seen[kind] = true
	}
	if len(seen) != 6 {
		t.Fatalf("failure kind set changed: got %d kinds", len(seen))
	}
}

// TestPolicyRecoveryActionsAreClosed 同上，恢复动作闭集。
func TestPolicyRecoveryActionsAreClosed(t *testing.T) {
	actions := []RecoveryAction{RecoveryRetry, RecoveryResume, RecoveryDegrade, RecoveryNone}
	seen := map[RecoveryAction]bool{}
	for _, action := range actions {
		if action == "" || seen[action] {
			t.Fatalf("invalid or duplicate recovery action %q", action)
		}
		seen[action] = true
	}
}

// TestPolicyUsesContractTypes 断言策略层消费 contract 的类型（事件、工具描述、会话句柄），
// 而不是自己另定一套——两层共用同一份契约是 D-02 的要求。
func TestPolicyUsesContractTypes(t *testing.T) {
	result := RunResult{
		RunID:   "r1",
		Success: true,
		Events:  []contract.Event{{Kind: contract.EventSettled}},
		Session: contract.SessionHandle{Transport: "stdio", NativeID: "n1"},
	}
	if len(result.Events) != 1 || result.Events[0].Kind != contract.EventSettled {
		t.Fatalf("policy must consume contract events: %+v", result.Events)
	}
	if result.Session.NativeID != "n1" {
		t.Fatalf("policy must consume contract session handle: %+v", result.Session)
	}

	input := AssembleInput{Tools: []contract.ToolDescriptor{{Name: "t1"}}}
	if len(input.Tools) != 1 || input.Tools[0].Name != "t1" {
		t.Fatalf("policy must consume contract tool descriptors: %+v", input.Tools)
	}
}

// TestAssemblerAssemblesSessionSkillsToolsAndModel 断言装配结果：会话句柄、技能、工具、
// 模型覆盖与预算都被真正装配进去（不是原样回传空上下文）。
func TestAssemblerAssemblesSessionSkillsToolsAndModel(t *testing.T) {
	assembler := NewAssembler(AssemblySource{
		Prompt:       "把一句话扩成两句",
		SystemPrompt: "system",
		Profile:      json.RawMessage(`{"revision":"r1"}`),
		Features:     json.RawMessage(`{"planningEnabled":true}`),
		DefaultModel: "model-default",
	})
	assembled, err := assembler.Assemble(context.Background(), AssembleInput{
		RunID:         "run-1",
		UserID:        "user-1",
		CanvasID:      "canvas-1",
		SessionJSONL:  `{"type":"message"}`,
		Skills:        []SkillManifest{{ID: "skill-a", Name: "A"}},
		Tools:         []contract.ToolDescriptor{{Name: "tool-a", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		ModelOverride: "model-override",
		Budget:        Budget{MaxContextTokens: 1000, MaxOutputTokens: 100, MaxToolCalls: 8},
	})
	if err != nil {
		t.Fatalf("装配失败：%v", err)
	}
	if assembled.Prompt != "把一句话扩成两句" || assembled.SystemPrompt != "system" {
		t.Fatalf("提示词未装配：%+v", assembled)
	}
	if assembled.Model != "model-override" {
		t.Fatalf("模型覆盖未生效：%q", assembled.Model)
	}
	if len(assembled.Skills) != 1 || assembled.Skills[0].ID != "skill-a" {
		t.Fatalf("技能未装配：%+v", assembled.Skills)
	}
	if len(assembled.Tools) != 1 || assembled.Tools[0].Name != "tool-a" {
		t.Fatalf("工具未装配：%+v", assembled.Tools)
	}
	if assembled.Session.Transport != SessionTransportJSONL || assembled.Session.NativeID != "run-1" || assembled.Session.ResumeCursor == "" {
		t.Fatalf("会话句柄未装配：%+v", assembled.Session)
	}
	if string(assembled.Profile) != `{"revision":"r1"}` || string(assembled.Features) != `{"planningEnabled":true}` {
		t.Fatalf("原生载荷未装配：profile=%s features=%s", assembled.Profile, assembled.Features)
	}

	// 缺省模型：覆盖为空时沿用调用方模型。
	assembled, err = assembler.Assemble(context.Background(), AssembleInput{RunID: "run-1", UserID: "user-1"})
	if err != nil {
		t.Fatalf("缺省装配失败：%v", err)
	}
	if assembled.Model != "model-default" {
		t.Fatalf("缺省模型 = %q，want model-default", assembled.Model)
	}
	// 新会话：零值句柄。
	if assembled.Session != (contract.SessionHandle{}) {
		t.Fatalf("新会话的句柄必须为零值：%+v", assembled.Session)
	}

	// 会话快照被换过时，续接游标必须变化（否则会静默续到另一段会话上）。
	first := NewSessionHandle("run-1", "snapshot-a")
	second := NewSessionHandle("run-1", "snapshot-b")
	if first.ResumeCursor == second.ResumeCursor {
		t.Fatal("不同会话快照必须得到不同续接游标")
	}
}

// TestAssemblerFailsInsteadOfEmptyContext 断言装配失败返回错误，而不是静默降级成空上下文。
func TestAssemblerFailsInsteadOfEmptyContext(t *testing.T) {
	source := AssemblySource{Prompt: "p", DefaultModel: "m"}
	cases := []struct {
		name   string
		source AssemblySource
		input  AssembleInput
	}{
		{"缺 run id", source, AssembleInput{UserID: "user-1"}},
		{"缺 user id", source, AssembleInput{RunID: "run-1"}},
		{"缺提示词", AssemblySource{DefaultModel: "m"}, AssembleInput{RunID: "run-1", UserID: "user-1"}},
		{"缺模型", AssemblySource{Prompt: "p"}, AssembleInput{RunID: "run-1", UserID: "user-1"}},
		{"空白模型覆盖", source, AssembleInput{RunID: "run-1", UserID: "user-1", ModelOverride: "   "}},
		{"技能缺 id", source, AssembleInput{RunID: "run-1", UserID: "user-1", Skills: []SkillManifest{{Name: "A"}}}},
		{"技能 id 重复", source, AssembleInput{RunID: "run-1", UserID: "user-1", Skills: []SkillManifest{{ID: "a"}, {ID: "a"}}}},
		{"工具缺名字", source, AssembleInput{RunID: "run-1", UserID: "user-1", Tools: []contract.ToolDescriptor{{Description: "d"}}}},
		{"工具重名", source, AssembleInput{RunID: "run-1", UserID: "user-1", Tools: []contract.ToolDescriptor{{Name: "t"}, {Name: "t"}}}},
		{"工具 schema 非法", source, AssembleInput{RunID: "run-1", UserID: "user-1", Tools: []contract.ToolDescriptor{{Name: "t", InputSchema: json.RawMessage("{")}}}},
		{"profile 非法 JSON", AssemblySource{Prompt: "p", DefaultModel: "m", Profile: []byte("{")}, AssembleInput{RunID: "run-1", UserID: "user-1"}},
		{"预算为负", source, AssembleInput{RunID: "run-1", UserID: "user-1", Budget: Budget{MaxToolCalls: -1}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			assembled, err := NewAssembler(testCase.source).Assemble(context.Background(), testCase.input)
			if err == nil {
				t.Fatalf("装配必须失败，却拿到上下文：%+v", assembled)
			}
			if assembled.Prompt != "" || assembled.Model != "" || assembled.Session != (contract.SessionHandle{}) {
				t.Fatalf("失败时不得返回半截上下文：%+v", assembled)
			}
		})
	}

	// 已取消的 ctx 不得装配成功。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewAssembler(source).Assemble(ctx, AssembleInput{RunID: "run-1", UserID: "user-1"}); err == nil {
		t.Fatal("已取消的 ctx 必须让装配失败")
	}
}

// TestAcceptanceThreeStatesAreDistinguishable 断言三态可区分：达标、不确定、拒绝各走各的
// 取值，且拒绝必须带可直接展示的理由。
func TestAcceptanceThreeStatesAreDistinguishable(t *testing.T) {
	acceptance := NewAcceptance()

	accepted, err := acceptance.Check(context.Background(), RunResult{
		RunID:   "run-1",
		Success: true,
		Events:  []contract.Event{{Kind: contract.EventMessageEnd}, {Kind: contract.EventSettled}},
	})
	if err != nil {
		t.Fatalf("验收失败：%v", err)
	}
	if !accepted.Accepted || accepted.NeedsReview || accepted.State() != VerdictAccepted || !accepted.Valid() {
		t.Fatalf("达标结果必须判 accepted：%+v", accepted)
	}

	uncertain, err := acceptance.Check(context.Background(), RunResult{
		RunID:   "run-1",
		Success: true,
		Events:  []contract.Event{{Kind: contract.EventMessageEnd}, {Kind: contract.EventSettled}, {Kind: contract.EventError, Message: "boom"}},
	})
	if err != nil {
		t.Fatalf("验收失败：%v", err)
	}
	if uncertain.Accepted || !uncertain.NeedsReview || uncertain.State() != VerdictNeedsReview {
		t.Fatalf("带错误事件的成功结果必须判 needs_review：%+v", uncertain)
	}

	rejected, err := acceptance.Check(context.Background(), RunResult{RunID: "run-1", Success: false, Error: "上游 500"})
	if err != nil {
		t.Fatalf("验收失败：%v", err)
	}
	if rejected.Accepted || rejected.NeedsReview || rejected.State() != VerdictRejected {
		t.Fatalf("失败结果必须判 rejected：%+v", rejected)
	}
	if rejected.Reason != "上游 500" {
		t.Fatalf("拒绝理由必须可直接展示：%q", rejected.Reason)
	}

	// 失败却没有原因：理由仍必须非空（用户不能只看到"失败了"）。
	blank, err := acceptance.Check(context.Background(), RunResult{RunID: "run-1", Success: false})
	if err != nil {
		t.Fatalf("验收失败：%v", err)
	}
	if blank.State() != VerdictRejected || strings.TrimSpace(blank.Reason) == "" {
		t.Fatalf("无原因的失败仍必须带理由：%+v", blank)
	}

	// 三态取值两两不同。
	if VerdictAccepted == VerdictNeedsReview || VerdictNeedsReview == VerdictRejected || VerdictAccepted == VerdictRejected {
		t.Fatal("三态取值必须互不相同")
	}
	// 不合法组合被报出来，并按保守口径收敛。
	contradiction := Verdict{Accepted: true, NeedsReview: true}
	if contradiction.Valid() || contradiction.State() != VerdictNeedsReview {
		t.Fatalf("自相矛盾的判定必须被报出：%+v", contradiction)
	}
}

// TestAcceptanceRejectsSuccessWithoutEvidence 断言「成功就过」不成立：声明成功但事件流里
// 没有任何产出证据的结果必须被拒绝。
func TestAcceptanceRejectsSuccessWithoutEvidence(t *testing.T) {
	verdict, err := NewAcceptance().Check(context.Background(), RunResult{
		RunID:   "run-1",
		Success: true,
		Events:  []contract.Event{{Kind: contract.EventMessageStart}, {Kind: contract.EventMessageDelta}},
	})
	if err != nil {
		t.Fatalf("验收失败：%v", err)
	}
	if verdict.State() != VerdictRejected || verdict.Reason == "" {
		t.Fatalf("没有产出证据的成功必须被拒绝：%+v", verdict)
	}

	// 工具参数校验失败与审批等待属于「不确定」，不是拒绝。
	for _, uncertain := range []contract.EventKind{contract.EventToolValidationFailed, contract.EventApprovalWait} {
		verdict, err = NewAcceptance().Check(context.Background(), RunResult{
			RunID:   "run-1",
			Success: true,
			Events:  []contract.Event{{Kind: contract.EventMessageEnd}, {Kind: uncertain}},
		})
		if err != nil {
			t.Fatalf("验收失败：%v", err)
		}
		if verdict.State() != VerdictNeedsReview {
			t.Fatalf("%s 必须判 needs_review：%+v", uncertain, verdict)
		}
	}

	// 缺 run id 是调用错误，不是判定。
	if _, err := NewAcceptance().Check(context.Background(), RunResult{Success: true}); err == nil {
		t.Fatal("缺 run id 必须报错")
	}
}

// TestRecoveryPlansClosedSetAndNeverAutoRetriesBudgetOrPolicy 断言恢复动作落在闭集内，
// 且预算耗尽与策略拒绝一律不自动重试。
func TestRecoveryPlansClosedSetAndNeverAutoRetriesBudgetOrPolicy(t *testing.T) {
	recovery, err := NewRecovery(RecoveryPolicy{
		MaxAttempts:      2,
		SessionAvailable: func(failure Failure) bool { return failure.Message == "has-session" },
	})
	if err != nil {
		t.Fatalf("构造恢复规划器失败：%v", err)
	}
	closed := map[RecoveryAction]bool{RecoveryRetry: true, RecoveryResume: true, RecoveryDegrade: true, RecoveryNone: true}

	for _, kind := range []FailureKind{FailureBudget, FailurePolicy, FailureUnknown, FailureKind("mystery")} {
		plan, err := recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: kind, Attempt: 1})
		if err != nil {
			t.Fatalf("%s 规划失败：%v", kind, err)
		}
		if plan.Action != RecoveryNone || plan.MaxAttempts != 0 {
			t.Fatalf("%s 不得自动重试：%+v", kind, plan)
		}
		if plan.Reason == "" {
			t.Fatalf("%s 的不恢复决定必须带理由", kind)
		}
	}

	// 传输层：有会话续接，无会话重试。
	plan, err := recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: FailureTransport, Attempt: 1, Message: "has-session"})
	if err != nil || plan.Action != RecoveryResume || plan.MaxAttempts != 2 {
		t.Fatalf("有会话的传输层失败必须 Resume：%+v (%v)", plan, err)
	}
	plan, err = recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: FailureTransport, Attempt: 1})
	if err != nil || plan.Action != RecoveryRetry || plan.MaxAttempts != 2 {
		t.Fatalf("无会话的传输层失败必须 Retry：%+v (%v)", plan, err)
	}

	// 上游明确失败终态：降级而不是重试同一请求。
	plan, err = recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: FailureProvider, Attempt: 1})
	if err != nil || plan.Action != RecoveryDegrade {
		t.Fatalf("上游失败终态必须 Degrade：%+v (%v)", plan, err)
	}

	// 内部错误：有限次重试。
	plan, err = recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: FailureInternal, Attempt: 1})
	if err != nil || plan.Action != RecoveryRetry || plan.MaxAttempts != 2 {
		t.Fatalf("内部错误必须有限次重试：%+v (%v)", plan, err)
	}

	// 次数用尽：一律不自动重试。
	for _, kind := range []FailureKind{FailureTransport, FailureProvider, FailureInternal} {
		plan, err = recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: kind, Attempt: 3})
		if err != nil || plan.Action != RecoveryNone {
			t.Fatalf("%s 次数用尽后必须不恢复：%+v (%v)", kind, plan, err)
		}
	}

	// 每次返回的动作都在闭集内。
	for _, kind := range []FailureKind{FailureTransport, FailureProvider, FailureBudget, FailurePolicy, FailureInternal, FailureUnknown} {
		plan, err := recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: kind, Attempt: 1})
		if err != nil {
			t.Fatalf("%s 规划失败：%v", kind, err)
		}
		if !closed[plan.Action] {
			t.Fatalf("%s 的动作 %q 不在闭集内", kind, plan.Action)
		}
	}

	// 调用错误：缺 run id、attempt 从 1 起、MaxAttempts 至少 1。
	if _, err := recovery.Plan(context.Background(), Failure{Kind: FailureTransport, Attempt: 1}); err == nil {
		t.Fatal("缺 run id 必须报错")
	}
	if _, err := recovery.Plan(context.Background(), Failure{RunID: "run-1", Kind: FailureTransport, Attempt: 0}); err == nil {
		t.Fatal("attempt 必须从 1 起")
	}
	if _, err := NewRecovery(RecoveryPolicy{MaxAttempts: 0}); err == nil {
		t.Fatal("MaxAttempts 小于 1 必须报错")
	}
}

// TestRecoveryOnlyPlansAndTouchesNoProcess 断言恢复层只规划不执行：实现文件不得 import
// 进程相关包（os/exec、syscall、os/signal），否则恢复动作会越过 console 层的进程治理。
func TestRecoveryOnlyPlansAndTouchesNoProcess(t *testing.T) {
	source, err := os.ReadFile("recovery.go")
	if err != nil {
		t.Fatalf("读取 recovery.go 失败：%v", err)
	}
	for _, forbidden := range []string{"os/exec", "syscall", "os/signal", "internal/app", "internal/service"} {
		if strings.Contains(string(source), `"`+forbidden+`"`) {
			t.Fatalf("recovery.go 不得 import %q（恢复只规划，不碰进程）", forbidden)
		}
	}
}

type stubAssembler struct{}

func (stubAssembler) Assemble(context.Context, AssembleInput) (AssembledContext, error) {
	return AssembledContext{}, nil
}

type stubAcceptance struct{}

func (stubAcceptance) Check(context.Context, RunResult) (Verdict, error) {
	return Verdict{Accepted: true}, nil
}

type stubRecovery struct{}

func (stubRecovery) Plan(context.Context, Failure) (RecoveryPlan, error) {
	return RecoveryPlan{Action: RecoveryNone, Reason: "budget exhausted"}, nil
}
