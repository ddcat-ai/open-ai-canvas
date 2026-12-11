package policy

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// RecoveryPolicy 是恢复策略配置。
type RecoveryPolicy struct {
	// MaxAttempts 是可恢复失败最多再试几次（从 1 起；小于 1 是配置错误）。
	MaxAttempts int
	// SessionAvailable 由宿主提供：这次失败是否有可续接的会话。它决定传输层失败是
	// Resume（从会话句柄续接）还是 Retry（重试同一请求）。nil 表示按无会话处理。
	SessionAvailable func(failure Failure) bool
}

// FailureRecovery 是 Recovery 的实现：按失败类别规划恢复动作。
//
// 恢复只规划、不执行：执行由 console 层（进程治理）负责。本类型不持有进程、不发信号、
// 不碰文件系统——它只回答"接下来该怎么办"，所以恢复决策可以被单独测试，也不会绕过
// 进程治理的不变量（杀前确认身份等）。
type FailureRecovery struct {
	policy RecoveryPolicy
}

// NewRecovery 校验策略并构造恢复规划器。
func NewRecovery(policy RecoveryPolicy) (*FailureRecovery, error) {
	if policy.MaxAttempts < 1 {
		return nil, fmt.Errorf("policy: recovery max attempts must be at least 1, got %d", policy.MaxAttempts)
	}
	return &FailureRecovery{policy: policy}, nil
}

// Plan 按失败原因给出恢复计划。返回的 Action 一定落在闭集内
// （Retry / Resume / Degrade / None）。
func (r *FailureRecovery) Plan(ctx context.Context, failure Failure) (RecoveryPlan, error) {
	if r == nil {
		return RecoveryPlan{}, errors.New("policy: recovery is not configured")
	}
	if err := contextErr(ctx); err != nil {
		return RecoveryPlan{}, err
	}
	if strings.TrimSpace(failure.RunID) == "" {
		return RecoveryPlan{}, errors.New("policy: recovery needs a run id")
	}
	if failure.Attempt < 1 {
		return RecoveryPlan{}, fmt.Errorf("policy: failure attempt must start at 1, got %d", failure.Attempt)
	}
	remaining := r.policy.MaxAttempts - (failure.Attempt - 1)
	switch failure.Kind {
	case FailureBudget:
		return noRecovery("预算耗尽：不自动重试，需用户决策"), nil
	case FailurePolicy:
		return noRecovery("策略拒绝（工具未授权或权限不足）：不自动重试"), nil
	case FailureUnknown:
		return noRecovery("失败无法分类：不自动重试"), nil
	case FailureProvider:
		if remaining < 1 {
			return noRecovery("上游已明确返回失败终态，且重试次数用尽：不自动重试"), nil
		}
		return RecoveryPlan{
			Action:      RecoveryDegrade,
			MaxAttempts: remaining,
			Reason:      "上游明确返回失败终态：重试同一请求无意义，降级（换模型或缩上下文）后再试",
		}, nil
	case FailureTransport:
		if remaining < 1 {
			return noRecovery("传输层失败且重试次数用尽：不自动重试"), nil
		}
		if r.sessionAvailable(failure) {
			return RecoveryPlan{
				Action:      RecoveryResume,
				MaxAttempts: remaining,
				Reason:      "传输层失败且有可续接会话：从会话句柄续接后重试",
			}, nil
		}
		return RecoveryPlan{Action: RecoveryRetry, MaxAttempts: remaining, Reason: "传输层失败：重试同一请求"}, nil
	case FailureInternal:
		if remaining < 1 {
			return noRecovery("内部错误且重试次数用尽：不自动重试"), nil
		}
		return RecoveryPlan{Action: RecoveryRetry, MaxAttempts: remaining, Reason: "内部错误：有限次重试"}, nil
	default:
		// 闭集之外的类别一律不自动重试：未分类失败被当成可重试是真实事故来源。
		return noRecovery(fmt.Sprintf("未知失败类别 %q：不自动重试", string(failure.Kind))), nil
	}
}

// sessionAvailable 询问宿主这次失败有没有可续接的会话。
func (r *FailureRecovery) sessionAvailable(failure Failure) bool {
	if r.policy.SessionAvailable == nil {
		return false
	}
	return r.policy.SessionAvailable(failure)
}

func noRecovery(reason string) RecoveryPlan {
	return RecoveryPlan{Action: RecoveryNone, Reason: reason}
}
