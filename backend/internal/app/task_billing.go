package app

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

// BillingAspect 是计费切面的稳定面（实现见 internal/billing）。
//
// 宿主只依赖这个接口；具体用哪一个实现由装配点决定：
// 有计费场景走真实实现，没有计费场景走 Noop。
type BillingAspect = billing.Aspect

// taskBillingCoordinator 只负责任务生命周期中的计费状态迁移和核对策略。
//
// 兑换码、充值和管理员人工核对仍属于 finance service；这里收敛的是任务
// 从排队、上游调用到终态这一条链路，避免 worker、provider 和终态协调器
// 各自决定如何退款或进入待核对。
//
// 计费动作本身委托给 internal/billing 的切面：有计费订单走真实实现，
// 没有订单走 Noop（走正常业务流程）。
type taskBillingCoordinator struct {
	repo   billing.Repository
	aspect billing.Aspect
}

var (
	// errTaskBillingReview 表示订单状态已经不能由重试流程安全推断，必须先完成费用核对。
	errTaskBillingReview = errors.New("task billing order requires review")
)

func newTaskBillingCoordinator(repo billing.Repository) *taskBillingCoordinator {
	return newTaskBillingCoordinatorWithAspect(repo, billing.NewCredit(repo, providerErrorJudge{}))
}

func newTaskBillingCoordinatorWithAspect(repo billing.Repository, aspect billing.Aspect) *taskBillingCoordinator {
	return &taskBillingCoordinator{repo: repo, aspect: aspect}
}

// aspectFor 返回本次计费动作应使用的切面实现：
// 有计费订单 → 真实实现；没有订单（积分开关关闭 → 不建单）→ Noop。
//
// 按次选择而不是按开关在启动时装配：积分开关是运行期开关，
// 开关中途打开时已存在的订单仍然要结算/退款。
func (c *taskBillingCoordinator) aspectFor(orderID string) billing.Aspect {
	return billing.Select(c.aspect, billing.Order{ID: orderID})
}

// providerErrorJudge 把 app 的 provider 私有错误类型判定暴露给计费切面。
//
// 计费切面不认识 app 的错误类型，故由宿主在这里注入判定；
// 三个判定与迁移前 taskBillingCoordinator 的 errors.As 判定逐字等价。
type providerErrorJudge struct{}

// IsTerminalProviderError 判断错误是否为「上游已明确返回终态」。
func (providerErrorJudge) IsTerminalProviderError(err error) bool {
	var terminal providerTaskTerminalError
	return errors.As(err, &terminal)
}

// IsProviderHTTPError 判断错误是否为上游 HTTP 错误。
func (providerErrorJudge) IsProviderHTTPError(err error) bool {
	var upstream providerHTTPError
	return errors.As(err, &upstream)
}

// IsRouteDispatchUncertain 判断错误是否为「路由派发状态不明」。
func (providerErrorJudge) IsRouteDispatchUncertain(err error) bool {
	return isRouteDispatchUncertain(err)
}

func (c *taskBillingCoordinator) MarkBillingRunning(orderID string) error {
	return c.aspectFor(orderID).MarkBillingRunning(orderID)
}

func (c *taskBillingCoordinator) SettleBilling(orderID string, providerRequestID string) error {
	return c.aspectFor(orderID).SettleBilling(orderID, providerRequestID)
}

func (c *taskBillingCoordinator) RefundBilling(orderID string, errorText string) error {
	return c.aspectFor(orderID).RefundBilling(orderID, errorText)
}

func (c *taskBillingCoordinator) MarkBillingUncertain(orderID string, errorText string) error {
	return c.aspectFor(orderID).MarkBillingUncertain(orderID, errorText)
}

func (c *taskBillingCoordinator) BillingOrder(orderID string) (*model.BillingOrder, error) {
	if orderID == "" {
		return nil, nil
	}
	return c.repo.BillingOrder(orderID)
}

func (c *taskBillingCoordinator) SettleBillingWithAudioDuration(orderID string, providerRequestID string, durationMs int64) error {
	if orderID == "" {
		return nil
	}
	if repo, ok := c.repo.(interface {
		SettleBillingOrderWithAudioDuration(string, string, int64) error
	}); ok {
		return repo.SettleBillingOrderWithAudioDuration(orderID, providerRequestID, durationMs)
	}
	return c.repo.SettleBillingOrder(orderID, providerRequestID)
}

func (c *taskBillingCoordinator) RestoreRefundedBilling(orderID string, providerRequestID string) error {
	if orderID == "" {
		return nil
	}
	return c.repo.RestoreRefundedBillingOrder(orderID, providerRequestID)
}

// CheckRetryEligibility 收敛失败/取消任务重试前的计费状态校验。
//
// 计费订单读取失败不能被当作“没有待核对订单”继续放行，否则重试可能重复扣费。
// 只有明确读到订单且订单不是 uncertain 时，才允许进入后续的重新计费流程。
func (c *taskBillingCoordinator) CheckRetryEligibility(orderID string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	order, err := c.repo.BillingOrder(orderID)
	if err != nil {
		return fmt.Errorf("读取任务计费订单失败：%w", err)
	}
	if order == nil {
		return fmt.Errorf("任务计费订单不存在：%s", orderID)
	}
	if order.Status == model.BillingStatusUncertain {
		return errTaskBillingReview
	}
	return nil
}

func (c *taskBillingCoordinator) BillingFailureRequiresReview(orderID string, taskID string, err error) bool {
	return c.aspectFor(orderID).BillingFailureRequiresReview(orderID, taskID, err)
}

// billingFailureUncertain 判断错误文本是否意味着「费用状态不确定」。
//
// 费用状态的权威判定已迁到 internal/billing（切面实现内部使用）；
// 这里保留同名薄封装，供本包内对错误分类的断言继续复用同一套标记，
// 标记表只有 internal/billing 一份，避免两个包各写一份而漂移。
func billingFailureUncertain(err error) bool {
	if err == nil {
		return false
	}
	if isRouteDispatchUncertain(err) {
		return true
	}
	return billing.FailureUncertainText(err)
}
