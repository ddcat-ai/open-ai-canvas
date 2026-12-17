package billing

// Noop 是无计费场景下的默认实现：所有计费动作都是空操作。
type Noop struct{}

// MarkBillingRunning 无计费场景，不标记任何订单。
func (Noop) MarkBillingRunning(orderID string) error { return nil }

// MarkBillingUncertain 无计费场景，不标记任何订单。
func (Noop) MarkBillingUncertain(orderID string, errorText string) error { return nil }

// RefundBilling 无计费场景，不退款。
func (Noop) RefundBilling(orderID string, errorText string) error { return nil }

// BillingFailureRequiresReview 无计费场景，不存在需要人工核对的费用。
func (Noop) BillingFailureRequiresReview(orderID string, taskID string, err error) bool {
	return false
}

// SettleBilling 无计费场景，不结算。
func (Noop) SettleBilling(orderID string, providerRequestID string) error { return nil }
