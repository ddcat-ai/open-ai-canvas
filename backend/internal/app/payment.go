package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

const (
	maxActivePaymentOrdersPerUser = 5
	maxTopupCreditsMicrocredits   = int64(1_000_000_000) * CreditScale
)

type PaymentProviderView struct {
	ID                string `json:"id"`
	PluginID          string `json:"pluginId"`
	Name              string `json:"name"`
	Icon              string `json:"icon"`
	CheckoutMode      string `json:"checkoutMode"`
	Enabled           bool   `json:"enabled"`
	PluginEnabled     bool   `json:"pluginEnabled"`
	Configured        bool   `json:"configured"`
	CloseAfterMinutes int    `json:"closeAfterMinutes"`
	// SettlementCurrency 和 Methods 只在用户端渠道列表中返回。
	SettlementCurrency string              `json:"settlementCurrency,omitempty"`
	Methods            []PaymentMethodView `json:"methods,omitempty"`
}

// PaymentMethodView 是渠道内可选的支付方式，例如易支付的支付宝、微信支付。
type PaymentMethodView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

type AdminPaymentProviderView struct {
	PaymentProviderView
	ConfigID         string                   `json:"configId,omitempty"`
	ConfigEnabled    bool                     `json:"configEnabled"`
	Version          int64                    `json:"version"`
	Values           map[string]string        `json:"values"`
	SecretConfigured map[string]bool          `json:"secretConfigured"`
	ConfigFields     []protocol.ManifestField `json:"configFields"`
	UpdatedAt        *time.Time               `json:"updatedAt,omitempty"`
}

type UpdatePaymentProviderConfigRequest struct {
	Enabled           bool              `json:"enabled"`
	CloseAfterMinutes int               `json:"closeAfterMinutes"`
	Values            map[string]string `json:"values"`
}

type TopupProductRequest struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Kind        model.TopupProductKind `json:"kind"`
	AmountFen   int64                  `json:"amountFen"`
	// Currency 为空时使用后台默认充值货币。
	Currency            string                  `json:"currency"`
	CreditsMicrocredits int64                   `json:"creditsMicrocredits"`
	StorageBytes        int64                   `json:"storageBytes"`
	StorageDurationDays int                     `json:"storageDurationDays"`
	Enabled             bool                    `json:"enabled"`
	SortOrder           int                     `json:"sortOrder"`
	SaleStrategy        model.TopupSaleStrategy `json:"saleStrategy"`
	PeriodDays          int                     `json:"periodDays"`
	PeriodPurchaseLimit int                     `json:"periodPurchaseLimit"`
	StockTotal          int64                   `json:"stockTotal"`
	SaleStartAt         *time.Time              `json:"saleStartAt"`
	SaleEndAt           *time.Time              `json:"saleEndAt"`
}

type CreatePaymentOrderRequest struct {
	MembershipVersion string `json:"membershipVersion"`
	ProductID         string `json:"productId"`
	ProviderID        string `json:"providerId"`
	// Method 是渠道内的支付方式 ID；渠道只启用一种方式时可留空。
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type PaymentCheckoutView struct {
	Mode      string     `json:"mode"`
	Value     string     `json:"value,omitempty"`
	URL       string     `json:"url,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type PaymentOrderView struct {
	model.MembershipTerms
	MembershipStartsAt  *time.Time               `json:"membershipStartsAt,omitempty"`
	MembershipEndsAt    *time.Time               `json:"membershipEndsAt,omitempty"`
	ID                  string                   `json:"id"`
	UserID              string                   `json:"userId,omitempty"`
	MerchantOrderNo     string                   `json:"merchantOrderNo"`
	ProductID           string                   `json:"productId"`
	ProductName         string                   `json:"productName"`
	ProductKind         model.TopupProductKind   `json:"productKind"`
	ProviderID          string                   `json:"providerId"`
	PaymentMethod       string                   `json:"paymentMethod,omitempty"`
	AmountFen           int64                    `json:"amountFen"`
	Currency            string                   `json:"currency"`
	ChargeAmountFen     int64                    `json:"chargeAmountFen"`
	ChargeCurrency      string                   `json:"chargeCurrency"`
	ExchangeRate        string                   `json:"exchangeRate,omitempty"`
	CreditsMicrocredits int64                    `json:"creditsMicrocredits"`
	StorageBytes        int64                    `json:"storageBytes,omitempty"`
	StorageDurationDays int                      `json:"storageDurationDays,omitempty"`
	Status              model.PaymentOrderStatus `json:"status"`
	ProviderStatus      string                   `json:"providerStatus,omitempty"`
	ProviderTradeNo     string                   `json:"providerTradeNo,omitempty"`
	Checkout            PaymentCheckoutView      `json:"checkout"`
	ExpiresAt           time.Time                `json:"expiresAt"`
	ProviderPaidAt      *time.Time               `json:"providerPaidAt,omitempty"`
	CreditedAt          *time.Time               `json:"creditedAt,omitempty"`
	ClosedAt            *time.Time               `json:"closedAt,omitempty"`
	CreatedAt           time.Time                `json:"createdAt"`
	UpdatedAt           time.Time                `json:"updatedAt"`
}

type AdminPaymentOrderPage struct {
	Orders []AdminPaymentOrderView `json:"orders"`
	Total  int64                   `json:"total"`
	Page   int                     `json:"page"`
	Limit  int                     `json:"pageSize"`
}

type PaymentOrderPage struct {
	Orders []PaymentOrderView `json:"orders"`
	Total  int64              `json:"total"`
	Page   int                `json:"page"`
	Limit  int                `json:"pageSize"`
}

type AdminPaymentOrderUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

type AdminPaymentOrderView struct {
	PaymentOrderView
	LastError string                 `json:"lastError,omitempty"`
	User      *AdminPaymentOrderUser `json:"user"`
}

type paymentProviderBackoff struct {
	failures int
	until    time.Time
}

const (
	paymentUserQueryMinInterval   = 5 * time.Second
	paymentPendingQueryInterval   = 60 * time.Second
	paymentExpiredRetryCooldown   = 5 * time.Minute
	paymentProviderBackoffBase    = time.Minute
	paymentProviderWAFBackoffBase = 5 * time.Minute
	paymentProviderBackoffMax     = 30 * time.Minute
)

func (s *Service) CreatePaymentOrder(ctx context.Context, actor *model.User, request CreatePaymentOrderRequest) (*PaymentOrderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if idempotencyKey == "" {
		return nil, BadAuthRequest("支付幂等标识不能为空")
	}
	if len(idempotencyKey) > 120 {
		return nil, BadAuthRequest("支付幂等标识过长")
	}
	productID := strings.TrimSpace(request.ProductID)
	providerID := strings.TrimSpace(request.ProviderID)
	requestedMethod := strings.ToLower(strings.TrimSpace(request.Method))
	if existing, err := s.repo.PaymentOrderByIdempotency(actor.ID, idempotencyKey); err == nil {
		// 留空方式由服务端自动选定，重试时不视为冲突；显式换了方式则必须换幂等键。
		if existing.ProductID != productID || existing.ProviderID != providerID || (requestedMethod != "" && existing.PaymentMethod != requestedMethod) {
			return nil, NewAppError(http.StatusConflict, "支付幂等标识已用于不同的商品或支付渠道")
		}
		result := paymentOrderView(*existing)
		return &result, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	product, err := s.repo.TopupProduct(productID)
	if err != nil || !product.Enabled {
		return nil, BadAuthRequest("充值商品不存在或已停用")
	}
	// 积分功能关闭时积分商品不可购买；存储空间商品不依赖积分功能。
	if product.Kind == model.TopupProductKindMembership {
		if request.MembershipVersion != product.UpdatedAt.Format(time.RFC3339Nano) {
			return nil, BadAuthRequest("会员卡配置已变更，请重新打开钱包查看后购买")
		}
	}
	if topupProductKind(product.Kind) == model.TopupProductKindCredits || (product.Kind == model.TopupProductKindMembership && product.CreditsMicrocredits > 0) {
		if err := s.RequireFeature(FeatureCredits); err != nil {
			return nil, err
		}
	}
	provider, ok := s.paymentRegistry.Get(providerID)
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
	values, err := s.decryptPaymentConfig(config)
	if err != nil {
		return nil, err
	}
	options, err := s.paymentProviderOptions(provider.Descriptor().ID, values)
	if err != nil {
		return nil, err
	}
	method, err := resolvePaymentMethod(options.Methods, requestedMethod)
	if err != nil {
		return nil, err
	}
	// 商品行总有货币（列默认 CNY），这里的兜底与列默认值一致。
	productCurrency := firstNonEmpty(product.Currency, model.PriceCurrencyCNY)
	rateMicros := int64(0)
	if productCurrency != options.SettlementCurrency {
		if rateMicros, err = s.paymentRateMicros(); err != nil {
			return nil, err
		}
	}
	chargeAmount, appliedRate, err := convertPaymentAmount(product.AmountFen, productCurrency, options.SettlementCurrency, rateMicros)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	order := &model.PaymentOrder{
		MembershipTerms: product.MembershipTerms,
		ID:              newID(), UserID: actor.ID, IdempotencyKey: idempotencyKey, MerchantOrderNo: newID(),
		ProductID: product.ID, ProductName: product.Name, ProductKind: topupProductKind(product.Kind),
		StorageBytes: product.StorageBytes, StorageDurationDays: product.StorageDurationDays, ProviderID: provider.Descriptor().ID,
		PluginID: provider.Descriptor().PluginID, PluginVersion: provider.Descriptor().PluginVersion, ProviderConfigID: config.ID, ProviderConfigVersion: config.Version,
		AmountFen: product.AmountFen, Currency: productCurrency, CreditsMicrocredits: product.CreditsMicrocredits,
		ChargeAmountFen: chargeAmount, ChargeCurrency: options.SettlementCurrency, ExchangeRateMicros: appliedRate, PaymentMethod: method,
		Status: model.PaymentOrderCreated, CheckoutMode: provider.Descriptor().CheckoutMode,
		ExpiresAt: now.Add(time.Duration(config.CloseAfterMinutes) * time.Minute),
	}
	order, created, err := s.reservePaymentOrder(ctx, actor.ID, order)
	if errors.Is(err, repository.ErrTopupUnavailable) {
		return nil, NewAppError(http.StatusConflict, "充值商品当前不可购买")
	}
	if err != nil {
		return nil, err
	}
	if !created {
		view := paymentOrderView(*order)
		return &view, nil
	}
	checkout, err := provider.CreateOrder(ctx, values, paymentCreateRequest(order, product.Name, values, config.ID))
	if err != nil {
		code := safePaymentError(err)
		_ = s.repo.SetPaymentOrderCreateFailure(order.ID, code)
		if backoff := s.recordPaymentProviderFailure(order.ProviderID, err, time.Now()); backoff > 0 {
			log.Printf("payment order create failed: order=%s provider=%s code=%s worker_backoff=%s", order.ID, order.ProviderID, code, backoff)
		}
		return nil, WrapAppError(http.StatusBadGateway, "支付渠道下单失败，请稍后重试", err)
	}
	s.recordPaymentProviderSuccess(order.ProviderID)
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

const (
	paymentOrderCreateLockTTL  = 30 * time.Second
	paymentOrderCreateLockWait = 10 * time.Second
)

// reservePaymentOrder 在用户级下单租约内检查未付订单上限并建单。计数与建单必须
// 落在同一段串行化区间，否则同一用户的并发请求会同时通过事务外的计数检查而超限。
// 租约不可用时按软上限降级：记录日志后仍执行原有计数检查，不阻断下单入口。
func (s *Service) reservePaymentOrder(ctx context.Context, userID string, order *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	unlock := s.lockPaymentOrderCreation(ctx, userID)
	defer unlock()
	activeCount, err := s.repo.ActivePaymentOrderCount(userID)
	if err != nil {
		return nil, false, err
	}
	if activeCount >= maxActivePaymentOrdersPerUser {
		return nil, false, NewAppError(http.StatusConflict, "未支付订单过多，请先完成或关闭已有订单")
	}
	return s.repo.CreatePaymentOrderWithProductReservation(order)
}

// lockPaymentOrderCreation 按用户串行化下单；多实例经 coordinator 协调，单实例或无
// Redis 时退化为进程内租约。拿不到租约只降级为无锁，不把锁故障变成下单失败。
func (s *Service) lockPaymentOrderCreation(ctx context.Context, userID string) func() {
	if s.coordinator == nil {
		return func() {}
	}
	lockCtx, cancel := context.WithTimeout(ctx, paymentOrderCreateLockWait)
	defer cancel()
	release, err := s.coordinator.AcquireWithWait(lockCtx, "payment-order-create:"+userID, 1, paymentOrderCreateLockTTL)
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			log.Printf("payment order create lock failed: user_id=%s error_type=%T", userID, err)
		}
		return func() {}
	}
	return release
}

// resolvePaymentMethod 校验用户选择的支付方式属于渠道当前启用的方式。只有一种方式时自动选中；
// 渠道没有声明方式时必须留空，由插件使用自己的默认方式。
func resolvePaymentMethod(methods []PaymentMethodView, requested string) (string, error) {
	if len(methods) == 0 {
		if requested != "" {
			return "", BadAuthRequest("该支付渠道不支持选择支付方式")
		}
		return "", nil
	}
	if requested == "" {
		if len(methods) == 1 {
			return methods[0].ID, nil
		}
		return "", BadAuthRequest("请选择支付方式")
	}
	for _, method := range methods {
		if method.ID == requested {
			return requested, nil
		}
	}
	return "", BadAuthRequest("所选支付方式不可用，请刷新后重试")
}

// paymentCreateRequest 按订单快照组装渠道下单请求；首次下单与重建收银台共用，保证金额、货币和方式不漂移。
func paymentCreateRequest(order *model.PaymentOrder, description string, values payment.Config, configID string) payment.CreateRequest {
	baseURL := strings.TrimRight(values["publicBaseUrl"], "/")
	return payment.CreateRequest{
		MerchantOrderNo: order.MerchantOrderNo, Description: description, AmountFen: order.ChargeAmountFen,
		Currency: order.ChargeCurrency, Method: order.PaymentMethod, ExpiresAt: order.ExpiresAt,
		NotifyURL: baseURL + "/api/payments/notify/" + url.PathEscape(order.ProviderID) + "/" + url.PathEscape(configID),
		ReturnURL: baseURL + "/api/payments/return/" + url.PathEscape(order.ProviderID) + "?orderId=" + url.QueryEscape(order.ID),
	}
}

func (s *Service) PaymentOrder(actor *model.User, id string) (*PaymentOrderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	order, err := s.repo.PaymentOrderForUser(actor.ID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("订单不存在")
	}
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *Service) PaymentOrders(actor *model.User, page, limit int) (*PaymentOrderPage, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	page, limit = normalizeAdminPage(page, limit)
	orders, total, err := s.repo.PaymentOrdersForUser(actor.ID, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	views := make([]PaymentOrderView, 0, len(orders))
	for _, order := range orders {
		views = append(views, paymentOrderView(order))
	}
	return &PaymentOrderPage{Orders: views, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) PaymentCheckout(actor *model.User, id string) (string, error) {
	if actor == nil {
		return "", Unauthorized("请先登录")
	}
	order, err := s.repo.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return "", err
	}
	if order.Status != model.PaymentOrderPending || order.CheckoutMode != "redirect" || strings.TrimSpace(order.CheckoutValue) == "" || !order.ExpiresAt.After(time.Now()) {
		return "", BadAuthRequest("支付订单当前不能跳转收银台")
	}
	return order.CheckoutValue, nil
}

// RefreshPaymentCheckout reuses the original merchant order number and order
// snapshot. It always queries the provider before rebuilding a checkout so an
// ambiguous create response cannot turn into a duplicate payment attempt.
func (s *Service) RefreshPaymentCheckout(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	order, err := s.repo.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if (order.CheckoutMode != "qr_code" && order.CheckoutMode != "redirect") || (order.Status != model.PaymentOrderPending && order.Status != model.PaymentOrderCreateFailed) || !order.ExpiresAt.After(time.Now()) {
		return nil, BadAuthRequest("支付订单当前不能刷新收银台")
	}
	provider, config, values, err := s.paymentRuntimeForOrder(order)
	if err != nil {
		return nil, err
	}
	providerResult, queryErr := provider.QueryOrder(ctx, values, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if queryErr == nil {
		if strings.TrimSpace(providerResult.MerchantOrderNo) != order.MerchantOrderNo {
			return nil, repository.ErrPaymentEvidenceMismatch
		}
		_ = s.repo.RecordPaymentQuery(order.ID, providerResult.ProviderStatus)
		updated, applyErr := s.applyPaymentResult(order.ProviderID, providerResult)
		if applyErr != nil {
			return nil, applyErr
		}
		if providerResult.Paid || providerResult.Closed {
			view := paymentOrderView(*updated)
			return &view, nil
		}
	} else if !errors.Is(queryErr, payment.ErrOrderNotFound) {
		return nil, WrapAppError(http.StatusBadGateway, "刷新支付收银台前查单失败，请稍后重试", queryErr)
	}
	checkout, err := provider.CreateOrder(ctx, values, paymentCreateRequest(order, order.ProductName, values, config.ID))
	if err != nil {
		return nil, WrapAppError(http.StatusBadGateway, "刷新支付收银台失败，请稍后重试", err)
	}
	if err := s.repo.SetPaymentOrderCheckout(order.ID, checkout.Mode, checkout.Value, checkout.ExpiresAt); err != nil {
		return nil, err
	}
	order, err = s.repo.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *Service) QueryPaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	order, err := s.repo.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if order.LastQueriedAt != nil && time.Since(*order.LastQueriedAt) < paymentUserQueryMinInterval {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.queryPaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.repo.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *Service) ClosePaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	order, err := s.repo.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.closePaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.repo.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *Service) AcceptPaymentNotification(ctx context.Context, providerID, configID string, headers http.Header, rawBody []byte) error {
	provider, ok := s.paymentRegistry.Get(providerID)
	if !ok {
		return BadAuthRequest("未知支付通知渠道")
	}
	config, err := s.repo.PaymentProviderConfig(configID)
	if err != nil || config.ProviderID != providerID {
		return BadAuthRequest("支付通知配置版本不存在")
	}
	values, err := s.decryptPaymentConfig(config)
	if err != nil {
		return err
	}
	notification, err := provider.VerifyNotification(ctx, values, headers, rawBody)
	if err != nil {
		return BadAuthRequest("支付通知验签失败")
	}
	order, err := s.repo.PaymentOrderByMerchant(providerID, notification.MerchantOrderNo)
	if err != nil || order.ProviderConfigID != config.ID {
		return BadAuthRequest("支付通知订单不存在或配置版本不匹配")
	}
	normalized, err := json.Marshal(notification.Result)
	if err != nil {
		return err
	}
	payloadCipher, err := s.encryptSettingSecret(string(rawBody))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(rawBody)
	inbox := &model.PaymentNotification{
		ID: newID(), ProviderID: providerID, ProviderEventID: truncateRunes(notification.EventID, 160),
		ProviderConfigID: config.ID, MerchantOrderNo: order.MerchantOrderNo, PaymentOrderID: order.ID,
		PayloadDigest: hex.EncodeToString(digest[:]), PayloadCipher: payloadCipher, NormalizedJSON: string(normalized),
		Status: model.PaymentNotificationPending, NextAttemptAt: time.Now(),
	}
	created, err := s.repo.SaveVerifiedPaymentNotification(inbox)
	if err != nil || !created {
		return err
	}
	// Keep the callback path fast but try once immediately. A durable inbox row
	// remains for the worker if the credit transaction cannot complete now.
	if err := s.processPaymentNotification(inbox); err != nil {
		if retryErr := s.repo.RetryPaymentNotification(inbox.ID, safePaymentError(err), time.Now().Add(5*time.Second)); retryErr != nil {
			log.Printf("payment notification retry schedule failed: notification_id=%s error_type=%T", inbox.ID, retryErr)
		}
	}
	return nil
}

func (s *Service) processPaymentNotification(notification *model.PaymentNotification) error {
	var result payment.Result
	if err := json.Unmarshal([]byte(notification.NormalizedJSON), &result); err != nil {
		return err
	}
	if !result.Paid {
		// 非成功通知不进入重试循环：终态关闭走幂等关单，其余记录渠道状态后直接结案。
		updated, err := s.applyPaymentResult(notification.ProviderID, result)
		if err != nil {
			return err
		}
		if !result.Closed && result.ProviderStatus != "" && updated != nil {
			if err := s.repo.RecordPaymentQuery(updated.ID, result.ProviderStatus); err != nil {
				return err
			}
		}
		return s.repo.CompletePaymentNotification(notification.ID)
	}
	if _, err := s.applyPaymentResultWithReferral(notification.ProviderID, result, true); err != nil {
		return err
	}
	return s.repo.CompletePaymentNotification(notification.ID)
}

func (s *Service) queryPaymentOrder(ctx context.Context, order *model.PaymentOrder) error {
	provider, config, values, err := s.paymentRuntimeForOrder(order)
	if err != nil {
		return err
	}
	_ = config
	result, err := provider.QueryOrder(ctx, values, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if errors.Is(err, payment.ErrOrderNotFound) {
		s.recordPaymentProviderSuccess(order.ProviderID)
		if recordErr := s.repo.RecordPaymentQuery(order.ID, "NOT_FOUND"); recordErr != nil {
			return recordErr
		}
		return nil
	}
	if err != nil {
		// 记录本次查单尝试时间和脱敏错误码（保留原 provider_status），让失败订单进入冷却并可诊断。
		if recordErr := s.repo.RecordPaymentQueryFailure(order.ID, safePaymentError(err)); recordErr != nil {
			log.Printf("payment order query backoff write failed: order_id=%s error_type=%T", order.ID, recordErr)
		}
		return WrapAppError(http.StatusBadGateway, "支付渠道查单失败，请稍后重试", err)
	}
	s.recordPaymentProviderSuccess(order.ProviderID)
	if strings.TrimSpace(result.MerchantOrderNo) != order.MerchantOrderNo {
		return repository.ErrPaymentEvidenceMismatch
	}
	_ = s.repo.RecordPaymentQuery(order.ID, result.ProviderStatus)
	_, err = s.applyPaymentResult(order.ProviderID, result)
	return err
}

func (s *Service) closePaymentOrder(ctx context.Context, order *model.PaymentOrder) error {
	provider, _, values, err := s.paymentRuntimeForOrder(order)
	if err != nil {
		return err
	}
	queryNotFound := false
	result, queryErr := provider.QueryOrder(ctx, values, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if queryErr == nil {
		if strings.TrimSpace(result.MerchantOrderNo) != order.MerchantOrderNo {
			return repository.ErrPaymentEvidenceMismatch
		}
		_ = s.repo.RecordPaymentQuery(order.ID, result.ProviderStatus)
		if _, err := s.applyPaymentResult(order.ProviderID, result); err != nil {
			return err
		}
		if result.Paid || result.Closed {
			return nil
		}
	} else if errors.Is(queryErr, payment.ErrOrderNotFound) {
		queryNotFound = true
	} else {
		return WrapAppError(http.StatusBadGateway, "关单前查单失败，请稍后重试", queryErr)
	}
	closed, err := provider.CloseOrder(ctx, values, payment.CloseRequest{MerchantOrderNo: order.MerchantOrderNo})
	if err == nil {
		if closed.MerchantOrderNo == "" {
			closed.MerchantOrderNo = order.MerchantOrderNo
		}
		if strings.TrimSpace(closed.MerchantOrderNo) != order.MerchantOrderNo {
			return repository.ErrPaymentEvidenceMismatch
		}
		if closed.Paid || closed.Closed {
			_, applyErr := s.applyPaymentResult(order.ProviderID, closed)
			return applyErr
		}
		return s.repo.MarkPaymentOrderClosed(order.ID, closed.ProviderStatus)
	}

	// A payment can complete after the first query and immediately before the
	// close request. Query once more on every close failure so a successful
	// payment is credited instead of being left in a closing retry loop.
	recheck, recheckErr := provider.QueryOrder(ctx, values, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if recheckErr == nil {
		if strings.TrimSpace(recheck.MerchantOrderNo) != order.MerchantOrderNo {
			return repository.ErrPaymentEvidenceMismatch
		}
		_ = s.repo.RecordPaymentQuery(order.ID, recheck.ProviderStatus)
		if _, applyErr := s.applyPaymentResult(order.ProviderID, recheck); applyErr != nil {
			return applyErr
		}
		if recheck.Paid || recheck.Closed {
			return nil
		}
	}
	if queryNotFound && errors.Is(err, payment.ErrOrderNotFound) && errors.Is(recheckErr, payment.ErrOrderNotFound) {
		return s.repo.MarkPaymentOrderClosed(order.ID, "NOT_FOUND")
	}
	return WrapAppError(http.StatusBadGateway, "支付渠道关单失败，请稍后重试", err)
}

func (s *Service) applyPaymentResult(providerID string, result payment.Result) (*model.PaymentOrder, error) {
	return s.applyPaymentResultWithReferral(providerID, result, false)
}

func (s *Service) applyPaymentResultWithReferral(providerID string, result payment.Result, strictReferral bool) (*model.PaymentOrder, error) {
	order, err := s.repo.PaymentOrderByMerchant(providerID, result.MerchantOrderNo)
	if err != nil {
		return nil, err
	}
	if result.Paid {
		if result.AmountFen != order.ChargeAmountFen || result.Currency != order.ChargeCurrency {
			return nil, repository.ErrPaymentEvidenceMismatch
		}
		completed, granted, err := s.repo.CompletePaymentOrder(providerID, result.MerchantOrderNo, repository.PaymentEvidence{
			ProviderTradeNo: result.ProviderTradeNo, ProviderStatus: result.ProviderStatus,
			AmountFen: result.AmountFen, Currency: result.Currency, PaidAt: result.PaidAt,
		})
		if err == nil && granted {
			s.afterStorageOrderGranted(completed)
		}
		if err == nil {
			// 不只看 granted：已入账订单的重复通知也会补发此前失败的返佣，唯一约束保证不重复。
			referralErr := s.tryGrantReferralCommission(completed)
			if referralErr != nil {
				if strictReferral {
					// 通知路径严格向上返回错误，让支付通知保持可重试由 worker 补发（D3）。
					return completed, referralErr
				}
				// 主动查询/关单路径权益已入账，返佣失败不掩盖入账结果（对账与后续通知会补发）。
				log.Printf("payment referral commission deferred: payment_order_id=%s error_type=%T", completed.ID, referralErr)
			}
		}
		return completed, err
	}
	if result.Closed {
		if err := s.repo.MarkPaymentOrderClosed(order.ID, result.ProviderStatus); err != nil {
			return nil, err
		}
		return s.repo.PaymentOrder(order.ID)
	}
	return order, nil
}

func (s *Service) paymentRuntimeForOrder(order *model.PaymentOrder) (payment.Provider, *model.PaymentProviderConfig, payment.Config, error) {
	if order == nil {
		return nil, nil, nil, errors.New("支付订单不存在")
	}
	provider, ok := s.paymentRegistry.Get(order.ProviderID)
	if !ok {
		return nil, nil, nil, errors.New("支付宿主适配器不存在")
	}
	config, err := s.repo.PaymentProviderConfig(order.ProviderConfigID)
	if err != nil {
		return nil, nil, nil, err
	}
	if config.ProviderID != order.ProviderID || config.PluginID != order.PluginID || (config.PluginVersion != "" && order.PluginVersion != "" && config.PluginVersion != order.PluginVersion) || config.Version != order.ProviderConfigVersion {
		return nil, nil, nil, repository.ErrPaymentOrderStateConflict
	}
	values, err := s.decryptPaymentConfig(config)
	return provider, config, values, err
}

// topupProductKind 把迁移前或未填写的类型视为积分商品。
func topupProductKind(kind model.TopupProductKind) model.TopupProductKind {
	if kind == model.TopupProductKindStorage || kind == model.TopupProductKindMembership {
		return kind
	}
	return model.TopupProductKindCredits
}

func paymentOrderView(order model.PaymentOrder) PaymentOrderView {
	providerTradeNo := ""
	if order.ProviderTradeNo != nil {
		providerTradeNo = *order.ProviderTradeNo
	}
	checkout := PaymentCheckoutView{Mode: order.CheckoutMode, ExpiresAt: order.CheckoutExpiresAt}
	if order.Status == model.PaymentOrderPending && order.ExpiresAt.After(time.Now()) {
		if order.CheckoutMode == "qr_code" {
			checkout.Value = order.CheckoutValue
		} else if order.CheckoutMode == "redirect" {
			checkout.URL = "/api/payments/orders/" + url.PathEscape(order.ID) + "/checkout"
		}
	}
	return PaymentOrderView{
		MembershipTerms: order.MembershipTerms, MembershipStartsAt: order.MembershipStartsAt, MembershipEndsAt: order.MembershipEndsAt,
		ID: order.ID, UserID: order.UserID, MerchantOrderNo: order.MerchantOrderNo, ProductID: order.ProductID, ProductName: order.ProductName,
		ProductKind: topupProductKind(order.ProductKind), StorageBytes: order.StorageBytes, StorageDurationDays: order.StorageDurationDays,
		ProviderID: order.ProviderID, PaymentMethod: order.PaymentMethod, AmountFen: order.AmountFen, Currency: order.Currency,
		ChargeAmountFen: order.ChargeAmountFen, ChargeCurrency: order.ChargeCurrency, ExchangeRate: formatPaymentRate(order.ExchangeRateMicros),
		CreditsMicrocredits: order.CreditsMicrocredits, Status: order.Status, ProviderStatus: order.ProviderStatus,
		ProviderTradeNo: providerTradeNo, Checkout: checkout, ExpiresAt: order.ExpiresAt,
		ProviderPaidAt: order.ProviderPaidAt, CreditedAt: order.CreditedAt, ClosedAt: order.ClosedAt,
		CreatedAt: order.CreatedAt, UpdatedAt: order.UpdatedAt,
	}
}

func (s *Service) AdminPaymentOrderPage(actor *model.User, query PaymentOrderQuery, page, limit int) (*AdminPaymentOrderPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	orders, total, err := s.repo.AdminPaymentOrders(filter, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	userIDs := make([]string, 0, len(orders))
	for _, order := range orders {
		userIDs = append(userIDs, order.UserID)
	}
	users, err := s.repo.UsersByIDs(userIDs)
	if err != nil {
		return nil, err
	}
	views := make([]AdminPaymentOrderView, 0, len(orders))
	for _, order := range orders {
		view := AdminPaymentOrderView{PaymentOrderView: paymentOrderView(order), LastError: order.LastError}
		if user, ok := users[order.UserID]; ok {
			view.User = &AdminPaymentOrderUser{ID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Email: user.Email}
		}
		views = append(views, view)
	}
	return &AdminPaymentOrderPage{Orders: views, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminQueryPaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	order, err := s.repo.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.queryPaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.repo.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *Service) AdminClosePaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	order, err := s.repo.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.closePaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.repo.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}
