package repository

import (
	"errors"
	"slices"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrPlanPurchaseLimitReached    = errors.New("subscription purchase limit reached")
	ErrPlanPurchaseUnavailable     = errors.New("subscription plan or specification is unavailable")
	ErrPlanPendingPayment          = errors.New("subscription plan has pending payments")
	ErrPlanPurchaseSnapshotChanged = errors.New("subscription purchase terms changed")
)

func pendingSubscriptionPaymentStatuses() []model.PaymentOrderStatus {
	return []model.PaymentOrderStatus{
		model.PaymentOrderCreated, model.PaymentOrderPending,
		model.PaymentOrderClosing, model.PaymentOrderCreateFailed,
	}
}

func lockSubscriptionPurchaserTx(tx *gorm.DB, userID string) error {
	var user model.User
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, "id = ?", userID).Error
}

func lockedSubscriptionPlanTx(tx *gorm.DB, planID string) (*model.SubscriptionPlan, error) {
	var plan model.SubscriptionPlan
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&plan, "id = ? AND deleted_at IS NULL", planID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSubscriptionPlanNotFound
		}
		return nil, err
	}
	return &plan, nil
}

func purchasableSubscriptionSpecTx(tx *gorm.DB, plan *model.SubscriptionPlan, specID string) (*model.SubscriptionPlanSpec, error) {
	var spec model.SubscriptionPlanSpec
	if err := tx.First(&spec, "id = ? AND plan_id = ?", specID, plan.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSubscriptionSpecNotFound
		}
		return nil, err
	}
	if plan.Status != 0 || spec.Status != 0 {
		return nil, ErrPlanPurchaseUnavailable
	}
	return &spec, nil
}

// Pending orders occupy a purchase slot until expiry or a confirmed close.
// The purchaser row is locked before counting, so distinct keys cannot race.
func enforceSubscriptionPurchaseLimitTx(tx *gorm.DB, userID string, spec *model.SubscriptionPlanSpec, now time.Time) error {
	limitType := model.PurchaseLimitType(spec.PurchaseLimitType)
	if limitType == "" || limitType == model.PurchaseLimitNone || spec.PurchaseLimitCount <= 0 {
		return nil
	}
	query := tx.Model(&model.PaymentOrder{}).
		Where("user_id = ? AND plan_spec_id = ? AND order_kind = ?", userID, spec.ID, model.PaymentOrderKindPlan).
		Where("status = ? OR (status IN ? AND expires_at > ?)", model.PaymentOrderCredited, pendingSubscriptionPaymentStatuses(), now)
	var start time.Time
	switch limitType {
	case model.PurchaseLimitDaily:
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case model.PurchaseLimitMonthly:
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	case model.PurchaseLimitYearly:
		start = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	case model.PurchaseLimitTotal:
	default:
		return ErrPlanPurchaseUnavailable
	}
	if !start.IsZero() {
		query = query.Where("created_at >= ?", start)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count >= int64(spec.PurchaseLimitCount) {
		return ErrPlanPurchaseLimitReached
	}
	return nil
}

func matchingSubscriptionPaymentOrder(existing, requested *model.PaymentOrder) bool {
	return existing.OrderKind == model.PaymentOrderKindPlan &&
		existing.PlanSpecID == requested.PlanSpecID &&
		existing.ProductID == requested.ProductID &&
		existing.ProviderID == requested.ProviderID
}

func pendingSubscriptionSpecIDsTx(tx *gorm.DB, planID string) ([]string, error) {
	var ids []string
	err := tx.Model(&model.PaymentOrder{}).
		Where("order_kind = ? AND product_id = ? AND status IN ?", model.PaymentOrderKindPlan, planID, pendingSubscriptionPaymentStatuses()).
		Distinct("plan_spec_id").Pluck("plan_spec_id", &ids).Error
	return ids, err
}

// Keep pending orders fulfillable without adding a second snapshot contract.
// Copy, sorting and sale status may change, while paid terms must remain stable.
func validateSubscriptionPlanPendingPaymentsTx(tx *gorm.DB, existing, next *model.SubscriptionPlan, specs []model.SubscriptionPlanSpec) error {
	pendingIDs, err := pendingSubscriptionSpecIDsTx(tx, existing.ID)
	if err != nil || len(pendingIDs) == 0 {
		return err
	}
	if next == nil {
		return ErrPlanPendingPayment
	}
	oldScope, nextScope := existing.AllowedScope(), next.AllowedScope()
	slices.Sort(oldScope.ChannelIDs)
	slices.Sort(oldScope.ChannelModelIDs)
	slices.Sort(nextScope.ChannelIDs)
	slices.Sort(nextScope.ChannelModelIDs)
	if existing.QuotaConfig() != next.QuotaConfig() ||
		existing.BenefitsConfig() != next.BenefitsConfig() ||
		!slices.Equal(oldScope.ChannelIDs, nextScope.ChannelIDs) ||
		!slices.Equal(oldScope.ChannelModelIDs, nextScope.ChannelModelIDs) ||
		existing.InheritsPlanID != next.InheritsPlanID {
		return ErrPlanPendingPayment
	}
	var previous []model.SubscriptionPlanSpec
	if err := tx.Where("plan_id = ? AND id IN ?", existing.ID, pendingIDs).Find(&previous).Error; err != nil {
		return err
	}
	nextByID := make(map[string]model.SubscriptionPlanSpec, len(specs))
	for _, spec := range specs {
		nextByID[spec.ID] = spec
	}
	if len(previous) != len(pendingIDs) {
		return ErrPlanPendingPayment
	}
	for _, before := range previous {
		after, ok := nextByID[before.ID]
		if !ok || before.PriceFen != after.PriceFen || before.ValidityDays != after.ValidityDays {
			return ErrPlanPendingPayment
		}
	}
	return nil
}

func (r *Repository) ValidateSubscriptionPlanUpdate(plan *model.SubscriptionPlan, specs []model.SubscriptionPlanSpec) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		existing, err := lockedSubscriptionPlanTx(tx, plan.ID)
		if err != nil {
			return err
		}
		return validateSubscriptionPlanPendingPaymentsTx(tx, existing, plan, specs)
	})
}
