package policy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/agent/contract"
)

// 三态取值：宿主把 Verdict 写回事件流时用它们，判据按这三个值区分。
const (
	// VerdictAccepted 表示结果达标可交付。
	VerdictAccepted = "accepted"
	// VerdictNeedsReview 表示结果不确定，需要人工确认（不是拒绝）。
	VerdictNeedsReview = "needs_review"
	// VerdictRejected 表示结果不达标。
	VerdictRejected = "rejected"
)

// State 把 Verdict 收敛成三态取值。
//
// Accepted 与 NeedsReview 同时为真是不合法组合（既达标又不确定）；按保守口径收敛成
// needs_review，Valid() 会把这种组合报出来，调用方据此发现自己写错了判定。
func (v Verdict) State() string {
	switch {
	case v.Accepted && v.NeedsReview:
		return VerdictNeedsReview
	case v.Accepted:
		return VerdictAccepted
	case v.NeedsReview:
		return VerdictNeedsReview
	default:
		return VerdictRejected
	}
}

// Valid 返回三态取值是否合法（Accepted 与 NeedsReview 不同时为真）。
func (v Verdict) Valid() bool { return !v.Accepted || !v.NeedsReview }

// EventAcceptance 是 Acceptance 的实现：按事件流与结果给 Verdict。
//
// 验收是策略判断，不是执行：它不重跑、不改写结果，只给结论与理由。判定只看事件流与
// 结果摘要，不看"运行自己说成功没有"——声明成功但没有任何产出证据的结果会被拒绝。
type EventAcceptance struct{}

// NewAcceptance 构造验收器。
func NewAcceptance() *EventAcceptance { return &EventAcceptance{} }

// evidence 是从事件流里读出的判定依据。
type evidence struct {
	output                 bool
	settled                bool
	errors                 int
	toolValidationFailures int
	approvalWait           bool
}

// Check 判定结果。Rejected 时 Reason 必须能直接展示给用户。
func (a *EventAcceptance) Check(ctx context.Context, result RunResult) (Verdict, error) {
	if a == nil {
		return Verdict{}, errors.New("policy: acceptance is not configured")
	}
	if err := contextErr(ctx); err != nil {
		return Verdict{}, err
	}
	if strings.TrimSpace(result.RunID) == "" {
		return Verdict{}, errors.New("policy: acceptance needs a run id")
	}
	if !result.Success {
		return Verdict{Reason: rejectedReason(result.Error)}, nil
	}
	facts := scanEvents(result.Events)
	switch {
	case !facts.output && !facts.settled:
		return Verdict{Reason: "运行声明成功，但事件流里没有任何助手输出或收尾事件"}, nil
	case facts.errors > 0:
		return Verdict{NeedsReview: true, Reason: fmt.Sprintf("运行成功，但事件流里有 %d 个错误事件，需要人工确认", facts.errors)}, nil
	case facts.toolValidationFailures > 0:
		return Verdict{NeedsReview: true, Reason: fmt.Sprintf("运行成功，但有 %d 次工具参数校验失败，需要人工确认", facts.toolValidationFailures)}, nil
	case facts.approvalWait:
		return Verdict{NeedsReview: true, Reason: "运行成功，但事件流停在审批等待，需要人工确认"}, nil
	default:
		return Verdict{Accepted: true, Reason: "助手输出与收尾事件齐备"}, nil
	}
}

// scanEvents 把事件流收敛成判定依据：错误类事件、审批等待、工具校验失败与产出证据。
func scanEvents(events []contract.Event) evidence {
	facts := evidence{}
	for _, event := range events {
		switch event.Kind {
		case contract.EventMessageEnd:
			facts.output = true
		case contract.EventSettled:
			facts.settled = true
		case contract.EventError, contract.EventRuntimeError, contract.EventBridgeError:
			facts.errors++
		case contract.EventToolValidationFailed:
			facts.toolValidationFailures++
		case contract.EventApprovalWait:
			facts.approvalWait = true
		}
	}
	return facts
}

// rejectedReason 把失败原因收敛成可直接展示的理由：失败却没有原因是不能接受的
// （用户只会看到"失败了"，无法判断发生了什么）。
func rejectedReason(message string) string {
	if trimmed := strings.TrimSpace(message); trimmed != "" {
		return trimmed
	}
	return "运行失败，但没有给出失败原因"
}
