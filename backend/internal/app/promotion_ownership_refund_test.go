package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// Before the ownership refactor a refund only required the binding to exist;
// an order settled before the binding was refunded normally with 0 commission
// reversal. The history-based check must keep that behaviour.
func TestPromotionRefundBeforeBindingStillRefundsWithZeroCommission(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	// Settlement fixture binds at start; this order settled one hour earlier.
	settlementOrder(t, f, "pre-binding", start.Add(-time.Hour), 2_000_000, nil)
	before := f.account(t, "customer")
	ref, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "pre-binding", "pre-binding-refund", "partial", 1_000_000, now)
	if err != nil {
		t.Fatalf("refund before binding rejected: %v", err)
	}
	if ref.CommissionNumerator != "0" || ref.CalculationPending {
		t.Fatalf("refund before binding reversed commission: %+v", ref)
	}
	if after := f.account(t, "customer"); after.AvailableMicrocredits-before.AvailableMicrocredits != 1_000_000 {
		t.Fatalf("customer not refunded: %d -> %d", before.AvailableMicrocredits, after.AvailableMicrocredits)
	}
}

func TestPromotionRefundUnsettledOrderKeepsOriginalError(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	settlementOrder(t, f, "reserved", start.Add(time.Hour), 2_000_000, func(o *model.BillingOrder) {
		o.Status = model.BillingStatusReserved
		o.SettledAt = nil
	})
	_, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "reserved", "reserved-refund", "partial", 1_000_000, now)
	if err == nil || err.Error() != "退款超出剩余实际扣款或订单未完成" {
		t.Fatalf("unsettled refund error = %v, want 退款超出剩余实际扣款或订单未完成", err)
	}
}
