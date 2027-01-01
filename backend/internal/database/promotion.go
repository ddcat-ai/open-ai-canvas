package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migratePrivatePromotion(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.PromotionPartner{}, &model.PromotionRate{}, &model.PromotionBinding{}, &model.PromotionAudit{}); err != nil {
		return err
	}
	// 只在账单表已存在时补索引；官方迁移账本重放的精简夹具里没有该表。
	if !tx.Migrator().HasTable("billing_orders") {
		return nil
	}
	return tx.Exec("CREATE INDEX IF NOT EXISTS idx_billing_promotion_month ON billing_orders (user_id, status, settled_at)").Error
}
