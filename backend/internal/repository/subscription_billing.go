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
	if err := releaseSubscriptionQuota(tx, order.ID, originalPlan); err != nil {
		return 0, err
	}
	next := *order
	next.ChannelID, next.ChannelModelID = channelID, channelModelID
	next.ReservedAmountMicrocredits = amount
	next.PlanSubscriptionID, next.PlanReservedMicrocredits = "", 0
	planReserved, err := reserveTaskPlanQuota(tx, &next, &PlanQuotaDirective{SubscriptionID: order.PlanSubscriptionID})
	if err != nil {
		return 0, err
	}
	order.PlanReservedMicrocredits, order.PlanSubscriptionID = planReserved, next.PlanSubscriptionID
	return amount - planReserved - accountReserved, nil
}

type billingSettlementFunds struct {
	PlanConsumed    int64
	AccountConsumed int64
	AccountReserved int64
	AccountRefund   int64
	Supplement      int64
	Account         model.CreditAccount
}

// Keep account and subscription movements atomic for both token and duration billing.
func settleBillingFunds(tx *gorm.DB, order *model.BillingOrder, actual int64, requireAvailable bool, extendPlan bool) (*billingSettlementFunds, error) {
	reserved := order.ReservedAmountMicrocredits
	if reserved <= 0 {
		reserved = order.AmountMicrocredits
	}
	planReserved := clampPlanReserved(order, reserved)
	planConsumed := min(planReserved, actual)
	if extendPlan && actual > planConsumed {
		extra, err := extendSettledPlanQuota(tx, order, actual-planConsumed)
		if err != nil {
			return nil, err
		}
		planConsumed += extra
	}
	if planRelease := planReserved - min(planReserved, actual); planRelease > 0 {
		if err := releaseSubscriptionQuota(tx, order.ID, planRelease); err != nil {
			return nil, err
		}
	}
	funds := &billingSettlementFunds{
		PlanConsumed: planConsumed, AccountConsumed: actual - planConsumed,
		AccountReserved: reserved - planReserved,
	}
	accountDelta := funds.AccountReserved - funds.AccountConsumed
	funds.AccountRefund, funds.Supplement = max(accountDelta, int64(0)), max(-accountDelta, int64(0))
	if funds.AccountReserved == 0 && accountDelta == 0 && planReserved > 0 {
		return funds, nil
	}
	if order.BillingAccountID == "" {
		account := model.CreditAccount{UserID: order.UserID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return nil, err
		}
	}
	query := billingAccountQuery(tx, *order).
		Where("reserved_microcredits >= ?", funds.AccountReserved)
	if requireAvailable {
		query = query.Where("available_microcredits >= ?", funds.Supplement)
	}
	updated := query.Updates(map[string]any{
		"available_microcredits": gorm.Expr("available_microcredits + ?", accountDelta),
		"reserved_microcredits":  gorm.Expr("reserved_microcredits - ?", funds.AccountReserved),
		"version":                gorm.Expr("version + 1"), "updated_at": time.Now(),
	})
	if updated.Error != nil {
		return nil, updated.Error
	}
	if updated.RowsAffected != 1 {
		return nil, ErrInsufficientCredits
	}
	if err := billingAccountQuery(tx, *order).First(&funds.Account).Error; err != nil {
		return nil, err
	}
	return funds, nil
}
