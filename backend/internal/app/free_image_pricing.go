package app

import (
	"time"

	"yingce/backend/internal/model"
)

func logicalImagePromotion(access *userGroupAccess, logical model.LogicalModel, capability string, at time.Time) (bool, *time.Time) {
	if capability != "image" || logical.Capability != "image" {
		return false, nil
	}
	return access.imagePromotionAt(logical.ID, "", at)
}

func channelImagePromotion(access *userGroupAccess, capability, channelModelID string, at time.Time) (bool, *time.Time) {
	if capability != "image" {
		return false, nil
	}
	return access.imagePromotionAt("", channelModelID, at)
}

// Preserve the usage contract and pixel bounds while isolating sale prices from provider cost and shared catalog data.
func freeImagePricing(p *model.ImagePricing) *model.ImagePricing {
	if p == nil {
		return nil
	}
	copy := *p
	copy.InputPriceMicrocredits = 0
	copy.OutputTiers = append([]model.ImagePriceTier(nil), p.OutputTiers...)
	for i := range copy.OutputTiers {
		copy.OutputTiers[i].UnitPriceMicrocredits = 0
	}
	return &copy
}

func applyGroupFreeImage(order *model.BillingOrder) {
	order.GroupFreeImage = true
	order.UnitPriceMicrocredits = 0
	order.ImagePricing = freeImagePricing(order.ImagePricing)
	order.AmountMicrocredits = 0
	order.ReservedAmountMicrocredits = 0
	order.ChargeLimitSet = true
	order.ChargeLimitMicrocredits = 0
}

func (quote *LogicalModelQuote) applyImagePromotion(active bool, next *time.Time) {
	quote.NextPriceChangeAt = next
	if active {
		quote.AmountMicrocredits = 0
		quote.Estimated = false
	}
}

func (item *PublicLogicalModel) applyGroupFreeImage() {
	item.DisplayPrice, item.PriceLabel = new(int64), "限时免费"
	item.UnitPriceMicrocredits = 0
	item.ImagePricing = freeImagePricing(item.ImagePricing)
	for i := range item.PriceTiers {
		tier := &item.PriceTiers[i]
		tier.UnitPriceMicrocredits = 0
		tier.ImagePricing = freeImagePricing(tier.ImagePricing)
	}
}
