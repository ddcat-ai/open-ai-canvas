package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migrateImageTokenBilling(tx *gorm.DB) error {
	for _, change := range []struct {
		entity  any
		columns []string
	}{
		{&model.ChannelModelPriceTier{}, []string{"image_token_pricing", "cost_image_token_pricing"}},
		{&model.BillingOrder{}, []string{"image_token_pricing", "cost_image_token_pricing", "image_token_usage"}},
		{&model.LogicalModel{}, []string{"image_token_pricing"}},
		{&model.ApiCallLog{}, []string{"image_token_usage"}},
	} {
		if !tx.Migrator().HasTable(change.entity) {
			continue
		}
		for _, column := range change.columns {
			if !tx.Migrator().HasColumn(change.entity, column) {
				if err := tx.Migrator().AddColumn(change.entity, column); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
