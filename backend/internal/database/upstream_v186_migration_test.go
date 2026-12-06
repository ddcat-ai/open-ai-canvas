package database

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestUpstream186PreservesReleased108Ledger(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "upgrade.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	for _, step := range schemaMigrations {
		if step.version > 108 {
			continue
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := step.apply(tx); err != nil {
				return err
			}
			return tx.Create(&schemaMigration{Version: step.version, Name: step.name, Checksum: step.checksum, AppliedAt: stamp}).Error
		}); err != nil {
			t.Fatalf("migration %d: %v", step.version, err)
		}
	}
	var before []schemaMigration
	if err := db.Order("version").Find(&before).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var after []schemaMigration
	if err := db.Where("version <= ?", 108).Order("version").Find(&after).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("released 1-108 ledger was rewritten")
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion || status.YingceCurrent != int64(len(yingceSchemaMigrations)) {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	if err := db.Model(&yingceSchemaMigration{}).Where("version = ?", 2).Update("checksum", "tampered").Error; err != nil {
		t.Fatal(err)
	}
	if err := RequireSchemaVersion(db); err == nil {
		t.Fatal("tampered second ledger accepted")
	}
	if err := MigrateSchema(db); err == nil {
		t.Fatal("tampered second ledger migrated")
	}
}

func TestUpstream186MigrationIdentities(t *testing.T) {
	expected := []struct {
		version        int64
		name, checksum string
	}{
		{97, "topup_product_bonus", "sha256:topup-product-bonus-v97-20261109"},
		{98, "credit_expiring_grants", "sha256:credit-expiring-grants-v98-20261110"},
		{99, "user_uuid", "sha256:user-uuid-v99-20261110"},
		{108, "ecommerce_video_replication", "sha256:ecommerce-video-replication-v108-20261115"},
		{109, "creation_conversation_history", "sha256:creation-conversation-history-v101"},
		{110, "wechat_oauth", "sha256:wechat-oauth-v102"},
		{111, "mcp_tenant_boundaries", "sha256:mcp-tenant-boundaries-v103"},
		{112, "agent_storage_limits", "sha256:agent-storage-limits-v104"},
		{113, "image_usage_billing", "sha256:image-usage-billing-v105"},
		{114, "pose_library_kind", "sha256:pose-library-kind-v106"},
	}
	for _, want := range expected {
		found := false
		for _, step := range schemaMigrations {
			if step.version != want.version {
				continue
			}
			found = true
			if step.name != want.name || step.checksum != want.checksum {
				t.Fatalf("migration %d identity changed: %+v", want.version, step)
			}
		}
		if !found {
			t.Fatalf("missing migration %d", want.version)
		}
	}
}
