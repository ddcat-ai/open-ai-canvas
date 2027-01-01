package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migratePromotionCap(tx *gorm.DB) error {
	backfillNominal := map[string]bool{}
	for _, table := range []string{"promotion_statements", "promotion_summaries"} {
		backfillNominal[table] = !tx.Migrator().HasColumn(table, "nominal_numerator")
	}
	// 账单表不存在时（官方迁移账本重放的精简夹具）跳过加列；生产库一定有该表。
	if tx.Migrator().HasTable("billing_orders") && !tx.Migrator().HasColumn(&model.BillingOrder{}, "SettledCostMicrocredits") {
		if err := tx.Migrator().AddColumn(&model.BillingOrder{}, "SettledCostMicrocredits"); err != nil {
			return err
		}
	}
	if err := tx.AutoMigrate(&model.PromotionCapPolicy{}, &model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionRefund{}); err != nil {
		return err
	}
	for _, table := range []string{"promotion_statements", "promotion_summaries"} {
		if !backfillNominal[table] {
			continue
		}
		if err := tx.Exec("UPDATE " + table + " SET nominal_numerator = commission_numerator").Error; err != nil {
			return err
		}
	}
	// 历史订单的结算成本不在此回填：候选的成本口径依赖下单时固化的快照，
	// 迁移里无法还原；新结算由 repository.applyPromotionSettlement 写入。
	return nil
}
