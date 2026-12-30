package repository

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrPaymentOrderStateConflict = errors.New("订单状态已变化，请刷新后重试")
	ErrPaymentEvidenceMismatch   = errors.New("支付凭证与订单不一致")
	ErrPaymentTradeNoConflict    = errors.New("该支付流水号已被使用")
	ErrPaymentCreditOverflow     = errors.New("积分余额超出上限，无法入账")
	ErrTopupUnavailable          = errors.New("充值商品当前不可购买")
)

// Credit balances are serialized to JavaScript clients as JSON numbers.
// Keeping payment grants within Number.MAX_SAFE_INTEGER preserves exact values
// across the database, API, and wallet UI.
const maxPaymentCreditBalance int64 = 9_007_199_254_740_991

type PaymentEvidence struct {
	ProviderTradeNo string
	ProviderStatus  string
	AmountFen       int64
	Currency        string
	PaidAt          time.Time
}

func (r *Repository) TopupProducts(includeDisabled bool) ([]model.TopupProduct, error) {
	var products []model.TopupProduct
	query := r.db.Order("sort_order asc, amount_fen asc, created_at asc")
	if !includeDisabled {
		query = query.Where("enabled = ?", true)
	}
	err := query.Find(&products).Error
	return products, err
}

func (r *Repository) TopupProduct(id string) (*model.TopupProduct, error) {
	var product model.TopupProduct
	return &product, r.db.First(&product, "id = ?", strings.TrimSpace(id)).Error
}

func (r *Repository) CreateTopupProduct(product *model.TopupProduct) error {
	return r.db.Create(product).Error
}

// UpdateTopupProduct locks the product row and derives the new values from the
// locked state. Orders reserve and release stock with stock_remaining ± 1 on the
// same row, so computing the remaining stock outside the lock would overwrite a
// concurrent reservation or release.
func (r *Repository) UpdateTopupProduct(id string, build func(existing *model.TopupProduct) (*model.TopupProduct, error)) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var existing model.TopupProduct
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&existing, "id = ?", strings.TrimSpace(id)).Error; err != nil {
			return err
		}
		product, err := build(&existing)
		if err != nil {
			return err
		}
		return tx.Model(&model.TopupProduct{}).Where("id = ?", existing.ID).Updates(map[string]any{
			"name": product.Name, "description": product.Description, "amount_fen": product.AmountFen, "currency": product.Currency,
			"kind": product.Kind, "storage_bytes": product.StorageBytes, "storage_duration_days": product.StorageDurationDays,
			"credits_microcredits": product.CreditsMicrocredits, "enabled": product.Enabled,
			"sort_order": product.SortOrder, "sale_strategy": product.SaleStrategy,
			"period_days": product.PeriodDays, "period_purchase_limit": product.PeriodPurchaseLimit,
			"stock_total": product.StockTotal, "stock_remaining": product.StockRemaining,
			"sale_start_at": product.SaleStartAt, "sale_end_at": product.SaleEndAt,
			"updated_by": product.UpdatedBy, "updated_at": time.Now(),
		}).Error
	})
}

func (r *Repository) CreatePaymentProviderConfig(config *model.PaymentProviderConfig) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var latest struct{ Version int64 }
		if err := tx.Model(&model.PaymentProviderConfig{}).Select("COALESCE(MAX(version), 0) AS version").Where("provider_id = ?", config.ProviderID).Scan(&latest).Error; err != nil {
			return err
		}
		config.Version = latest.Version + 1
		return tx.Create(config).Error
	})
}

func (r *Repository) LatestPaymentProviderConfig(providerID string) (*model.PaymentProviderConfig, error) {
	var config model.PaymentProviderConfig
	err := r.db.Where("provider_id = ?", strings.TrimSpace(providerID)).Order("version desc").First(&config).Error
	return &config, err
}

func (r *Repository) FirstPaymentProviderConfig(providerID string) (*model.PaymentProviderConfig, error) {
	var config model.PaymentProviderConfig
	err := r.db.Where("provider_id = ?", providerID).Order("version asc").First(&config).Error
	return &config, err
}

func (r *Repository) PaymentProviderConfig(id string) (*model.PaymentProviderConfig, error) {
	var config model.PaymentProviderConfig
	return &config, r.db.First(&config, "id = ?", strings.TrimSpace(id)).Error
}

// CreatePaymentOrderWithProductReservation claims the user's idempotency key and,
// for inventory products, reserves one unit in the same transaction.
func (r *Repository) CreatePaymentOrderWithProductReservation(order *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	var existing model.PaymentOrder
	created := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var product model.TopupProduct
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&product, "id = ?", order.ProductID).Error; err != nil {
			return err
		}
		strategy := product.SaleStrategy
		if strategy == "" {
			strategy = model.TopupSaleStrategyUnlimited
		}
		// 同一幂等键的重试直接返回原订单：不能被下面的限购/库存检查拦下，
		// 尤其是周期限购已把这笔待付款订单计入名额。
		if err := tx.First(&existing, "user_id = ? AND idempotency_key = ?", order.UserID, order.IdempotencyKey).Error; err == nil {
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := time.Now()
		if !product.Enabled {
			return ErrTopupUnavailable
		}
		if order.ProductKind == model.TopupProductKindMembership {
			var sales model.SystemSetting
			err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("key = ?", model.MembershipSalesKey).Take(&sales).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopupUnavailable
			}
			if err != nil {
				return err
			}
			if sales.ValueJSON != "true" || product.MembershipTerms != order.MembershipTerms || product.AmountFen != order.AmountFen || product.Currency != order.Currency || product.CreditsMicrocredits != order.CreditsMicrocredits {
				return ErrTopupUnavailable
			}
		}
		if strategy == model.TopupSaleStrategyTimed && ((product.SaleStartAt != nil && now.Before(*product.SaleStartAt)) || (product.SaleEndAt != nil && !now.Before(*product.SaleEndAt))) {
			return ErrTopupUnavailable
		}
		if strategy == model.TopupSaleStrategyPeriodic && product.PeriodDays > 0 && product.PeriodPurchaseLimit > 0 {
			// 未关闭的订单都占用周期名额：只数已入账订单的话，用户可以先建多笔
			// 待付款订单再逐笔付款，全部入账。订单关闭（含超时关单）后名额释放。
			// 商品行已加锁，同一商品的下单在这里串行。
			var count int64
			if err := tx.Model(&model.PaymentOrder{}).Where("user_id = ? AND product_id = ? AND status IN ? AND created_at >= ?", order.UserID, order.ProductID, []model.PaymentOrderStatus{
				model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderClosing, model.PaymentOrderCreateFailed, model.PaymentOrderCredited,
			}, now.Add(-time.Duration(product.PeriodDays)*24*time.Hour)).Count(&count).Error; err != nil {
				return err
			}
			if count >= int64(product.PeriodPurchaseLimit) {
				return ErrTopupUnavailable
			}
		}
		if strategy == model.TopupSaleStrategyInventory {
			updated := tx.Model(&model.TopupProduct{}).Where("id = ? AND stock_remaining > 0", product.ID).Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining - 1"), "updated_at": now})
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return ErrTopupUnavailable
			}
			order.StockReserved = true
		}
		result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "idempotency_key"}}, DoNothing: true}).Create(order)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			created = true
			return nil
		}
		if err := tx.First(&existing, "user_id = ? AND idempotency_key = ?", order.UserID, order.IdempotencyKey).Error; err != nil {
			return err
		}
		if order.StockReserved {
			if err := tx.Model(&model.TopupProduct{}).Where("id = ?", order.ProductID).Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining + 1"), "updated_at": now}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if !created {
		return &existing, false, nil
	}
	return order, true, nil
}

func (r *Repository) SetPaymentOrderCheckout(id string, checkoutMode, checkoutValue string, checkoutExpiresAt time.Time) error {
	updated := r.db.Model(&model.PaymentOrder{}).
		Where("id = ? AND status IN ?", id, []model.PaymentOrderStatus{model.PaymentOrderCreated, model.PaymentOrderCreateFailed, model.PaymentOrderPending}).
		Updates(map[string]any{
			"status": model.PaymentOrderPending, "checkout_mode": checkoutMode, "checkout_value": checkoutValue,
			"checkout_expires_at": &checkoutExpiresAt, "last_error": "", "updated_at": time.Now(),
		})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return ErrPaymentOrderStateConflict
	}
	return nil
}

func (r *Repository) SetPaymentOrderCreateFailure(id, message string) error {
	return r.db.Model(&model.PaymentOrder{}).Where("id = ? AND status IN ?", id, []model.PaymentOrderStatus{model.PaymentOrderCreated, model.PaymentOrderCreateFailed}).Updates(map[string]any{
		"status": model.PaymentOrderCreateFailed, "last_error": message, "updated_at": time.Now(),
	}).Error
}

func (r *Repository) PaymentOrderForUser(userID, id string) (*model.PaymentOrder, error) {
	var order model.PaymentOrder
	return &order, r.db.First(&order, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error
}

func (r *Repository) PaymentOrderByIdempotency(userID, idempotencyKey string) (*model.PaymentOrder, error) {
	var order model.PaymentOrder
	return &order, r.db.First(&order, "user_id = ? AND idempotency_key = ?", strings.TrimSpace(userID), strings.TrimSpace(idempotencyKey)).Error
}

func (r *Repository) PaymentOrder(id string) (*model.PaymentOrder, error) {
	var order model.PaymentOrder
	return &order, r.db.First(&order, "id = ?", strings.TrimSpace(id)).Error
}

func (r *Repository) PaymentOrderByMerchant(providerID, merchantOrderNo string) (*model.PaymentOrder, error) {
	var order model.PaymentOrder
	return &order, r.db.First(&order, "provider_id = ? AND merchant_order_no = ?", providerID, merchantOrderNo).Error
}

func (r *Repository) ActivePaymentOrderCount(userID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.PaymentOrder{}).Where("user_id = ? AND status IN ?", userID, []model.PaymentOrderStatus{
		model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderClosing, model.PaymentOrderCreateFailed,
	}).Count(&count).Error
	return count, err
}

func (r *Repository) PaymentOrdersForUser(userID string, limit, offset int) ([]model.PaymentOrder, int64, error) {
	items := make([]model.PaymentOrder, 0)
	var total int64
	query := r.db.Model(&model.PaymentOrder{}).Where("user_id = ?", userID)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("created_at desc, id desc").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

func (r *Repository) PaymentOrderCountForProvider(providerID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.PaymentOrder{}).Where("provider_id = ?", strings.TrimSpace(providerID)).Count(&count).Error
	return count, err
}

// ActivePaymentOrderCountForPlugin reports orders that still need the plugin
// runtime for create retries, callbacks, queries or close operations.
func (r *Repository) ActivePaymentOrderCountForPlugin(pluginID, pluginVersion string) (int64, error) {
	query := r.db.Model(&model.PaymentOrder{}).Where("plugin_id = ? AND status IN ?", strings.TrimSpace(pluginID), []model.PaymentOrderStatus{
		model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderClosing, model.PaymentOrderCreateFailed,
	})
	if strings.TrimSpace(pluginVersion) != "" {
		// Rows created before plugin version pinning have an empty version. Keep
		// them protected during upgrades because they still depend on this
		// plugin's historical runtime.
		query = query.Where("(plugin_version = ? OR plugin_version = '' OR plugin_version IS NULL)", strings.TrimSpace(pluginVersion))
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *Repository) SaveVerifiedPaymentNotification(notification *model.PaymentNotification) (bool, error) {
	created := r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "provider_id"}, {Name: "provider_event_id"}}, DoNothing: true,
	}).Create(notification)
	return created.RowsAffected == 1, created.Error
}

func (r *Repository) PendingPaymentNotifications(limit int) ([]model.PaymentNotification, error) {
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	var items []model.PaymentNotification
	err := r.db.Where("status IN ? AND next_attempt_at <= ? AND attempts < ?", []model.PaymentNotificationStatus{
		model.PaymentNotificationPending, model.PaymentNotificationFailed,
	}, time.Now(), 20).Order("created_at asc").Limit(limit).Find(&items).Error
	return items, err
}

func (r *Repository) CompletePaymentNotification(id string) error {
	now := time.Now()
	return r.db.Model(&model.PaymentNotification{}).Where("id = ?", id).Updates(map[string]any{
		"status": model.PaymentNotificationProcessed, "processed_at": &now, "last_error": "", "updated_at": now,
	}).Error
}

func (r *Repository) RetryPaymentNotification(id, message string, next time.Time) error {
	return r.db.Model(&model.PaymentNotification{}).Where("id = ?", id).Updates(map[string]any{
		"status": model.PaymentNotificationFailed, "attempts": gorm.Expr("attempts + 1"),
		"last_error": message, "next_attempt_at": next, "updated_at": time.Now(),
	}).Error
}

// CompletePaymentOrder atomically records provider success and grants credits.
// The unique ledger reference is the final guard against callback/query races.
func (r *Repository) CompletePaymentOrder(providerID, merchantOrderNo string, evidence PaymentEvidence) (*model.PaymentOrder, bool, error) {
	var order model.PaymentOrder
	granted := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "provider_id = ? AND merchant_order_no = ?", providerID, merchantOrderNo).Error; err != nil {
			return err
		}
		// 渠道凭据只证明实收金额；商品金额可能经过汇率换算，不能拿来比对。
		if order.ChargeAmountFen != evidence.AmountFen || order.ChargeCurrency != evidence.Currency || strings.TrimSpace(evidence.ProviderTradeNo) == "" {
			return ErrPaymentEvidenceMismatch
		}
		storageOrder := order.ProductKind == model.TopupProductKindStorage
		membershipOrder := order.ProductKind == model.TopupProductKindMembership
		if order.AmountFen <= 0 || (storageOrder && order.StorageBytes <= 0) || (!storageOrder && !membershipOrder && order.CreditsMicrocredits <= 0) {
			return ErrPaymentOrderStateConflict
		}
		if order.Status == model.PaymentOrderCredited {
			if order.ProviderTradeNo == nil || strings.TrimSpace(*order.ProviderTradeNo) != strings.TrimSpace(evidence.ProviderTradeNo) {
				return ErrPaymentEvidenceMismatch
			}
			return nil
		}
		var duplicate int64
		if err := tx.Model(&model.PaymentOrder{}).Where("provider_id = ? AND provider_trade_no = ? AND id <> ?", providerID, evidence.ProviderTradeNo, order.ID).Count(&duplicate).Error; err != nil {
			return err
		}
		if duplicate > 0 {
			return ErrPaymentTradeNoConflict
		}
		referenceKey := "payment:" + providerID + ":" + merchantOrderNo
		now := time.Now()
		if storageOrder {
			if err := grantPaymentStorage(tx, &order, referenceKey, now); err != nil {
				return err
			}
		} else {
			if membershipOrder {
				if err := grantMembership(tx, &order, now); err != nil {
					return err
				}
			}
			if order.CreditsMicrocredits > 0 {
				if err := creditPaymentTopup(tx, &order, referenceKey, now); err != nil {
					return err
				}
			}
		}
		paidAt := evidence.PaidAt
		if paidAt.IsZero() {
			paidAt = now
		}
		tradeNo := evidence.ProviderTradeNo
		updated := tx.Model(&model.PaymentOrder{}).Where("id = ? AND status <> ?", order.ID, model.PaymentOrderCredited).Updates(map[string]any{
			"status": model.PaymentOrderCredited, "stock_reserved": false, "provider_trade_no": &tradeNo,
			"provider_status": evidence.ProviderStatus, "provider_paid_at": &paidAt,
			"credited_at": &now, "last_error": "", "updated_at": now,
		})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrPaymentOrderStateConflict
		}
		granted = true
		return tx.First(&order, "id = ?", order.ID).Error
	})
	if err == nil && !granted && order.ID != "" {
		if reloadErr := r.db.First(&order, "id = ?", order.ID).Error; reloadErr != nil {
			return &order, false, reloadErr
		}
	}
	return &order, granted, err
}

// grantPaymentStorage 按订单快照写一笔扩容记录；有效期从发放时刻起算。
func grantPaymentStorage(tx *gorm.DB, order *model.PaymentOrder, referenceKey string, now time.Time) error {
	grant := model.UserStorageGrant{
		ID: newRepositoryID(), UserID: order.UserID, Source: model.UserStorageGrantSourcePayment,
		PaymentOrderID: order.ID, ProductID: order.ProductID, ProductName: order.ProductName,
		Bytes: order.StorageBytes, DurationDays: order.StorageDurationDays, StartsAt: now,
		ReferenceKey: &referenceKey, Note: order.ProductName + " · 在线购买存储空间", CreatedAt: now,
	}
	if order.StorageDurationDays > 0 {
		expires := now.Add(time.Duration(order.StorageDurationDays) * 24 * time.Hour)
		grant.ExpiresAt = &expires
	}
	created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&grant)
	if created.Error != nil {
		return created.Error
	}
	if created.RowsAffected == 0 {
		// 与积分分支一致：订单未到终态却已有发放记录，说明状态不一致，不能当作成功。
		return ErrPaymentOrderStateConflict
	}
	return nil
}

// creditPaymentTopup 写积分流水并入账；唯一 reference_key 是回调与查单并发时的最终防线。
func creditPaymentTopup(tx *gorm.DB, order *model.PaymentOrder, referenceKey string, now time.Time) error {
	entry := model.CreditLedgerEntry{
		ID: newRepositoryID(), UserID: order.UserID, Type: model.CreditLedgerPaymentTopup,
		AmountMicrocredits: order.CreditsMicrocredits, PaymentOrderID: order.ID,
		ReferenceKey: &referenceKey, Note: order.ProductName + " · 在线支付充值",
	}
	if order.ProductKind == model.TopupProductKindMembership {
		entry.Type = model.CreditLedgerMembershipBonus
		entry.Note = order.ProductName + " · 购买会员赠送"
	}
	created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&entry)
	if created.Error != nil {
		return created.Error
	}
	if created.RowsAffected == 0 {
		// A credited order is handled above. Reaching this branch means a
		// ledger row exists while the order is still non-terminal, so treating
		// the operation as successful would hide an inconsistent credit state.
		return ErrPaymentOrderStateConflict
	}
	account := model.CreditAccount{UserID: order.UserID}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
		return err
	}
	// 会员赠送与实付充值都通过支付订单入账，但前者是可确认的赠送来源，后者才是充值来源。
	sourceColumn := generalAvailableColumn(creditSourceForLedgerType(entry.Type))
	accountUpdate := tx.Model(&model.CreditAccount{}).
		Where("user_id = ? AND available_microcredits <= ?", order.UserID, maxPaymentCreditBalance-order.CreditsMicrocredits).
		Updates(map[string]any{
			"available_microcredits": gorm.Expr("available_microcredits + ?", order.CreditsMicrocredits),
			sourceColumn:             gorm.Expr(sourceColumn+" + ?", order.CreditsMicrocredits),
			"version":                gorm.Expr("version + 1"), "updated_at": now,
		})
	if accountUpdate.Error != nil {
		return accountUpdate.Error
	}
	if accountUpdate.RowsAffected != 1 {
		return ErrPaymentCreditOverflow
	}
	if err := tx.First(&account, "user_id = ?", order.UserID).Error; err != nil {
		return err
	}
	return tx.Model(&entry).Updates(map[string]any{
		"available_delta_microcredits": order.CreditsMicrocredits,
		"available_after_microcredits": account.AvailableMicrocredits,
		"reserved_after_microcredits":  account.ReservedMicrocredits,
	}).Error
}

func (r *Repository) RecordPaymentQuery(id, providerStatus string) error {
	now := time.Now()
	return r.db.Model(&model.PaymentOrder{}).Where("id = ?", id).Updates(map[string]any{
		"provider_status": providerStatus, "last_queried_at": &now, "updated_at": now,
	}).Error
}

func (r *Repository) RecordPaymentQueryFailure(id, message string) error {
	now := time.Now()
	return r.db.Model(&model.PaymentOrder{}).Where("id = ?", id).Updates(map[string]any{
		"last_queried_at": &now, "last_error": message, "updated_at": now,
	}).Error
}

func (r *Repository) MarkPaymentOrderClosed(id, providerStatus string) error {
	now := time.Now()
	return r.db.Transaction(func(tx *gorm.DB) error {
		var order model.PaymentOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
			return nil
		}
		if order.Status != model.PaymentOrderCreated && order.Status != model.PaymentOrderPending && order.Status != model.PaymentOrderClosing && order.Status != model.PaymentOrderCreateFailed {
			return ErrPaymentOrderStateConflict
		}
		if order.StockReserved {
			if err := tx.Model(&model.TopupProduct{}).Where("id = ?", order.ProductID).Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining + 1"), "updated_at": now}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.PaymentOrder{}).Where("id = ?", id).Updates(map[string]any{
			"status": model.PaymentOrderClosed, "stock_reserved": false, "provider_status": providerStatus,
			"closed_at": &now, "last_error": "", "updated_at": now,
		}).Error
	})
}

type ClaimedPaymentOrder struct {
	Order          model.PaymentOrder
	PreviousStatus model.PaymentOrderStatus
}

func (r *Repository) RestoreClosingPaymentOrder(id string, restoreStatus model.PaymentOrderStatus, message string, recordQueried bool) error {
	switch restoreStatus {
	case model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderCreateFailed:
	default:
		restoreStatus = model.PaymentOrderPending
	}
	now := time.Now()
	updates := map[string]any{
		"status": restoreStatus, "last_error": message, "updated_at": now,
	}
	if recordQueried {
		updates["last_queried_at"] = &now
	}
	return r.db.Model(&model.PaymentOrder{}).Where("id = ? AND status = ?", id, model.PaymentOrderClosing).Updates(updates).Error
}

func (r *Repository) ClaimExpiredPaymentOrders(limit int, retryAfter time.Duration, skipProviders []string) ([]ClaimedPaymentOrder, error) {
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	now := time.Now()
	claimable := []model.PaymentOrderStatus{model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderCreateFailed}
	query := r.db.Where(
		"(status IN ? AND expires_at <= ?) OR (status = ? AND updated_at <= ?)",
		claimable, now, model.PaymentOrderClosing, now.Add(-2*time.Minute),
	)
	if retryAfter > 0 {
		query = query.Where("(last_error = '' OR last_queried_at IS NULL OR last_queried_at <= ?)", now.Add(-retryAfter))
	}
	if len(skipProviders) > 0 {
		query = query.Where("provider_id NOT IN ?", skipProviders)
	}
	var candidates []model.PaymentOrder
	if err := query.Order("updated_at asc, expires_at asc, id asc").Limit(limit).Find(&candidates).Error; err != nil {
		return nil, err
	}
	claimed := make([]ClaimedPaymentOrder, 0, len(candidates))
	for _, candidate := range candidates {
		previousStatus := candidate.Status
		updateQuery := r.db.Model(&model.PaymentOrder{}).Where("id = ? AND status = ?", candidate.ID, candidate.Status)
		if candidate.Status == model.PaymentOrderClosing {
			updateQuery = updateQuery.Where("updated_at = ?", candidate.UpdatedAt)
		}
		updated := updateQuery.Updates(map[string]any{"status": model.PaymentOrderClosing, "updated_at": time.Now()})
		if updated.Error != nil {
			return claimed, updated.Error
		}
		if updated.RowsAffected == 1 {
			candidate.Status = model.PaymentOrderClosing
			claimed = append(claimed, ClaimedPaymentOrder{Order: candidate, PreviousStatus: previousStatus})
		}
	}
	return claimed, nil
}

func (r *Repository) PaymentOrdersNeedingQuery(cutoff time.Time, limit int, skipProviders []string) ([]model.PaymentOrder, error) {
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	now := time.Now()
	query := r.db.Where(
		"status IN ? AND expires_at > ? AND ((last_queried_at IS NULL AND created_at <= ?) OR last_queried_at <= ?)",
		[]model.PaymentOrderStatus{model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderCreateFailed},
		now, cutoff, cutoff,
	)
	if len(skipProviders) > 0 {
		query = query.Where("provider_id NOT IN ?", skipProviders)
	}
	var items []model.PaymentOrder
	err := query.
		Order("CASE WHEN last_queried_at IS NULL THEN 0 ELSE 1 END asc, last_queried_at asc, created_at asc, id asc").
		Limit(limit).Find(&items).Error
	return items, err
}

func (r *Repository) AdminPaymentOrders(filter PaymentOrderFilter, limit, offset int) ([]model.PaymentOrder, int64, error) {
	var items []model.PaymentOrder
	var total int64
	query := r.paymentOrderQuery(filter)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("created_at desc, id desc").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

func (r *Repository) paymentOrderQuery(filter PaymentOrderFilter) *gorm.DB {
	query := r.db.Model(&model.PaymentOrder{})
	if normalized := strings.TrimSpace(filter.Status); normalized != "" && normalized != "all" {
		query = query.Where("status = ?", normalized)
	}
	if normalized := strings.TrimSpace(filter.Keyword); normalized != "" {
		like := "%" + normalized + "%"
		users := r.db.Model(&model.User{}).Select("id").Where("LOWER(username) LIKE ? OR LOWER(display_name) LIKE ? OR LOWER(email) LIKE ?", strings.ToLower(like), strings.ToLower(like), strings.ToLower(like))
		query = query.Where("merchant_order_no LIKE ? OR provider_trade_no LIKE ? OR user_id = ? OR user_id IN (?)", like, like, normalized, users)
	}
	if filter.ProviderID != "" && filter.ProviderID != "all" {
		query = query.Where("provider_id = ?", filter.ProviderID)
	}
	column := "created_at"
	switch filter.TimeField {
	case "paid":
		column = "provider_paid_at"
	case "credited":
		column = "credited_at"
	}
	if !filter.From.IsZero() {
		query = query.Where(column+" >= ?", filter.From)
	}
	if !filter.Until.IsZero() {
		query = query.Where(column+" < ?", filter.Until)
	}
	return query
}

// BeginPaymentReconciliation creates or safely reuses the single daily run
// for a provider. A recently running job is left alone so two workers cannot
// reconcile and grant the same missing credit concurrently.
func (r *Repository) BeginPaymentReconciliation(run *model.PaymentReconciliationRun) (*model.PaymentReconciliationRun, bool, error) {
	if run == nil {
		return nil, false, errors.New("payment reconciliation run is nil")
	}
	var current model.PaymentReconciliationRun
	started := false
	run.AttemptID = run.ID
	run.Status = model.PaymentReconciliationRunning
	run.StartedAt = time.Now()
	err := r.db.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("provider_id = ? AND bill_date = ?", run.ProviderID, run.BillDate).
			First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			created := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "provider_id"}, {Name: "bill_date"}},
				DoNothing: true,
			}).Create(run)
			if created.Error != nil {
				return created.Error
			}
			if created.RowsAffected == 1 {
				current = *run
				started = true
				return nil
			}
			// Another worker won the unique-key race. Reload and apply the
			// same running/cooldown rules instead of surfacing a conflict.
			if reloadErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("provider_id = ? AND bill_date = ?", run.ProviderID, run.BillDate).
				First(&current).Error; reloadErr != nil {
				return reloadErr
			}
			err = nil
		}
		if err != nil {
			return err
		}
		now := time.Now()
		if current.Status == model.PaymentReconciliationRunning && current.UpdatedAt.After(now.Add(-30*time.Minute)) {
			return nil
		}
		if run.StartedBy == "system" && (current.Status == model.PaymentReconciliationCompleted || current.UpdatedAt.After(now.Add(-30*time.Minute))) {
			return nil
		}
		updates := map[string]any{
			"status": model.PaymentReconciliationRunning, "attempt_id": run.AttemptID,
			"started_by": run.StartedBy, "started_at": now, "completed_at": nil,
			"updated_at": now,
		}
		if current.BillImportedAt == nil || current.Status == model.PaymentReconciliationCompleted {
			updates["bill_imported_at"] = nil
			updates["config_id"] = run.ConfigID
		}
		if err := tx.Model(&model.PaymentReconciliationRun{}).Where("id = ?", current.ID).Updates(updates).Error; err != nil {
			return err
		}
		id := current.ID
		current = model.PaymentReconciliationRun{}
		started = true
		return tx.First(&current, "id = ?", id).Error
	})
	return &current, started, err
}

func paymentReconciliationAttempt(db *gorm.DB, run *model.PaymentReconciliationRun) *gorm.DB {
	return db.Model(&model.PaymentReconciliationRun{}).
		Where("id = ? AND attempt_id = ? AND status = ?", run.ID, run.AttemptID, model.PaymentReconciliationRunning)
}

func requirePaymentReconciliationUpdate(update *gorm.DB) error {
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected != 1 {
		return errors.New("payment reconciliation attempt is no longer running")
	}
	return nil
}

func (r *Repository) ImportPaymentReconciliationBill(run *model.PaymentReconciliationRun, items []model.PaymentReconciliationItem) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := requirePaymentReconciliationUpdate(paymentReconciliationAttempt(tx, run).Updates(map[string]any{
			"bill_imported_at": time.Now(), "total_items": len(items), "match_items": 0, "recovered_items": 0, "error_items": 0,
		})); err != nil {
			return err
		}
		if err := tx.Where("run_id = ?", run.ID).Delete(&model.PaymentReconciliationItem{}).Error; err != nil {
			return err
		}
		if len(items) > 0 {
			return tx.CreateInBatches(items, 200).Error
		}
		return nil
	})
}

func (r *Repository) UncheckedPaymentReconciliationItems(runID string) ([]model.PaymentReconciliationItem, error) {
	var items []model.PaymentReconciliationItem
	err := r.db.Where("run_id = ? AND result = ?", runID, model.PaymentReconciliationUnchecked).
		Order("CASE WHEN checked_at IS NULL THEN 0 ELSE 1 END, checked_at, id").Find(&items).Error
	return items, err
}

func (r *Repository) SavePaymentReconciliationItem(run *model.PaymentReconciliationRun, item *model.PaymentReconciliationItem) error {
	return requirePaymentReconciliationUpdate(r.db.Model(&model.PaymentReconciliationItem{}).
		Where("id = ? AND run_id IN (?) AND result = ?", item.ID, paymentReconciliationAttempt(r.db, run).Select("id"), model.PaymentReconciliationUnchecked).
		Updates(map[string]any{"payment_order_id": item.PaymentOrderID, "result": item.Result,
			"resolved": item.Resolved, "detail": item.Detail, "checked_at": time.Now()}))
}

func (r *Repository) FinishPaymentReconciliation(run *model.PaymentReconciliationRun, message string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		attempt := paymentReconciliationAttempt(tx, run)
		var saved model.PaymentReconciliationRun
		if err := attempt.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&saved).Error; err != nil {
			return err
		}
		updates := map[string]any{"status": model.PaymentReconciliationFailed, "error": message, "completed_at": time.Now()}
		if saved.BillImportedAt != nil {
			var counts []struct {
				Result model.PaymentReconciliationResult
				Count  int
			}
			if err := tx.Model(&model.PaymentReconciliationItem{}).Where("run_id = ?", run.ID).
				Select("result, count(*) AS count").Group("result").Scan(&counts).Error; err != nil {
				return err
			}
			matched, recovered, failed, unchecked := 0, 0, 0, 0
			for _, count := range counts {
				switch count.Result {
				case model.PaymentReconciliationMatched:
					matched = count.Count
				case model.PaymentReconciliationRecovered:
					recovered = count.Count
				case model.PaymentReconciliationUnchecked:
					unchecked = count.Count
				default:
					failed += count.Count
				}
			}
			updates["match_items"], updates["recovered_items"], updates["error_items"] = matched, recovered, failed
			if message == "" && unchecked == 0 {
				updates["status"] = model.PaymentReconciliationCompleted
			} else if message == "" {
				updates["error"] = "部分账单明细尚未完成，等待补跑"
			}
		} else if message == "" {
			updates["error"] = "渠道账单尚未导入"
		}
		return requirePaymentReconciliationUpdate(paymentReconciliationAttempt(tx, run).Updates(updates))
	})
}

func (r *Repository) PaymentReconciliationRun(id string) (*model.PaymentReconciliationRun, error) {
	var run model.PaymentReconciliationRun
	return &run, r.db.First(&run, "id = ?", strings.TrimSpace(id)).Error
}

func (r *Repository) PaymentReconciliationRunsBetween(providerID, from, to string) ([]model.PaymentReconciliationRun, error) {
	var runs []model.PaymentReconciliationRun
	err := r.db.Where("provider_id = ? AND bill_date BETWEEN ? AND ?", providerID, from, to).Find(&runs).Error
	return runs, err
}

func (r *Repository) AdminPaymentReconciliationRuns(filter PaymentReconciliationFilter, limit, offset int) ([]model.PaymentReconciliationRun, int64, error) {
	var runs []model.PaymentReconciliationRun
	var total int64
	query := r.paymentReconciliationQuery(filter)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("bill_date desc, started_at desc, id desc").Limit(limit).Offset(offset).Find(&runs).Error
	return runs, total, err
}

func (r *Repository) paymentReconciliationQuery(filter PaymentReconciliationFilter) *gorm.DB {
	query := r.db.Model(&model.PaymentReconciliationRun{})
	if normalized := strings.TrimSpace(filter.ProviderID); normalized != "" && normalized != "all" {
		query = query.Where("provider_id = ?", normalized)
	}
	if normalized := strings.TrimSpace(filter.Status); normalized != "" && normalized != "all" {
		query = query.Where("status = ?", normalized)
	}
	if filter.From != "" {
		query = query.Where("bill_date >= ?", filter.From)
	}
	if filter.To != "" {
		query = query.Where("bill_date <= ?", filter.To)
	}
	return query
}

func (r *Repository) PaymentReconciliationItems(runID, result string, limit, offset int) ([]model.PaymentReconciliationItem, int64, error) {
	var items []model.PaymentReconciliationItem
	var total int64
	query := r.paymentReconciliationItemsQuery(runID, result)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("resolved asc, created_at asc, id asc").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

func (r *Repository) CreditedPaymentOrdersBetween(providerID string, start, end time.Time) ([]model.PaymentOrder, error) {
	var orders []model.PaymentOrder
	err := r.db.Where(
		"provider_id = ? AND status = ? AND provider_paid_at >= ? AND provider_paid_at < ?",
		strings.TrimSpace(providerID), model.PaymentOrderCredited, start, end,
	).Order("provider_paid_at asc").Find(&orders).Error
	return orders, err
}

// UnresolvedPaymentOrderCandidateCountOverlapping reports whether an order
// whose payment outcome is still ambiguous overlaps the bill day. Closed
// orders have already been confirmed unpaid by query/close, while credited
// orders are checked separately against the provider bill.
func (r *Repository) UnresolvedPaymentOrderCandidateCountOverlapping(providerID string, start, end time.Time) (int64, error) {
	var count int64
	err := r.db.Model(&model.PaymentOrder{}).
		Where("provider_id = ? AND status IN ? AND created_at < ? AND expires_at >= ?", strings.TrimSpace(providerID), []model.PaymentOrderStatus{
			model.PaymentOrderCreated, model.PaymentOrderPending, model.PaymentOrderClosing, model.PaymentOrderCreateFailed,
		}, end, start).
		Count(&count).Error
	return count, err
}
