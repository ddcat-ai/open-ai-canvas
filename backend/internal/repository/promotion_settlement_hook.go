package repository

import (
	"time"

	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Snapshot the cost and settlement instant for either wallet. Attribution is resolved separately.
func promotionSettlementFields(order model.BillingOrder, settledAt time.Time, usage *BillingUsage) map[string]any {
	fields := map[string]any{"settled_at_ns": settledAt.UnixNano()}
	if cost := promotionSettledCost(order, usage); cost != nil {
		fields["settled_cost_microcredits"] = *cost
	}
	return fields
}

// promotionSettledCost 复用与 app.billingCreditCost 相同的口径，额外覆盖本次结算
// 才写入的真实用量（调用方的 updates 里有、order 上还没有的 token 与时长）。
func promotionSettledCost(order model.BillingOrder, usage *BillingUsage) *int64 {
	if !order.CostPricing.Configured {
		return nil
	}
	if usage != nil {
		order.InputTokens = usage.InputTokens
		order.OutputTokens = usage.OutputTokens
		order.CachedTokens = usage.CachedTokens
		order.CacheWriteTokens = usage.CacheWriteTokens
		order.UsageAvailable = true
	}
	order.Status = model.BillingStatusSettled
	cost := order.CostPricing
	var amount int64
	var err error
	switch order.CostBillingMode {
	case imagebilling.Mode:
		amount, err = imagebilling.Amount(cost.ImagePricing, order.ImageUsage, 10_000)
	case "fixed_request", "per_second":
		quantity := order.CostQuantity
		if quantity <= 0 || cost.UnitPriceMicrocredits < 0 || cost.UnitPriceMicrocredits > (1<<63-1)/quantity {
			return nil
		}
		amount = cost.UnitPriceMicrocredits * quantity
	case "token":
		input, output, cached, cacheWrite := order.InputTokens, order.OutputTokens, order.CachedTokens, order.CacheWriteTokens
		if !order.UsageAvailable {
			if order.Capability != "video" || order.CostVideoFormulaTokens <= 0 {
				return nil
			}
			input, cached, cacheWrite, output = 0, 0, 0, order.CostVideoFormulaTokens
		}
		amount, err = kernel.TokenBillingAmount(10_000,
			kernel.TokenBillingTerm{Tokens: max(0, input-cached-cacheWrite), PriceMicrocredits: cost.InputTokenPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: output, PriceMicrocredits: cost.OutputTokenPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: cached, PriceMicrocredits: cost.CachedTokenPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: cacheWrite, PriceMicrocredits: cost.CacheWriteTokenPriceMicrocredits},
		)
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	return &amount
}

// applyPromotionSettlement 把推广记账字段并进一次结算更新。

func applyPromotionSettlement(order model.BillingOrder, settledAt time.Time, usage *BillingUsage, updates map[string]any) map[string]any {
	if quantity, ok := updates["cost_quantity"].(int64); ok {
		order.CostQuantity = quantity
	}
	for key, value := range promotionSettlementFields(order, settledAt, usage) {
		updates[key] = value
	}
	return updates
}
