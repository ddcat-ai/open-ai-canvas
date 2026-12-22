package database

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestMigrateReferenceVideoBillingKeepsExistingTokenVideoCharges(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:migration-reference-video-billing-v88?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ChannelModel{}, &model.ChannelModelPriceTier{}, &model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	models := []model.ChannelModel{
		{ID: "video-token", ChannelID: "c", ModelKey: "video-token", Capability: "video"},
		{ID: "video-mixed", ChannelID: "c", ModelKey: "video-mixed", Capability: "video"},
		{ID: "video-second", ChannelID: "c", ModelKey: "video-second", Capability: "video"},
		{ID: "text-token", ChannelID: "c", ModelKey: "text-token", Capability: "text"},
	}
	costed := model.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 6_000_000}
	tiers := []model.ChannelModelPriceTier{
		{ID: "t1", ChannelModelID: "video-token", SelectorKey: "{}", BillingMode: "token", OutputTokenPriceMicrocredits: 16_000_000, CostPricing: costed},
		{ID: "t2", ChannelModelID: "video-token", SelectorKey: `{"vquality":"1080p"}`, BillingMode: "token", OutputTokenPriceMicrocredits: 20_000_000},
		{ID: "t3", ChannelModelID: "video-mixed", SelectorKey: "{}", BillingMode: "token", OutputTokenPriceMicrocredits: 16_000_000, CostPricing: costed},
		{ID: "t4", ChannelModelID: "video-mixed", SelectorKey: `{"vquality":"1080p"}`, BillingMode: "per_second", UnitPriceMicrocredits: 1_000_000},
		{ID: "t5", ChannelModelID: "video-second", SelectorKey: "{}", BillingMode: "per_second", UnitPriceMicrocredits: 1_000_000},
		{ID: "t6", ChannelModelID: "text-token", SelectorKey: "{}", BillingMode: "token", OutputTokenPriceMicrocredits: 3_000_000},
	}
	if err := db.Create(&models).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&tiers).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateReferenceVideoBilling(db); err != nil {
		t.Fatal(err)
	}
	if err := migrateReferenceVideoCostPrice(db); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"cost_reference_video_unit_price_microcredits", "cost_reference_video_output_token_price_microcredits"} {
		if !db.Migrator().HasColumn(&model.ChannelModelPriceTier{}, column) || !db.Migrator().HasColumn(&model.BillingOrder{}, column) {
			t.Fatalf("missing cost column %s", column)
		}
	}
	wantEnabled := map[string]bool{"video-token": true}
	var saved []model.ChannelModel
	if err := db.Find(&saved).Error; err != nil {
		t.Fatal(err)
	}
	for _, item := range saved {
		if item.ReferenceVideoBilling != wantEnabled[item.ID] {
			t.Fatalf("%s referenceVideoBilling = %v", item.ID, item.ReferenceVideoBilling)
		}
	}
	var savedTiers []model.ChannelModelPriceTier
	if err := db.Find(&savedTiers).Error; err != nil {
		t.Fatal(err)
	}
	for _, tier := range savedTiers {
		want, wantCost := int64(0), int64(0)
		if tier.ChannelModelID == "video-token" {
			want, wantCost = tier.OutputTokenPriceMicrocredits, tier.CostPricing.OutputTokenPriceMicrocredits
		}
		if tier.ReferenceVideoOutputTokenPriceMicrocredits != want || tier.ReferenceVideoUnitPriceMicrocredits != 0 {
			t.Fatalf("tier %s reference prices = %d/%d, want token %d", tier.ID, tier.ReferenceVideoUnitPriceMicrocredits, tier.ReferenceVideoOutputTokenPriceMicrocredits, want)
		}
		// 自动开启的模型挂参考视频后按带参考视频成本价记成本：回填为现有成本价，成本不会变成 0。
		if tier.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits != wantCost || tier.CostPricing.ReferenceVideoUnitPriceMicrocredits != 0 {
			t.Fatalf("tier %s reference cost = %d/%d, want token %d", tier.ID, tier.CostPricing.ReferenceVideoUnitPriceMicrocredits, tier.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits, wantCost)
		}
	}
}

func TestMigrateVideoInputPricingPreservesOldOrder(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:migration-video-input-pricing?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE billing_orders (id TEXT PRIMARY KEY, quantity INTEGER, unit_price_microcredits INTEGER, reference_video_billed BOOLEAN)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO billing_orders VALUES ('old', 15, 54, true)").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrateVideoInputPricing(db); err != nil {
			t.Fatal(err)
		}
	}
	var order model.BillingOrder
	if err := db.First(&order, "id = ?", "old").Error; err != nil {
		t.Fatal(err)
	}
	if order.VideoInputSeconds != 0 || order.VideoInputFormulaTokens != 0 || order.CostVideoInputSeconds != 0 || order.CostVideoInputFormulaTokens != 0 || order.Quantity != 15 || order.UnitPriceMicrocredits != 54 || !order.ReferenceVideoBilled {
		t.Fatalf("changed old order: %+v", order)
	}
}

func TestMigrateVideoUsageSourcesPreservesExistingRows(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:migration-video-usage-sources?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE TABLE billing_orders (id TEXT PRIMARY KEY, output_tokens INTEGER)",
		"CREATE TABLE api_call_logs (id TEXT PRIMARY KEY, output_tokens INTEGER)",
		"INSERT INTO billing_orders VALUES ('old', 42)",
		"INSERT INTO api_call_logs VALUES ('log', 47)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migrateVideoUsageSources(db); err != nil {
			t.Fatal(err)
		}
		if err := migrateCancelVideoOutput(db); err != nil {
			t.Fatal(err)
		}
		if err := migrateRecoveredVideoRequestID(db); err != nil {
			t.Fatal(err)
		}
	}
	var order model.BillingOrder
	if err := db.Select("output_tokens", "cost_video_input_tokens", "cost_video_output_tokens", "cost_video_usage_source", "cancel_video_output_ms", "recovered_video_request_id").First(&order).Error; err != nil {
		t.Fatal(err)
	}
	var log model.ApiCallLog
	if err := db.Select("output_tokens", "video_token_kind").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if order.RecoveredVideoRequestID != "" || order.OutputTokens != 42 || order.CostVideoInputTokens != 0 || order.CostVideoOutputTokens != 0 || order.CostVideoUsageSource != "" || order.CancelVideoOutputMs != 0 || log.OutputTokens != 47 || log.VideoTokenKind != "" {
		t.Fatal("migration changed historical usage")
	}
}
