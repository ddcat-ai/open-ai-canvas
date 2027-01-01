package app

import (
	"encoding/json"
	"strconv"
	"yingce/backend/internal/model"
)

// The JSON boundary is an allowlist: future model fields never leak to L2.
func (v PromotionStatementView) MarshalJSON() ([]byte, error) {
	type full PromotionStatementView
	if !v.level2 {
		return json.Marshal(full(v))
	}
	return json.Marshal(map[string]any{
		"id": v.ID, "month": v.Month, "status": v.Status, "version": v.Version,
		"consumptionMicrocredits": strconv.FormatInt(v.ConsumptionMicrocredits, 10), "orderCount": v.OrderCount,
		"commissionYuan": v.CommissionYuan, "adjustmentYuan": v.AdjustmentYuan, "carryInYuan": v.CarryInYuan, "carryOutYuan": v.CarryOutYuan,
		"payableCents": strconv.FormatInt(v.PayableCents, 10), "paidCents": strconv.FormatInt(v.PaidCents, 10),
		"cutoffAt": v.CutoffAt, "calculatedAt": v.CalculatedAt, "approvedAt": v.ApprovedAt, "paidAt": v.PaidAt,
		"pendingOrderCount": v.PendingOrderCount, "hasPaymentProof": v.HasPaymentProof,
	})
}
func (v PromotionSummaryView) MarshalJSON() ([]byte, error) {
	type full PromotionSummaryView
	role := v.Role
	if role == "" {
		role = model.PromotionSummaryRoleDirect
	}
	if !v.level2 {
		return json.Marshal(struct {
			full
			Role string `json:"role"`
		}{full(v), role})
	}
	return json.Marshal(map[string]any{"id": v.ID, "customerLabel": v.CustomerLabel, "microcredits": strconv.FormatInt(v.Microcredits, 10), "orderCount": v.OrderCount, "commissionYuan": v.CommissionYuan, "pending": v.CapState == "pending_cost", "effectiveRateBasisPoints": v.RateBasisPoints})
}
func (v PromotionRefundView) MarshalJSON() ([]byte, error) {
	type full PromotionRefundView
	if !v.level2 {
		return json.Marshal(full(v))
	}
	return json.Marshal(map[string]any{"id": v.ID, "month": v.Month, "originalMonth": v.OriginalMonth, "customerLabel": v.CustomerLabel, "microcredits": strconv.FormatInt(v.Microcredits, 10), "commissionYuan": v.CommissionYuan, "calculationPending": v.CalculationPending, "included": v.Included, "createdAt": v.CreatedAt})
}
func (s *Service) promotionLimitedView(actor *model.User) (bool, error) {
	if err := requireActiveUser(actor); err != nil {
		return false, err
	}
	if s.RequireAdmin(actor) == nil {
		return false, nil
	}
	p, err := s.repo.PromotionPartner(actor.ID)
	if err != nil {
		return false, err
	}
	return p.Level == 2, nil
}
