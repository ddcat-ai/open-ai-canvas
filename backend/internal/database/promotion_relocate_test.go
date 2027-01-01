package database

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestRelocateLegacyPromotionMigrationsFromV1871(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("open fresh db: %v", err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("initial MigrateSchema: %v", err)
	}

	// Seed an existing promotion partner to verify zero data loss.
	now := time.Now().UTC()
	partner := model.PromotionPartner{
		UserID:          "USER_LEGACY_1",
		Enabled:         true,
		RateBasisPoints: 1500,
		Level:           1,
		Version:         1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(&partner).Error; err != nil {
		t.Fatalf("seed legacy partner: %v", err)
	}

	// Simulate a v1.8.7.1 production DB state:
	// - yingxi_promotion_schema_migrations is empty
	// - yingce_schema_migrations has 1..4 (official) + 5..11 (legacy promotion)
	if err := db.Exec("DELETE FROM yingxi_promotion_schema_migrations").Error; err != nil {
		t.Fatalf("clear new promo ledger: %v", err)
	}
	if err := db.Exec("DELETE FROM yingce_schema_migrations WHERE version >= 5").Error; err != nil {
		t.Fatalf("clear official yingce >=5: %v", err)
	}
	for _, item := range yingxiPromotionSchemaMigrations {
		rec := yingceSchemaMigration{
			Version:   item.version + 4,
			Name:      item.name,
			Checksum:  item.checksum,
			AppliedAt: now.Add(-24 * time.Hour),
		}
		if err := db.Create(&rec).Error; err != nil {
			t.Fatalf("seed legacy yingce promo row %d: %v", rec.Version, err)
		}
	}

	// Re-run MigrateSchema (simulating upgrade to custom/v1.9.4).
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema on legacy v1.8.7.1 db failed: %v", err)
	}

	// Official yingce_schema_migrations must now contain 1..7 (including membership_cards, media_parse_logs, voice_provider_bindings).
	var yingceRows []yingceSchemaMigration
	if err := db.Order("version asc").Find(&yingceRows).Error; err != nil {
		t.Fatalf("read yingce_schema_migrations: %v", err)
	}
	if len(yingceRows) != len(yingceSchemaMigrations) {
		t.Fatalf("expected %d yingce migrations, got %d: %+v", len(yingceSchemaMigrations), len(yingceRows), yingceRows)
	}
	if yingceRows[4].Name != "membership_cards" || yingceRows[5].Name != "media_parse_logs" || yingceRows[6].Name != "voice_provider_bindings" {
		t.Fatalf("unexpected official yingce rows 5..7: %+v", yingceRows[4:])
	}

	// Dedicated yingxi_promotion_schema_migrations must contain all 1..7 relocated rows.
	var promoRows []yingxiPromotionSchemaMigration
	if err := db.Order("version asc").Find(&promoRows).Error; err != nil {
		t.Fatalf("read yingxi_promotion_schema_migrations: %v", err)
	}
	if len(promoRows) != len(yingxiPromotionSchemaMigrations) {
		t.Fatalf("expected %d promo migrations, got %d", len(yingxiPromotionSchemaMigrations), len(promoRows))
	}

	// Existing promotion partner data must remain intact.
	var got model.PromotionPartner
	if err := db.First(&got, "user_id = ?", partner.UserID).Error; err != nil {
		t.Fatalf("legacy promotion partner missing after migration: %v", err)
	}
	if !got.Enabled || got.RateBasisPoints != 1500 {
		t.Fatalf("unexpected partner data: %+v", got)
	}
}
