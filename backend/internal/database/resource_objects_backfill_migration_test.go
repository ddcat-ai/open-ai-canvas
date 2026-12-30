package database

import (
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestResourceObjectsBackfillMigrationUpgradesReadyPlatformResources(t *testing.T) {
	const backfillVersion = 133
	var target migration
	for _, item := range schemaMigrations {
		if item.version == backfillVersion {
			target = item
			break
		}
	}
	if target.version != backfillVersion || target.name != "resource_objects_backfill" || target.checksum != "sha256:resource-objects-backfill-v133" || target.apply == nil {
		t.Fatalf("missing or changed resource object backfill migration: version=%d migration=%+v", CurrentSchemaVersion, target)
	}
	if CurrentSchemaVersion < backfillVersion {
		t.Fatalf("supported schema version %d does not include v%d", CurrentSchemaVersion, backfillVersion)
	}

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "resource-objects.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&schemaMigration{},
		&yingceSchemaMigration{},
		&model.Resource{},
		&model.ResourceObject{},
		&model.ResourceObjectPin{},
		&model.ResourceDeletionJob{},
		&model.StorageLocation{},
		&model.ResourceOffloadJob{},
	); err != nil {
		t.Fatal(err)
	}

	stamp := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for _, item := range schemaMigrations {
		if item.version >= target.version {
			continue
		}
		if err := db.Create(&schemaMigration{Version: item.version, Name: item.name, Checksum: item.checksum, AppliedAt: stamp}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range yingceSchemaMigrations {
		if err := db.Create(&yingceSchemaMigration{Version: item.version, Name: item.name, Checksum: item.checksum, AppliedAt: stamp}).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := db.Create(&[]model.StorageLocation{
		{ID: "platform", Scope: "platform", Provider: "s3", LocationDigest: "platform"},
		{ID: "private", Scope: "user", OwnerID: "alice", Provider: "s3", LocationDigest: "private"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	resources := []model.Resource{
		{ID: "local-ready", UserID: "alice", Provider: "local", ObjectKey: "users/alice/a.png", Status: model.ResourceStatusReady, Kind: "image", MimeType: "image/png", Size: 11},
		{ID: "platform-ready", UserID: "alice", Provider: "s3", Endpoint: "https://old.example.com", Bucket: "old-bucket", StorageSettingID: "platform", ObjectKey: "users/alice/b.png", Status: model.ResourceStatusReady, Kind: "image", MimeType: "image/png", Size: 12},
		{ID: "private-ready", UserID: "alice", Provider: "s3", StorageSettingID: "private", ObjectKey: "users/alice/private.png", Status: model.ResourceStatusReady, Size: 13},
		{ID: "unknown-ready", UserID: "alice", Provider: "s3", ObjectKey: "users/alice/unknown.png", Status: model.ResourceStatusReady, Size: 14},
		{ID: "pending-local", UserID: "alice", Provider: "local", ObjectKey: "users/alice/pending.png", Status: model.ResourceStatusPending, Size: 15},
		{ID: "offload-local", UserID: "alice", Provider: "local", ObjectKey: "users/alice/fallback.png", Status: model.ResourceStatusReady, Size: 16},
		{ID: "prebound", UserID: "alice", Provider: "local", ObjectID: "existing-object", ObjectKey: "users/alice/prebound.png", Status: model.ResourceStatusReady, Size: 17},
	}
	if err := db.Create(&resources).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ResourceOffloadJob{ID: "offload-job", UserID: "alice", ResourceID: "offload-local", LocalObjectKey: "users/alice/fallback.png", Status: model.ResourceOffloadStatusPending}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ResourceObject{ID: "existing-object", Status: "ready", ResourceID: "prebound", Provider: "local", ObjectKey: "users/alice/prebound.png", Size: 17}).Error; err != nil {
		t.Fatal(err)
	}

	var ledgerBefore []schemaMigration
	if err := db.Where("version < ?", target.version).Order("version").Find(&ledgerBefore).Error; err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		if err := MigrateSchema(db); err != nil {
			t.Fatalf("MigrateSchema attempt %d: %v", attempt+1, err)
		}
		var applied schemaMigration
		if err := db.First(&applied, "version = ?", target.version).Error; err != nil {
			t.Fatal(err)
		}
		if applied.Name != target.name || applied.Checksum != target.checksum || applied.AppliedAt.IsZero() {
			t.Fatalf("invalid backfill ledger entry: %+v", applied)
		}
	}
	var ledgerAfter []schemaMigration
	if err := db.Where("version < ?", target.version).Order("version").Find(&ledgerAfter).Error; err != nil {
		t.Fatal(err)
	}
	if len(ledgerBefore) != len(ledgerAfter) {
		t.Fatalf("historical ledger count changed: %d -> %d", len(ledgerBefore), len(ledgerAfter))
	}
	for index := range ledgerBefore {
		before, after := ledgerBefore[index], ledgerAfter[index]
		if before.Version != after.Version || before.Name != after.Name || before.Checksum != after.Checksum || !before.AppliedAt.Equal(after.AppliedAt) {
			t.Fatalf("backfill changed published migration identity: before=%+v after=%+v", before, after)
		}
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected schema status: %+v err=%v", status, err)
	}

	var stored []model.Resource
	if err := db.Order("id").Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	objectIDs := map[string]string{}
	for _, resource := range stored {
		objectIDs[resource.ID] = resource.ObjectID
	}
	for _, id := range []string{"local-ready", "platform-ready"} {
		if objectIDs[id] == "" {
			t.Fatalf("trusted resource %s was not objectified: %#v", id, objectIDs)
		}
	}
	for _, id := range []string{"private-ready", "unknown-ready", "pending-local", "offload-local"} {
		if objectIDs[id] != "" {
			t.Fatalf("untrusted or pending resource %s was objectified: %#v", id, objectIDs)
		}
	}
	if objectIDs["prebound"] != "existing-object" {
		t.Fatalf("existing binding changed: %#v", objectIDs)
	}

	var objects []model.ResourceObject
	if err := db.Order("id").Find(&objects).Error; err != nil {
		t.Fatal(err)
	}
	if len(objects) != 3 {
		t.Fatalf("object count = %d, want 3: %+v", len(objects), objects)
	}
	objectsByID := map[string]model.ResourceObject{}
	for _, object := range objects {
		objectsByID[object.ID] = object
	}
	platformObject, ok := objectsByID[objectIDs["platform-ready"]]
	if !ok || platformObject.Status != "ready" || platformObject.ResourceID != "platform-ready" || platformObject.Provider != "s3" || platformObject.Endpoint != "https://old.example.com" || platformObject.Bucket != "old-bucket" || platformObject.StorageSettingID != "platform" || platformObject.ObjectKey != "users/alice/b.png" || platformObject.Size != 12 {
		t.Fatalf("invalid platform object: %+v", platformObject)
	}
	localObject, ok := objectsByID[objectIDs["local-ready"]]
	if !ok || localObject.Status != "ready" || localObject.ResourceID != "local-ready" || localObject.Provider != "local" || localObject.ObjectKey != "users/alice/a.png" || localObject.Size != 11 {
		t.Fatalf("invalid local object: %+v", localObject)
	}
}
