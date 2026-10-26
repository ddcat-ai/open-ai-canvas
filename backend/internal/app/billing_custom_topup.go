package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"context"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"

	"gorm.io/gorm"
)

const customTopupSettingKey = "billing.custom_topup"

// CustomTopupTier 以起始积分分档；DiscountPermille 为千分比，1000 表示原价。
type CustomTopupTier struct {
	MinCredits      int64 `json:"minCredits"`
	DiscountPermille int   `json:"discountPermille"`
}

type CustomTopupConfig struct {
	Enabled    bool              `json:"enabled"`
	MinCredits int64             `json:"minCredits"`
	MaxCredits int64             `json:"maxCredits"`
	Tiers      []CustomTopupTier `json:"tiers"`
}

func DefaultCustomTopupConfig() CustomTopupConfig {
	return CustomTopupConfig{
		Enabled:    true,
		MinCredits: 10,
		MaxCredits: 100000,
		Tiers: []CustomTopupTier{
			{MinCredits: 0, DiscountPermille: 1000},
			{MinCredits: 500, DiscountPermille: 950},
			{MinCredits: 2000, DiscountPermille: 900},
			{MinCredits: 10000, DiscountPermille: 850},
		},
	}
}

func normalizeCustomTopup(value CustomTopupConfig) CustomTopupConfig {
	defaults := DefaultCustomTopupConfig()
	if value.MinCredits <= 0 {
		value.MinCredits = defaults.MinCredits
	}
	if value.MaxCredits <= 0 || value.MaxCredits < value.MinCredits {
		value.MaxCredits = max(defaults.MaxCredits, value.MinCredits)
	}
	tiers := make([]CustomTopupTier, 0, len(value.Tiers))
	for _, tier := range value.Tiers {
		if tier.MinCredits < 0 || tier.DiscountPermille <= 0 || tier.DiscountPermille > 1000 {
			continue
		}
		tiers = append(tiers, tier)
	}
	if len(tiers) == 0 {
		tiers = defaults.Tiers
	}
	sort.Slice(tiers, func(i, j int) bool { return tiers[i].MinCredits < tiers[j].MinCredits })
	if tiers[0].MinCredits > 0 {
		tiers = append([]CustomTopupTier{{MinCredits: 0, DiscountPermille: 1000}}, tiers...)
	}
	value.Tiers = tiers
	return value
}

func (c CustomTopupConfig) priceFen(credits int64) (int64, error) {
	if credits < c.MinCredits || credits > c.MaxCredits {
		return 0, kernel.BadAuthRequest(fmt.Sprintf("自定义积分需在 %d 到 %d 之间", c.MinCredits, c.MaxCredits))
	}
	permille := int64(1000)
	for _, tier := range c.Tiers {
		if credits >= tier.MinCredits {
			permille = int64(tier.DiscountPermille)
		}
	}
	amountFen := credits * 100 * permille / 1000
	if amountFen < 100 {
		return 0, kernel.BadAuthRequest("自定义金额过低")
	}
	return amountFen, nil
}

func (s *Service) CustomTopupConfig() (CustomTopupConfig, error) {
	setting, err := s.repo.SystemSettingOptional(customTopupSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) || setting == nil {
		return DefaultCustomTopupConfig(), nil
	}
	if err != nil {
		return CustomTopupConfig{}, err
	}
	var value CustomTopupConfig
	if strings.TrimSpace(setting.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
			return DefaultCustomTopupConfig(), nil
		}
	}
	return normalizeCustomTopup(value), nil
}

func (s *Service) AdminCustomTopupConfig(actor *model.User) (CustomTopupConfig, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return CustomTopupConfig{}, err
	}
	return s.CustomTopupConfig()
}

func (s *Service) UpdateCustomTopupConfig(actor *model.User, value CustomTopupConfig) (CustomTopupConfig, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return CustomTopupConfig{}, err
	}
	value = normalizeCustomTopup(value)
	encoded, err := json.Marshal(value)
	if err != nil {
		return CustomTopupConfig{}, err
	}
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: customTopupSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}); err != nil {
		return CustomTopupConfig{}, err
	}
	return value, nil
}

func (s *Service) createCustomPaymentOrder(ctx context.Context, actor *model.User, credits int64, providerID, idempotencyKey string) (*PaymentOrderView, error) {
	if err := s.RequireFeature(FeatureCredits); err != nil {
		return nil, err
	}
	config, err := s.CustomTopupConfig()
	if err != nil {
		return nil, err
	}
	if !config.Enabled {
		return nil, BadAuthRequest("自定义充值暂未开放")
	}
	amountFen, err := config.priceFen(credits)
	if err != nil {
		return nil, err
	}
	providerID = strings.TrimSpace(providerID)
	if existing, err := s.repo.PaymentOrderByIdempotency(actor.ID, idempotencyKey); err == nil {
		if existing.OrderKind == model.PaymentOrderKindPlan || existing.ProductID != customTopupProductID || existing.ProviderID != providerID {
			return nil, NewAppError(409, "支付幂等标识已用于不同的商品或支付渠道")
		}
		view := paymentOrderView(*existing)
		return &view, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	provider, ok := s.paymentRegistry.Get(providerID)
	if !ok {
		return nil, BadAuthRequest("未知支付渠道")
	}
	viewConfig, configValue, err := s.paymentProviderView(provider.Descriptor())
	if err != nil {
		return nil, err
	}
	if !viewConfig.Enabled || !viewConfig.Configured || configValue == nil {
		return nil, Forbidden("支付渠道未启用或尚未配置")
	}
	activeCount, err := s.repo.ActivePaymentOrderCount(actor.ID)
	if err != nil {
		return nil, err
	}
	if activeCount >= maxActivePaymentOrdersPerUser {
		return nil, NewAppError(409, "未支付订单过多，请先完成或关闭已有订单")
	}
	now := time.Now()
	order := &model.PaymentOrder{
		ID: newID(), UserID: actor.ID, IdempotencyKey: idempotencyKey, MerchantOrderNo: newID(),
		ProductID: customTopupProductID, ProductName: fmt.Sprintf("自定义充值 · %d 积分", credits), ProductKind: model.TopupProductKindCredits,
		ProviderID: provider.Descriptor().ID, PluginID: provider.Descriptor().PluginID, PluginVersion: provider.Descriptor().PluginVersion,
		ProviderConfigID: configValue.ID, ProviderConfigVersion: configValue.Version,
		AmountFen: amountFen, Currency: "CNY", CreditsMicrocredits: credits * 1_000_000,
		Status: model.PaymentOrderCreated, CheckoutMode: provider.Descriptor().CheckoutMode,
		ExpiresAt: now.Add(time.Duration(configValue.CloseAfterMinutes) * time.Minute),
	}
	order, created, err := s.repo.CreatePaymentOrderDirect(order)
	if err != nil {
		return nil, err
	}
	if !created {
		view := paymentOrderView(*order)
		return &view, nil
	}
	values, err := s.decryptPaymentConfig(configValue)
	if err != nil {
		_ = s.repo.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, err
	}
	baseURL := strings.TrimRight(values["publicBaseUrl"], "/")
	checkout, err := provider.CreateOrder(ctx, values, payment.CreateRequest{
		MerchantOrderNo: order.MerchantOrderNo, Description: order.ProductName, AmountFen: order.AmountFen,
		Currency: order.Currency, ExpiresAt: order.ExpiresAt,
		NotifyURL: baseURL + "/api/payments/notify/" + url.PathEscape(order.ProviderID) + "/" + url.PathEscape(configValue.ID),
		ReturnURL: baseURL + "/api/payments/return/" + url.PathEscape(order.ProviderID) + "?orderId=" + url.QueryEscape(order.ID),
	})
	if err != nil {
		_ = s.repo.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, WrapAppError(502, "支付渠道下单失败，请稍后重试", err)
	}
	if err := s.repo.SetPaymentOrderCheckout(order.ID, checkout.Mode, checkout.Value, checkout.ExpiresAt); err != nil {
		_ = s.repo.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, err
	}
	order, err = s.repo.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	result := paymentOrderView(*order)
	return &result, nil
}

const customTopupProductID = "custom-topup"
