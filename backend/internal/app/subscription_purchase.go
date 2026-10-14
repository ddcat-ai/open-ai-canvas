package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// SubscriptionOrderView 是套餐购买下单的返回：0 元规格直接开通，付费规格返回支付参数。
type SubscriptionOrderView struct {
	// OrderKind：free（已直接开通）或 payment（需要完成支付）。
	OrderKind     string                `json:"orderKind"`
	Subscription  *SubscriptionView     `json:"subscription,omitempty"`
	Order         *PaymentOrderView     `json:"order,omitempty"`
	PlanMigration *PlanMigrationPayload `json:"-"`
}

// CreateSubscriptionOrder 套餐购买入口（方案 3.12/5.10）：
// 套餐/规格状态校验 → 限购校验 → 0 元直开（幂等）或生成 plan 支付订单复用现有收银流程。
func (s *Service) CreateSubscriptionOrder(ctx context.Context, actor *model.User, request CreatePaymentOrderRequest) (*SubscriptionOrderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	if err := s.RequireFeature(FeatureSubscriptions); err != nil {
		return nil, err
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if idempotencyKey == "" || len(idempotencyKey) > 120 {
		return nil, BadAuthRequest("支付幂等标识不能为空且不能超过 120 个字符")
	}
	specID := strings.TrimSpace(request.PlanSpecID)
	if specID == "" {
		return nil, BadAuthRequest("请选择套餐规格")
	}
	if existing, err := s.repo.PaymentOrderByIdempotency(actor.ID, idempotencyKey); err == nil {
		if existing.OrderKind != model.PaymentOrderKindPlan || existing.PlanSpecID != specID {
			return nil, NewAppError(http.StatusConflict, "支付幂等标识已用于不同的商品")
		}
		if existing.ProviderID == "free" {
			summary, err := s.MySubscriptionQuota(actor.ID)
			if err != nil {
				return nil, err
			}
			return &SubscriptionOrderView{OrderKind: "free", Subscription: summary.Subscription}, nil
		}
		if existing.ProviderID != strings.TrimSpace(request.ProviderID) {
			return nil, NewAppError(http.StatusConflict, "支付幂等标识已用于不同的支付渠道")
		}
		order := paymentOrderView(*existing)
		return &SubscriptionOrderView{OrderKind: "payment", Order: &order}, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	spec, err := s.repo.SubscriptionSpecByID(specID)
	if err != nil {
		return nil, BadAuthRequest("套餐规格不存在")
	}
	plan, err := s.repo.SubscriptionPlanByID(spec.PlanID)
	if err != nil {
		return nil, BadAuthRequest("套餐不存在")
	}
	if plan.Status != SubscriptionStatusOpen || spec.Status != SubscriptionStatusOpen {
		return nil, kernel.PlanNotPurchasable("该套餐或规格暂不可购买")
	}
	if err := s.enforcePlanPurchaseLimit(actor.ID, spec); err != nil {
		return nil, err
	}
	if spec.PriceFen <= 0 {
		return s.grantFreeSubscriptionOrder(actor, plan, spec, idempotencyKey)
	}
	order, err := s.CreatePaymentOrder(ctx, actor, CreatePaymentOrderRequest{
		ProviderID: strings.TrimSpace(request.ProviderID), IdempotencyKey: idempotencyKey, PlanSpecID: specID,
	})
	if err != nil {
		return nil, err
	}
	return &SubscriptionOrderView{OrderKind: "payment", Order: order}, nil
}

// enforcePlanPurchaseLimit 校验限购（方案 3.9）：按该用户对该规格的成功购买次数计，窗口四选一。
func (s *Service) enforcePlanPurchaseLimit(userID string, spec *model.SubscriptionPlanSpec) error {
	limitType := model.PurchaseLimitType(spec.PurchaseLimitType)
	if limitType == model.PurchaseLimitNone || limitType == "" || spec.PurchaseLimitCount <= 0 {
		return nil
	}
	var since *time.Time
	now := time.Now()
	switch limitType {
	case model.PurchaseLimitDaily:
		y, m, d := now.Date()
		start := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
		since = &start
	case model.PurchaseLimitMonthly:
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		since = &start
	case model.PurchaseLimitYearly:
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
		since = &start
	case model.PurchaseLimitTotal:
		// 全部历史。
	default:
		return BadAuthRequest("限购类型不合法")
	}
	count, err := s.repo.CountPlanPurchases(userID, spec.ID, since)
	if err != nil {
		return err
	}
	if count >= int64(spec.PurchaseLimitCount) {
		return kernel.PlanPurchaseLimitReached("该规格已达限购上限，暂时无法再次购买")
	}
	return nil
}

// grantFreeSubscriptionOrder 0 元规格直接开通：同一事务落一条 0 元 credited 订单（幂等键防重）+ 订阅发放。
func (s *Service) grantFreeSubscriptionOrder(actor *model.User, plan *model.SubscriptionPlan, spec *model.SubscriptionPlanSpec, idempotencyKey string) (*SubscriptionOrderView, error) {
	if existing, err := s.repo.PaymentOrderByIdempotency(actor.ID, idempotencyKey); err == nil {
		// 幂等：同一幂等键的 0 元开通直接返回已有订阅。
		if existing.OrderKind != model.PaymentOrderKindPlan || existing.PlanSpecID != spec.ID {
			return nil, NewAppError(http.StatusConflict, "支付幂等标识已用于不同的商品")
		}
		if existing.Status != model.PaymentOrderCredited {
			return nil, NewAppError(http.StatusConflict, "订单状态异常，请联系管理员")
		}
		summary, err := s.MySubscriptionQuota(actor.ID)
		if err != nil {
			return nil, err
		}
		s.invalidateSubscriptionBenefitsCache(actor.ID)
		return &SubscriptionOrderView{OrderKind: "free", Subscription: summary.Subscription}, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	validityDays := spec.ValidityDays
	if validityDays <= 0 {
		validityDays = 30
	}
	snapshot, err := plan.SnapshotJSON(spec)
	if err != nil {
		return nil, err
	}
	result, sub, err := s.repo.GrantFreeSubscription(actor.ID, repository.SubscriptionGrantRequest{
		PlanID: plan.ID, SpecID: spec.ID, Source: model.SubscriptionSourcePurchase,
		ValidityDays: validityDays, PlanSnapshotJSON: snapshot,
	}, idempotencyKey, plan.Name+" · "+spec.Name)
	if err != nil {
		return nil, subscriptionRepositoryError(err)
	}
	_ = result
	s.invalidateSubscriptionBenefitsCache(actor.ID)
	view := &SubscriptionView{
		ID: sub.ID, PlanID: sub.PlanID, PlanName: plan.Name, Tags: plan.Tags(),
		Status: string(sub.Status), Source: string(sub.Source), StartAt: sub.StartAt, ExpireAt: sub.ExpireAt,
		PriceFen: &spec.PriceFen, ValidityDays: &validityDays,
	}
	return &SubscriptionOrderView{OrderKind: "free", Subscription: view}, nil
}

// createPlanPaymentOrder 为套餐规格创建支付订单（复用现有渠道与回调链路）。
func (s *Service) createPlanPaymentOrder(ctx context.Context, actor *model.User, planSpecID string, providerID string, idempotencyKey string) (*PaymentOrderView, error) {
	// 幂等检查与充值订单共用唯一索引；不同商品复用同一幂等键返回冲突。
	if existing, err := s.repo.PaymentOrderByIdempotency(actor.ID, idempotencyKey); err == nil {
		if existing.OrderKind != model.PaymentOrderKindPlan || existing.PlanSpecID != planSpecID || existing.ProviderID != strings.TrimSpace(providerID) {
			return nil, NewAppError(http.StatusConflict, "支付幂等标识已用于不同的商品或支付渠道")
		}
		result := paymentOrderView(*existing)
		return &result, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	spec, err := s.repo.SubscriptionSpecByID(planSpecID)
	if err != nil {
		return nil, BadAuthRequest("套餐规格不存在")
	}
	plan, err := s.repo.SubscriptionPlanByID(spec.PlanID)
	if err != nil {
		return nil, BadAuthRequest("套餐不存在")
	}
	if plan.Status != SubscriptionStatusOpen || spec.Status != SubscriptionStatusOpen {
		return nil, kernel.PlanNotPurchasable("该套餐或规格暂不可购买")
	}
	if err := s.enforcePlanPurchaseLimit(actor.ID, spec); err != nil {
		return nil, err
	}
	if spec.PriceFen <= 0 {
		return nil, BadAuthRequest("免费套餐请通过套餐开通入口领取")
	}
	provider, ok := s.paymentRegistry.Get(strings.TrimSpace(providerID))
	if !ok {
		return nil, BadAuthRequest("未知支付渠道")
	}
	view, config, err := s.paymentProviderView(provider.Descriptor())
	if err != nil {
		return nil, err
	}
	if !view.Enabled || !view.Configured || config == nil {
		return nil, Forbidden("支付渠道未启用或尚未配置")
	}
	activeCount, err := s.repo.ActivePaymentOrderCount(actor.ID)
	if err != nil {
		return nil, err
	}
	if activeCount >= maxActivePaymentOrdersPerUser {
		return nil, NewAppError(http.StatusConflict, "未支付订单过多，请先完成或关闭已有订单")
	}
	now := time.Now()
	productName := plan.Name + " · " + spec.Name
	order := &model.PaymentOrder{
		ID: newID(), UserID: actor.ID, IdempotencyKey: idempotencyKey, MerchantOrderNo: newID(),
		OrderKind: model.PaymentOrderKindPlan, PlanSpecID: spec.ID, ProductID: plan.ID, ProductName: productName,
		ProviderID: provider.Descriptor().ID, PluginID: provider.Descriptor().PluginID,
		PluginVersion: provider.Descriptor().PluginVersion, ProviderConfigID: config.ID, ProviderConfigVersion: config.Version,
		AmountFen: spec.PriceFen, Currency: "CNY", CreditsMicrocredits: 0,
		Status: model.PaymentOrderCreated, CheckoutMode: provider.Descriptor().CheckoutMode,
		ExpiresAt: now.Add(time.Duration(config.CloseAfterMinutes) * time.Minute),
	}
	order, created, err := s.repo.CreatePaymentOrder(order)
	if err != nil {
		return nil, subscriptionRepositoryError(err)
	}
	if !created {
		result := paymentOrderView(*order)
		return &result, nil
	}
	values, err := s.decryptPaymentConfig(config)
	if err != nil {
		_ = s.repo.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, err
	}
	baseURL := strings.TrimRight(values["publicBaseUrl"], "/")
	checkout, err := provider.CreateOrder(ctx, values, payment.CreateRequest{
		MerchantOrderNo: order.MerchantOrderNo, Description: productName, AmountFen: order.AmountFen,
		Currency: order.Currency, ExpiresAt: order.ExpiresAt,
		NotifyURL: baseURL + "/api/payments/notify/" + url.PathEscape(order.ProviderID) + "/" + url.PathEscape(config.ID),
		ReturnURL: baseURL + "/api/payments/return/" + url.PathEscape(order.ProviderID) + "?orderId=" + url.QueryEscape(order.ID),
	})
	if err != nil {
		_ = s.repo.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, WrapAppError(http.StatusBadGateway, "支付渠道下单失败，请稍后重试", err)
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
