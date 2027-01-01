package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// New orders capture their original payer. Never reassign historical consumption or rewrite approved statements.
func migratePromotionCompanyPayer(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&model.BillingOrder{}) {
		return nil
	}
	for _, field := range []string{"PromotionSubjectKey", "PromotionPartnerID", "PromotionAttributionState"} {
		if !tx.Migrator().HasColumn(&model.BillingOrder{}, field) {
			if err := tx.Migrator().AddColumn(&model.BillingOrder{}, field); err != nil {
				return err
			}
		}
	}
	return tx.Exec("CREATE INDEX IF NOT EXISTS idx_billing_promotion_attribution ON billing_orders (promotion_partner_id, promotion_subject_key, settled_at_ns)").Error
}
