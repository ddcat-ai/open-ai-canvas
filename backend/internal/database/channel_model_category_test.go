package database

import "testing"

func TestChannelModelCategoryMigrationPreservesExistingRows(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateChannelModelCategory(db); err != nil {
		t.Fatalf("schema without channel_models: %v", err)
	}
	if err := db.Exec(`CREATE TABLE channel_models (id TEXT PRIMARY KEY, model_key TEXT, display_name TEXT, unit_price_microcredits INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO channel_models VALUES ('model-a', 'gpt-5', 'GPT-5', 300000)`).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrateChannelModelCategory(db); err != nil {
			t.Fatal(err)
		}
	}
	var row struct {
		ID, ModelKey, DisplayName, Category string
		UnitPriceMicrocredits               int64
	}
	if err := db.Table("channel_models").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.ID != "model-a" || row.ModelKey != "gpt-5" || row.DisplayName != "GPT-5" || row.Category != "" || row.UnitPriceMicrocredits != 300000 {
		t.Fatalf("migration changed existing data: %#v", row)
	}
	if err := db.Exec(`INSERT INTO channel_models (id) VALUES ('model-b')`).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("channel_models").Where("category = ''").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("empty category default missing: count=%d err=%v", count, err)
	}
	if err := db.Exec(`UPDATE channel_models SET category = 'GPT' WHERE id = 'model-a'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateChannelModelCategory(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("channel_models").Where("id = ? AND category = ?", "model-a", "GPT").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("repeat migration changed category: count=%d err=%v", count, err)
	}
}
