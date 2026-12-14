package database

import (
	"fmt"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestResourceObjectsMigrationQueriesEachStorageLocationOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "objects.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Resource{}, &model.StorageLocation{}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"platform", "user"} {
		if err := db.Create(&model.StorageLocation{ID: scope, Scope: scope, Provider: "s3", LocationDigest: scope}).Error; err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			id := fmt.Sprintf("%s-%d", scope, i)
			if err := db.Create(&model.Resource{ID: id, UserID: "alice", Provider: "s3", StorageSettingID: scope, ObjectKey: id, Status: model.ResourceStatusReady}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	queries := 0
	if err := db.Callback().Query().Before("gorm:query").Register("test:storage-location-queries", func(tx *gorm.DB) {
		if tx.Statement.Table == "storage_locations" {
			queries++
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(migrateResourceObjects); err != nil {
		t.Fatal(err)
	}
	if queries != 2 {
		t.Fatalf("两种位置执行了 %d 次查询，应各查一次", queries)
	}
	var resources []model.Resource
	if err := db.Find(&resources).Error; err != nil {
		t.Fatal(err)
	}
	for _, resource := range resources {
		if (resource.ObjectID != "") != (resource.StorageSettingID == "platform") {
			t.Fatalf("平台归属判断错误：%+v", resource)
		}
	}
}

func TestResourceObjectsMigrationMapsPlatformWithoutMovingFiles(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "objects.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Resource{}, &model.StorageLocation{}, &model.ResourceOffloadJob{}); err != nil {
		t.Fatal(err)
	}
	for _, location := range []model.StorageLocation{{ID: "platform", Scope: "platform", Provider: "s3", LocationDigest: "platform"}, {ID: "private", Scope: "user", OwnerID: "alice", Provider: "s3", LocationDigest: "private"}} {
		if err := db.Create(&location).Error; err != nil {
			t.Fatal(err)
		}
	}
	resources := []model.Resource{
		{ID: "local-1", UserID: "alice", Provider: "local", ObjectKey: "users/alice/a.png", Status: model.ResourceStatusReady},
		{ID: "local-2", UserID: "bob", Provider: "local", ObjectKey: "users/alice/a.png", Status: model.ResourceStatusReady},
		{ID: "platform", UserID: "alice", Provider: "s3", StorageSettingID: "platform", ObjectKey: "a.png", Status: model.ResourceStatusReady},
		{ID: "private", UserID: "alice", Provider: "s3", StorageSettingID: "private", ObjectKey: "a.png", Status: model.ResourceStatusReady},
		{ID: "unknown", UserID: "alice", Provider: "s3", ObjectKey: "a.png", Status: model.ResourceStatusReady},
		{ID: "offload", UserID: "alice", Provider: "local", ObjectKey: "fallback.png", Status: model.ResourceStatusReady},
	}
	if err := db.Create(&resources).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ResourceOffloadJob{ID: "offload-job", ResourceID: "offload", LocalObjectKey: "fallback.png", Status: model.ResourceOffloadStatusPending}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(migrateResourceObjects); err != nil {
		t.Fatal(err)
	}
	if err := db.Order("id").Find(&resources).Error; err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, resource := range resources {
		ids[resource.ID] = resource.ObjectID
	}
	if ids["local-1"] == "" || ids["local-1"] != ids["local-2"] || ids["platform"] == "" || ids["private"] != "" || ids["unknown"] != "" || ids["offload"] != "" {
		t.Fatalf("invalid object mapping: %#v", ids)
	}
	var count int64
	if err := db.Model(&model.ResourceObject{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("object count=%d err=%v", count, err)
	}
	if err := db.Transaction(migrateResourceObjects); err != nil {
		t.Fatalf("migration not repeatable: %v", err)
	}
}
