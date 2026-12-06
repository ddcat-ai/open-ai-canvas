package repository

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/invite"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *Repository) CreatePaymentOrder(order *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	var existing model.PaymentOrder
	created := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockSubscriptionPurchaserTx(tx, order.UserID); err != nil {
			return err
		}
		if err := tx.First(&existing, "user_id = ? AND idempotency_key = ?", order.UserID, order.IdempotencyKey).Error; err == nil {
			if !matchingSubscriptionPaymentOrder(&existing, order) {
				return ErrPaymentOrderStateConflict
			}
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if order.OrderKind != model.PaymentOrderKindPlan {
			return ErrPaymentOrderStateConflict
		}
		plan, err := lockedSubscriptionPlanTx(tx, order.ProductID)
		if err != nil {
			return err
		}
		spec, err := purchasableSubscriptionSpecTx(tx, plan, order.PlanSpecID)
		if err != nil {
			return err
		}
		if spec.PriceFen <= 0 || spec.PriceFen != order.AmountFen {
			return ErrPlanPurchaseSnapshotChanged
		}
		if err := enforceSubscriptionPurchaseLimitTx(tx, order.UserID, spec, time.Now()); err != nil {
			return err
		}
		result := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}, {Name: "idempotency_key"}}, DoNothing: true,
		}).Create(order)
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
		if !matchingSubscriptionPaymentOrder(&existing, order) {
			return ErrPaymentOrderStateConflict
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

func (r *Repository) completePlanPaymentOrderTx(tx *gorm.DB, order *model.PaymentOrder, evidence PaymentEvidence, granted *bool, rewards *invite.InviteRewardInstruction) error {

	chargeAmount, chargeCurrency := order.SettlementAmount()
	if chargeAmount != evidence.AmountFen || chargeCurrency != evidence.Currency || strings.TrimSpace(evidence.ProviderTradeNo) == "" {
		return ErrPaymentEvidenceMismatch
	}
	if order.AmountFen <= 0 || order.PlanSpecID == "" {
		return ErrPaymentOrderStateConflict
	}
	if order.Status == model.PaymentOrderCredited {
		if order.ProviderTradeNo == nil || strings.TrimSpace(*order.ProviderTradeNo) != strings.TrimSpace(evidence.ProviderTradeNo) {
			return ErrPaymentEvidenceMismatch
		}
		return nil
	}
	var duplicate int64
	if err := tx.Model(&model.PaymentOrder{}).Where("provider_id = ? AND provider_trade_no = ? AND id <> ?", order.ProviderID, evidence.ProviderTradeNo, order.ID).Count(&duplicate).Error; err != nil {
		return err
	}
	if duplicate > 0 {
		return ErrPaymentTradeNoConflict
	}
	var spec model.SubscriptionPlanSpec
	if err := tx.Where("id = ?", order.PlanSpecID).First(&spec).Error; err != nil {
		return err
	}
	var plan model.SubscriptionPlan
	if err := tx.Where("id = ? AND deleted_at IS NULL", spec.PlanID).First(&plan).Error; err != nil {
		return err
	}
	validityDays := spec.ValidityDays
	if validityDays <= 0 {
		validityDays = 30
	}
	snapshot, err := plan.SnapshotJSON(&spec)
	if err != nil {
		return err
	}
	if _, _, err := grantUserSubscriptionTx(tx, order.UserID, SubscriptionGrantRequest{
		PlanID: plan.ID, SpecID: spec.ID, Source: model.SubscriptionSourcePurchase,
		ValidityDays: validityDays, PaymentOrderID: order.ID, PlanSnapshotJSON: snapshot,
	}); err != nil {
		return err
	}
	now, paidAt := time.Now(), evidence.PaidAt
	if paidAt.IsZero() {
		paidAt = now
	}
	tradeNo := evidence.ProviderTradeNo
	updated := tx.Model(&model.PaymentOrder{}).Where("id = ? AND status <> ?", order.ID, model.PaymentOrderCredited).Updates(map[string]any{
		"status": model.PaymentOrderCredited, "provider_trade_no": &tradeNo,
		"provider_status": evidence.ProviderStatus, "provider_paid_at": &paidAt,
		"credited_at": &now, "last_error": "", "updated_at": now,
	})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return ErrPaymentOrderStateConflict
	}
	if err := r.GrantInviteRewardsTx(tx, order, rewards); err != nil {
		return err
	}
	*granted = true
	return tx.First(order, "id = ?", order.ID).Error
}

func (r *Repository) UserPaymentOrdersPage(userID string, statuses []string, limit, offset int) ([]model.PaymentOrder, int64, error) {
	query := r.db.Model(&model.PaymentOrder{}).Where("user_id = ?", userID)
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]model.PaymentOrder, 0)
	err := query.Order("created_at desc, id desc").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}
