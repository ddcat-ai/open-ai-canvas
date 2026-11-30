package repository

import (
	"errors"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func reserveTaskPlanQuota(tx *gorm.DB, order *model.BillingOrder, directive *PlanQuotaDirective) (int64, error) {
	if directive == nil || directive.SubscriptionID == "" || order.ReservedAmountMicrocredits <= 0 {
		return 0, nil
	}
	now := time.Now()
	if order.CreatedAt.IsZero() {
		order.CreatedAt = now
	}
	sub, plan, err := activeBillingSubscription(tx, order, directive.SubscriptionID, now)
	if err != nil || sub == nil || plan == nil {
		return 0, err
	}
	amount, err := reserveSubscriptionQuota(tx, sub, plan, order.ID, order.ReservedAmountMicrocredits, now)
	if err == nil && amount > 0 {
		order.PlanSubscriptionID = sub.ID
	}
	return amount, err
}

func activeBillingSubscription(tx *gorm.DB, order *model.BillingOrder, subscriptionID string, now time.Time) (*model.UserSubscription, *model.SubscriptionPlan, error) {
	var sub model.UserSubscription
	query := tx.Where("id = ? AND user_id = ? AND status = ? AND start_at <= ? AND expire_at > ?",
		subscriptionID, order.UserID, model.SubscriptionStatusActive, now, now)
	if tx.Dialector.Name() == "postgres" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.First(&sub).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	var plan model.SubscriptionPlan
	if err := tx.Where("id = ? AND deleted_at IS NULL", sub.PlanID).First(&plan).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if !plan.AllowedScope().Allows(order.ChannelID, order.ChannelModelID) {
		return nil, nil, nil
	}
	return &sub, &plan, nil
}

func extendSettledPlanQuota(tx *gorm.DB, order *model.BillingOrder, needed int64) (int64, error) {
	if needed <= 0 || order.PlanSubscriptionID == "" {
		return 0, nil
	}
	now := time.Now()
	sub, plan, err := activeBillingSubscription(tx, order, order.PlanSubscriptionID, now)
	if err != nil || sub == nil || plan == nil {
		return 0, err
	}
	return reserveSubscriptionQuota(tx, sub, plan, order.ID, needed, now)
}

func clampPlanReserved(order *model.BillingOrder, reserved int64) int64 {
	if order.PlanReservedMicrocredits <= 0 || order.PlanReservedMicrocredits > reserved {
		return 0
	}
	return order.PlanReservedMicrocredits
}

func billingOrderForUpdate(tx *gorm.DB, id string, order *model.BillingOrder) error {
	if tx.Dialector.Name() == "postgres" {
		tx = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx.First(order, "id = ?", id).Error
}

// replacePlanBillingReservation recalculates the order's existing plan reservation and returns the wallet delta.
// The caller holds the wallet lock and persists the updated order in the same transaction.
func replacePlanBillingReservation(tx *gorm.DB, order *model.BillingOrder, amount int64, channelID, channelModelID string) (int64, error) {
	reserved := order.ReservedAmountMicrocredits
	if reserved <= 0 {
		reserved = order.AmountMicrocredits
	}
	originalPlan := clampPlanReserved(order, reserved)
	accountReserved := reserved - originalPlan
	if originalPlan == 0 {
		return amount - accountReserved, nil
	}
	next := *order
	next.ChannelID, next.ChannelModelID = channelID, channelModelID
	now := time.Now()
	sub, plan, err := activeBillingSubscription(tx, &next, order.PlanSubscriptionID, now)
	if err != nil {
		return 0, err
	}
	if sub != nil && amount == reserved {
		return 0, nil
	}
	if err := releaseSubscriptionQuota(tx, order.ID, originalPlan); err != nil {
		return 0, err
	}
	var planReserved int64
	if sub != nil {
		planReserved, err = reserveSubscriptionQuota(tx, sub, plan, order.ID, amount, now)
		if err != nil {
			return 0, err
		}
	}
	order.PlanReservedMicrocredits = planReserved
	if planReserved == 0 {
		order.PlanSubscriptionID = ""
	}
	return amount - planReserved - accountReserved, nil
}
