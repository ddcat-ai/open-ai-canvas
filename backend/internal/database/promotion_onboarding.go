package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migratePromotionOnboarding(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.PromotionPayoutAccount{}, &model.PromotionNoticeAcceptance{}); err != nil {
		return err
	}
	if !tx.Migrator().HasColumn(&model.PromotionStatement{}, "PayoutAccountID") {
		return tx.Migrator().AddColumn(&model.PromotionStatement{}, "PayoutAccountID")
	}
	return nil
}
