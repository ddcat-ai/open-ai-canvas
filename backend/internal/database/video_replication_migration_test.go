package database

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoReplicationMigration108PreservesPublishedLedger(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "replication-migration.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		t.Fatal(err)
	}
	// A released v107 database has business tables as well as its ledger.
	// Later upstream migrations backfill MCP usage from those tables.
	if err := migrateSchemaV1(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&model.VideoReplicationOutput{}, &model.VideoReplicationShotRun{}, &model.VideoReplicationAsset{}, &model.VideoReplicationProject{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	for _, item := range schemaMigrations {
		if item.version >= 108 {
			continue
		}
		if err := db.Create(&schemaMigration{Version: item.version, Name: item.name, Checksum: item.checksum, AppliedAt: stamp}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var before []schemaMigration
	if err := db.Order("version").Find(&before).Error; err != nil {
		t.Fatal(err)
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || status.Current != 107 || status.Ready {
		t.Fatalf("expected pending v107: %+v %v", status, err)
	}
	for range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
		if err := RequireSchemaVersion(db); err != nil {
			t.Fatal(err)
		}
	}
	var after []schemaMigration
	if err := db.Where("version < ?", 108).Order("version").Find(&after).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("published migration ledger changed")
	}
	for _, entity := range []any{&model.VideoReplicationProject{}, &model.VideoReplicationAsset{}, &model.VideoReplicationShotRun{}, &model.VideoReplicationOutput{}} {
		if !db.Migrator().HasTable(entity) {
			t.Fatalf("missing %T", entity)
		}
		registered := 0
		for _, candidate := range Models() {
			if reflect.TypeOf(candidate) == reflect.TypeOf(entity) {
				registered++
			}
		}
		if registered != 1 {
			t.Fatalf("model %T registrations=%d", entity, registered)
		}
		var count int64
		if err := db.Model(entity).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("migration must create empty table %T: %d %v", entity, count, err)
		}
	}
}
