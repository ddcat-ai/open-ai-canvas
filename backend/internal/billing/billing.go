// Package billing 定义可插拔计费切面。
//
// 切面形态（全局统一）：接口 + Noop 默认实现 + 宿主装配点。
// 宿主（app）持有实现并按「是否有计费场景」选实现；本包不认识 app 的任何类型。
package billing

import "yingce/backend/internal/model"

// Aspect 是计费切面的稳定面：宿主只依赖这个接口，不依赖具体实现。
//
// 方法集与迁移前 internal/app 的 taskBillingLifecycle 逐字一致，调用点零改动。
type Aspect interface {
	// MarkBillingRunning 把订单标记为运行中。
	MarkBillingRunning(orderID string) error
	// MarkBillingUncertain 把订单标记为「费用状态待核对」。
	MarkBillingUncertain(orderID string, errorText string) error
	// RefundBilling 退回订单预扣。
	RefundBilling(orderID string, errorText string) error
	// BillingFailureRequiresReview 判断这次失败是否需要人工核对费用。
	BillingFailureRequiresReview(orderID string, taskID string, err error) bool
	// SettleBilling 按实际用量结算订单。
	SettleBilling(orderID string, providerRequestID string) error
}

// Repository 是切面实现依赖的持久化能力。
//
// 方法集与迁移前 internal/app 的 taskBillingRepository 逐字一致；billing.Repository
// 的方法集与 repository.Repository 的对应方法一致（可直接赋值）。
type Repository interface {
	MarkBillingRunning(orderID string) error
	SettleBillingOrder(orderID string, providerRequestID string) error
	RestoreRefundedBillingOrder(orderID string, providerRequestID string) error
	RefundBillingOrder(orderID string, errorText string) error
	MarkBillingUncertain(orderID string, errorText string) error
	BillingOrder(orderID string) (*model.BillingOrder, error)
	TaskHasSuccessfulBillableCall(taskID string) (bool, error)
}

// Order 描述一次计费场景。宿主用订单是否存在决定走 Credit 还是 Noop：
// 没有订单就没有计费场景（创建任务时积分开关关闭 → 订单为 nil → 无需计费动作）。
//
// 这两个字段对应迁移前 task_billing.go 中「orderID == "" 就直接返回」那层语义。
type Order struct {
	// ID 是计费订单 ID；空表示本次没有计费场景。
	ID string
	// TaskID 是任务 ID，仅 BillingFailureRequiresReview 需要。
	TaskID string
}

// Select 按「是否存在计费场景」选择切面实现：
// order.ID 为空 → Noop（无计费场景，走正常业务流程）；
// order.ID 非空 → credit（真实计费动作）。
//
// 语义与迁移前完全一致：迁移前每个方法开头都有 orderID == "" 的短路，
// 无订单时不做任何计费动作，且不报错。
func Select(credit Aspect, order Order) Aspect {
	if order.ID == "" {
		return Noop{}
	}
	return credit
}

// ErrorJudge 判断一次失败是否意味着「费用状态不确定」。
//
// 判定所需的类型在宿主侧（app 的 provider 私有错误类型），本包不能引用，
// 故由宿主实现这个接口注入。
type ErrorJudge interface {
	// IsTerminalProviderError 判断错误是否为「上游已明确返回终态」
	// （声明式协议的明确失败/取消终态）。这类错误不意味着费用状态不明。
	IsTerminalProviderError(err error) bool
	// IsProviderHTTPError 判断错误是否为上游 HTTP 错误。
	IsProviderHTTPError(err error) bool
	// IsRouteDispatchUncertain 判断错误是否为「路由派发状态不明」。
	IsRouteDispatchUncertain(err error) bool
}
