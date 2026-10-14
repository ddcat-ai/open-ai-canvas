package database

import (
	"fmt"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Rebuild quota allocations before enabling the shared subscription caps.
func migrateSubscriptionQuotaCaps(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.SubscriptionQuotaAllocation{}); err != nil {
		return err
	}
	if !tx.Migrator().HasTable(&model.BillingOrder{}) || !tx.Migrator().HasTable(&model.SubscriptionQuotaGrant{}) {
		return nil
	}
	if !tx.Migrator().HasColumn(&model.BillingOrder{}, "PlanConsumedMicrocredits") {
		if err := tx.Migrator().AddColumn(&model.BillingOrder{}, "PlanConsumedMicrocredits"); err != nil {
			return err
		}
	}
	lastID := ""
	for {
		var orders []model.BillingOrder
		if err := tx.Select("id", "user_id", "plan_subscription_id", "plan_reserved_microcredits", "actual_amount_microcredits", "status", "created_at").
			Where("id > ? AND plan_reserved_microcredits > 0", lastID).
			Order("id asc").Limit(200).Find(&orders).Error; err != nil {
			return err
		}
		if len(orders) == 0 {
			break
		}
		for _, order := range orders {
			if order.PlanSubscriptionID == "" {
				return fmt.Errorf("账单 %s 缺少套餐订阅 ID", order.ID)
			}
			consumed := int64(0)
			applied := int64(0)
			switch order.Status {
			case model.BillingStatusSettled:
				consumed = min(order.PlanReservedMicrocredits, max(order.ActualAmountMicrocredits, int64(0)))
				if consumed > 0 && tx.Migrator().HasTable(&model.CreditLedgerEntry{}) {
					var restored int64
					if err := tx.Model(&model.CreditLedgerEntry{}).
						Where("billing_order_id = ? AND type = ? AND available_delta_microcredits = ? AND reserved_delta_microcredits = 0",
							order.ID, model.CreditLedgerConsume, -order.ActualAmountMicrocredits).
						Count(&restored).Error; err != nil {
						return err
					}
					if restored > 0 {
						consumed = 0
					}
				}
				applied = consumed
			case model.BillingStatusReserved, model.BillingStatusRunning, model.BillingStatusUncertain:
				applied = order.PlanReservedMicrocredits
			case model.BillingStatusRefunded:
			default:
				return fmt.Errorf("账单 %s 的状态 %s 无法重建套餐额度", order.ID, order.Status)
			}
			if err := tx.Model(&model.BillingOrder{}).Where("id = ?", order.ID).
				UpdateColumn("plan_consumed_microcredits", consumed).Error; err != nil {
				return err
			}
			var grants []model.SubscriptionQuotaGrant
			if err := tx.Where("subscription_id = ? AND period_start_at <= ? AND period_end_at > ?",
				order.PlanSubscriptionID, order.CreatedAt, order.CreatedAt).Find(&grants).Error; err != nil {
				return err
			}
			if len(grants) == 0 {
				return fmt.Errorf("账单 %s 缺少对应的套餐额度窗口", order.ID)
			}
			for _, grant := range grants {
				allocation := model.SubscriptionQuotaAllocation{
					BillingOrderID: order.ID, GrantID: grant.ID,
					ReservedMicrocredits: order.PlanReservedMicrocredits, AppliedMicrocredits: applied,
					CreatedAt: order.CreatedAt, UpdatedAt: time.Now(),
				}
				if err := tx.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "billing_order_id"}, {Name: "grant_id"}},
					DoUpdates: clause.AssignmentColumns([]string{"reserved_microcredits", "applied_microcredits", "updated_at"}),
				}).Create(&allocation).Error; err != nil {
					return err
				}
			}
		}
		lastID = orders[len(orders)-1].ID
	}
	return tx.Exec(`UPDATE subscription_quota_grants
		SET used_microcredits = COALESCE((SELECT SUM(applied_microcredits)
			FROM subscription_quota_allocations WHERE grant_id = subscription_quota_grants.id), 0)`).Error
}
