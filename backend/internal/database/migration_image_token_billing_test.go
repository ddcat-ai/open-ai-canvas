package database

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
	"yingce/backend/internal/model"
)

func TestImageTokenBillingMigrationAddsOnlyNewColumns(t *testing.T) {
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:image-token-billing-migration?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"CREATE TABLE channel_model_price_tiers (id TEXT PRIMARY KEY)",
		"CREATE TABLE billing_orders (id TEXT PRIMARY KEY, amount_microcredits INTEGER)",
		"CREATE TABLE logical_models (id TEXT PRIMARY KEY)",
		"CREATE TABLE api_call_logs (id TEXT PRIMARY KEY)",
		"INSERT INTO billing_orders (id, amount_microcredits) VALUES ('old', 456)",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migrateImageTokenBilling(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, check := range []struct {
		entity any
		column string
	}{
		{&model.ChannelModelPriceTier{}, "image_token_pricing"},
		{&model.ChannelModelPriceTier{}, "cost_image_token_pricing"},
		{&model.BillingOrder{}, "image_token_pricing"},
		{&model.BillingOrder{}, "cost_image_token_pricing"},
		{&model.BillingOrder{}, "image_token_usage"},
		{&model.LogicalModel{}, "image_token_pricing"},
		{&model.ApiCallLog{}, "image_token_usage"},
	} {
		if !db.Migrator().HasColumn(check.entity, check.column) {
			t.Fatalf("missing column %s on %T", check.column, check.entity)
		}
	}
	var result struct {
		Amount  int64
		Pricing *string
		Usage   *string
	}
	if err := db.Raw("SELECT amount_microcredits AS amount, image_token_pricing AS pricing, image_token_usage AS usage FROM billing_orders WHERE id = 'old'").Scan(&result).Error; err != nil {
		t.Fatal(err)
	}
	if result.Amount != 456 || result.Pricing != nil || result.Usage != nil {
		t.Fatalf("historical order changed: %#v", result)
	}
}
