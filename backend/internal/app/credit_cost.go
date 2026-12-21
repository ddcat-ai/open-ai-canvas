package app

import (
	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func validateCreditCostPricing(capability, billingMode string, cost model.CreditCostPricing) error {
	if cost.Configured && billingMode == imagebilling.Mode {
		if capability != "image" {
			return BadAuthRequest("图片用量成本仅适用于图片模型")
		}
		if err := imagebilling.Validate(cost.ImagePricing); err != nil {
			return BadAuthRequest(err.Error())
		}
	}
	for _, price := range []int64{cost.UnitPriceMicrocredits, cost.InputTokenPriceMicrocredits, cost.OutputTokenPriceMicrocredits, cost.CachedTokenPriceMicrocredits, cost.CacheWriteTokenPriceMicrocredits, cost.ReferenceVideoUnitPriceMicrocredits, cost.ReferenceVideoOutputTokenPriceMicrocredits} {
		if price < 0 || price > 1_000_000_000_000 {
			return BadAuthRequest("积分成本价必须在 0 到 1000000 积分之间")
		}
	}
	if !cost.Configured {
		return nil
	}
	if billingMode != "token" {
		capability = ""
	}
	return validateTokenPrices(capability, cost.InputTokenPriceMicrocredits, cost.OutputTokenPriceMicrocredits, cost.CachedTokenPriceMicrocredits, cost.CacheWriteTokenPriceMicrocredits)
}

// 统一售价与渠道的计费方式可以不同。首次下单和换线都只在成本副本上使用实测时长。
func snapshotUnifiedCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate tokenBillingEstimate) error {
	if order.Capability == "video" && (order.BillingMode == "token" || order.BillingMode == "per_second") &&
		tier != nil && tier.CostPricing.Configured && estimate.ReferenceVideos.Count > 0 {
		switch tier.BillingMode {
		case "per_second":
			millis, _, err := estimate.ReferenceVideos.perSecondMillis()
			if err != nil {
				return err
			}
			estimate.ReferenceVideos.RecordedMillis = millis
		case "token":
			measured, err := measureSplitVideoTokens(estimate)
			if err != nil {
				return err
			}
			estimate = measured
		}
	}
	snapshotCreditCost(order, tier, quantity, estimate)
	return nil
}

func snapshotCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate tokenBillingEstimate) {
	if tier == nil {
		return
	}
	order.CostPricing = tier.CostPricing
	order.CostBillingMode = tier.BillingMode
	order.CostQuantity = 1
	if tier.BillingMode == "per_second" {
		order.CostQuantity = quantity
		if millis := estimate.ReferenceVideos.RecordedMillis; millis > 0 {
			order.CostVideoInputSeconds = 1 + (millis-1)/1000
		}
	}
	if tier.BillingMode == "token" && estimate.Video != nil {
		order.CostVideoFormulaTokens = estimate.Video.FormulaTokens
		order.CostVideoInputFormulaTokens = estimate.Video.InputFormulaTokens
	}
}

// 成本使用下单快照和真实用量，不套用销售倍率或用户扣费上限。
// 未结算、未配置或无法确定用量时不编造金额，历史订单也不反查当前价格。
func billingCreditCost(order model.BillingOrder) (*int64, error) {
	if !order.CostPricing.Configured || order.Status != model.BillingStatusSettled {
		return nil, nil
	}
	cost := order.CostPricing
	var amount int64
	var err error
	switch order.CostBillingMode {
	case imagebilling.Mode:
		amount, err = imagebilling.Amount(cost.ImagePricing, order.ImageUsage, 10_000)
	case "per_second":
		if order.CostVideoInputSeconds == 0 {
			amount, err = creditAmount(cost.UnitPriceMicrocredits, order.CostQuantity, 10_000)
			break
		}
		amount, err = kernel.VideoSecondsAmount(order.CostVideoInputSeconds, order.CostQuantity, cost.ReferenceVideoUnitPriceMicrocredits, cost.UnitPriceMicrocredits, 10_000)
	case "fixed_request":
		amount, err = creditAmount(cost.UnitPriceMicrocredits, order.CostQuantity, 10_000)
	case "token":
		input, output, cached, cacheWrite := order.InputTokens, order.OutputTokens, order.CachedTokens, order.CacheWriteTokens
		if order.CostVideoUsageSource != "" || order.CostVideoInputFormulaTokens > 0 {
			if order.CostVideoUsageSource != "" {
				input, output = order.CostVideoInputTokens, order.CostVideoOutputTokens
			} else if !order.UsageAvailable || (order.VideoInputFormulaTokens == 0 && order.InputTokens == 0) {
				input = order.CostVideoInputFormulaTokens
				output = order.CostVideoFormulaTokens - input
			}
			amount, err = kernel.TokenBillingAmount(10_000,
				kernel.TokenBillingTerm{Tokens: input, PriceMicrocredits: cost.ReferenceVideoOutputTokenPriceMicrocredits},
				kernel.TokenBillingTerm{Tokens: output, PriceMicrocredits: cost.OutputTokenPriceMicrocredits})
			break
		}
		if !order.UsageAvailable {
			if order.Capability != "video" || order.CostVideoFormulaTokens <= 0 {
				return nil, nil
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
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &amount, nil
}
