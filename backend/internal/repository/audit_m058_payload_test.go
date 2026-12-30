package repository

import (
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
)

func auditM058TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "m058.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Asset{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAuditM058UpdateUserAssetPayloadInvalidJSONReturnsError(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload string
	}{
		{name: "invalid json", payload: "{not-json"},
		{name: "null json", payload: "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := auditM058TestDB(t)
			repo := New(db)
			now := time.Now().UTC()
			asset := model.Asset{
				ID:          "asset-1",
				UserID:      "user-1",
				Kind:        "image",
				PayloadJSON: tc.payload,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if err := db.Create(&asset).Error; err != nil {
				t.Fatal(err)
			}
			called := false
			changed, err := repo.UpdateUserAssetPayload("user-1", "asset-1", func(record *model.Asset, payload map[string]any) (bool, error) {
				called = true
				payload["arkAssetId"] = "ark-1"
				return true, nil
			})
			if err == nil {
				t.Fatal("expected payload parse error, got nil")
			}
			if changed {
				t.Fatal("expected changed=false on payload parse error")
			}
			if called {
				t.Fatal("mutate must not run when payload cannot be parsed")
			}
			var count int64
			if err := db.Model(&model.Asset{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if count != 1 {
				t.Fatalf("expected existing asset to remain untouched, count=%d", count)
			}
			var stored model.Asset
			if err := db.First(&stored, "id = ?", "asset-1").Error; err != nil {
				t.Fatal(err)
			}
			if stored.PayloadJSON != tc.payload {
				t.Fatalf("payload changed unexpectedly: %q", stored.PayloadJSON)
			}
		})
	}
}

func TestAuditM058UpdateUserAssetPayloadMissingStillNoop(t *testing.T) {
	db := auditM058TestDB(t)
	repo := New(db)
	changed, err := repo.UpdateUserAssetPayload("user-1", "missing", func(record *model.Asset, payload map[string]any) (bool, error) {
		t.Fatal("mutate must not run for missing asset")
		return true, nil
	})
	if err != nil || changed {
		t.Fatalf("expected (false, nil) for missing asset, got (%v, %v)", changed, err)
	}
}

func TestAuditM058UpdateUserAssetPayloadValidUpdates(t *testing.T) {
	db := auditM058TestDB(t)
	repo := New(db)
	now := time.Now().UTC()
	asset := model.Asset{
		ID:          "asset-1",
		UserID:      "user-1",
		Kind:        "image",
		PayloadJSON: `{"data":{"storageKey":"resource:res-1"}}`,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	changed, err := repo.UpdateUserAssetPayload("user-1", "asset-1", func(record *model.Asset, payload map[string]any) (bool, error) {
		payload["arkAssetId"] = "ark-1"
		return true, nil
	})
	if err != nil || !changed {
		t.Fatalf("expected (true, nil), got (%v, %v)", changed, err)
	}
	var stored model.Asset
	if err := db.First(&stored, "id = ?", "asset-1").Error; err != nil {
		t.Fatal(err)
	}
	if stored.PayloadJSON == asset.PayloadJSON {
		t.Fatal("expected payload to be updated")
	}
}
