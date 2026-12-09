package billing

import (
	"regexp"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Credit 是真实计费实现，持有订单仓储。
type Credit struct {
	repo  Repository
	judge ErrorJudge
}

// NewCredit 用订单仓储与错误判定器装配真实计费实现。
func NewCredit(repo Repository, judge ErrorJudge) *Credit {
	return &Credit{repo: repo, judge: judge}
}

// MarkBillingRunning 把订单标记为运行中。
//
// 这是订单状态迁移，不是扣费动作：订单在预扣后进入上游调用阶段时标记为运行中。
func (c *Credit) MarkBillingRunning(orderID string) error {
	if orderID == "" {
		return nil
	}
	return c.repo.MarkBillingRunning(orderID)
}

// MarkBillingUncertain 把订单标记为「费用状态待核对」。
func (c *Credit) MarkBillingUncertain(orderID string, errorText string) error {
	if orderID == "" {
		return nil
	}
	return c.repo.MarkBillingUncertain(orderID, billingErrorText(errorText))
}

// RefundBilling 退回订单预扣。
func (c *Credit) RefundBilling(orderID string, errorText string) error {
	if orderID == "" {
		return nil
	}
	return c.repo.RefundBillingOrder(orderID, billingErrorText(errorText))
}

// SettleBilling 按实际用量结算订单。
func (c *Credit) SettleBilling(orderID string, providerRequestID string) error {
	if orderID == "" {
		return nil
	}
	return c.repo.SettleBillingOrder(orderID, providerRequestID)
}

// BillingFailureRequiresReview 判断这次失败是否需要人工核对费用。
//
// 语义与迁移前 internal/app 的 taskBillingCoordinator.BillingFailureRequiresReview 逐条对齐，
// 只是把 app 私有错误类型的判定换成注入的 ErrorJudge。
func (c *Credit) BillingFailureRequiresReview(orderID string, taskID string, err error) bool {
	if orderID == "" {
		return false
	}
	// 上游已明确返回失败终态时，原因里的 timeout、524 等字样是上游自述，不代表本地连接中断；
	// 是否仍有成功的计费调用照常由下面的订单和调用日志检查决定。
	if !c.isTerminalProviderError(err) && c.billingFailureUncertain(err) {
		return true
	}
	order, orderErr := c.repo.BillingOrder(orderID)
	if orderErr != nil || order == nil || order.Status == model.BillingStatusUncertain {
		return true
	}
	if order.BillingMode == "image_usage" && c.isProviderHTTPError(err) {
		return true
	}
	hasSuccessfulCall, logErr := c.repo.TaskHasSuccessfulBillableCall(taskID)
	return logErr != nil || hasSuccessfulCall
}

// isTerminalProviderError 判断错误是否为「上游已明确返回终态」。
//
// 判定器未注入时一律当作「非终态」：宁可多走一次费用核对，也不要漏掉待核对订单。
func (c *Credit) isTerminalProviderError(err error) bool {
	if c.judge == nil {
		return false
	}
	return c.judge.IsTerminalProviderError(err)
}

// isProviderHTTPError 判断错误是否为上游 HTTP 错误。
//
// 判定器未注入时当作「非上游 HTTP 错误」，后续交给成功计费调用检查收口。
func (c *Credit) isProviderHTTPError(err error) bool {
	if c.judge == nil {
		return false
	}
	return c.judge.IsProviderHTTPError(err)
}

// billingFailureUncertain 判断错误文本是否意味着「费用状态不确定」。
//
// 迁移前的实现先看路由派发状态不明（宿主私有错误类型，改由判定器给出），
// 再按错误文本标记匹配；判定器未注入时跳过第一项，文本标记仍然生效。
func (c *Credit) billingFailureUncertain(err error) bool {
	if err == nil {
		return false
	}
	if c.judge != nil && c.judge.IsRouteDispatchUncertain(err) {
		return true
	}
	return FailureUncertainText(err)
}

// FailureUncertainText 判断错误文本是否意味着「费用状态不确定」。
//
// 只看错误文本里的标记，不看宿主的私有错误类型，故可以在本包内独立实现。
// 宿主（app）保留同名判断时复用这个函数，让标记表只有这一份，
// 避免两个包各写一份而漂移。
func FailureUncertainText(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range billingFailureUncertainMarkers {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// billingFailureUncertainMarkers 是「费用状态不确定」的错误文本标记。
//
// 只依赖文本，不依赖宿主的私有错误类型，故留在本包。
var billingFailureUncertainMarkers = []string{
	"524",
	"timeout",
	"超时",
	"deadline exceeded",
	"context canceled",
	"connection reset",
	"unexpected eof",
	"broken pipe",
}

// billingErrorTextLimit 是写入计费订单的失败原因长度上限，与迁移前一致。
const billingErrorTextLimit = 1000

const (
	// 用户可见文本（任务错误、退款原因、积分流水备注）会随 API 回传到浏览器，
	// 不能出现上游地址。占位符与 app 包的用户可见文案约定保持一致，
	// 避免同一句话在后台与前端出现两种措辞。
	upstreamAddressLinkPlaceholder = "[链接已隐藏]"
	upstreamAddressHostPlaceholder = "[地址已隐藏]"
)

var (
	// upstreamAddressURL 与 app 包的 providerErrorURL 同正则：隐藏 http/https 链接。
	upstreamAddressURL = regexp.MustCompile(`(?i)https?://[^\s<>"'，。；）]+`)
	// 网络错误的地址常以 dial/read/write tcp <addr> 形式出现，保留动词前缀，
	// 前端据此继续把这条失败归类成网络异常。
	upstreamNetworkOperation = regexp.MustCompile(`(?i)\b(?:dial|read|write|proxyconnect)\s+tcp\s+\S+`)
	upstreamIPv4Address      = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`)
)

// billingErrorText 生成写入计费订单的失败原因文本。
//
// 订单失败原因会回传浏览器，不能出现上游地址，所以先脱敏再截断；
// 截断上限与迁移前一致（订单 Error 字段长度为 1000）。
func billingErrorText(errorText string) string {
	return kernel.TruncateRunes(redactUpstreamAddress(errorText), billingErrorTextLimit)
}

// redactUpstreamAddress 隐藏文本里的上游 URL、IP 和网络操作地址。
//
// 与 app 包的 redactUpstreamAddress 语义等价：同样的正则、同样的占位符、
// 同样的替换顺序（URL → 网络操作 → IPv4）。放在本包是为了让 billing 不依赖 app。
func redactUpstreamAddress(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	text = upstreamAddressURL.ReplaceAllString(text, upstreamAddressLinkPlaceholder)
	text = upstreamNetworkOperation.ReplaceAllStringFunc(text, func(match string) string {
		fields := strings.Fields(match)
		if len(fields) >= 2 {
			return fields[0] + " " + fields[1] + " " + upstreamAddressHostPlaceholder + ":"
		}
		return upstreamAddressHostPlaceholder
	})
	return upstreamIPv4Address.ReplaceAllString(text, upstreamAddressHostPlaceholder)
}
