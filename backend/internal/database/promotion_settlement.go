package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migratePromotionSettlement(tx *gorm.DB) error {
	// 账单表不存在时（官方迁移账本重放的精简夹具）只建推广自己的表；生产库一定有该表。
	if !tx.Migrator().HasTable("billing_orders") {
		return tx.AutoMigrate(&model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionProof{}, &model.PromotionRefund{}, &model.PromotionJob{})
	}
	for _, field := range []string{"SettledAtNS", "UsageSpecJSON", "SettledRefundMicrocredits"} {
		if !tx.Migrator().HasColumn(&model.BillingOrder{}, field) {
			if err := tx.Migrator().AddColumn(&model.BillingOrder{}, field); err != nil {
				return err
			}
		}
	}
	// One-time normalization preserves nanosecond boundaries and mixed historical
	// SQLite timezones. Daily aggregation then uses indexed integer comparisons.
	var batch []model.BillingOrder
	if err := tx.Select("id", "settled_at", "price_selector_json", "usage_spec_json").FindInBatches(&batch, 500, func(_ *gorm.DB, _ int) error {
		for _, order := range batch {
			ns := int64(0)
			if order.SettledAt != nil {
				ns = order.SettledAt.UnixNano()
			}
			updates := map[string]any{"settled_at_ns": ns}
			// A selector is not a complete historical usage snapshot.
			if order.UsageSpecJSON == "" || order.UsageSpecJSON == "{}" {
				updates["usage_spec_json"] = model.BillingUsageSpecFromSelector(order.PriceSelectorJSON)
			}
			if err := tx.Model(&model.BillingOrder{}).Where("id = ?", order.ID).UpdateColumns(updates).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error; err != nil {
		return err
	}
	if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_billing_summary_time ON billing_orders (user_id, status, settled_at_ns)").Error; err != nil {
		return err
	}
	return tx.AutoMigrate(&model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionProof{}, &model.PromotionRefund{}, &model.PromotionJob{})
}
