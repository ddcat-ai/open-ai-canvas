package repository

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func uploadObjectTestRepository(t *testing.T) (*gorm.DB, *Repository) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "upload-objects.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.UploadReservation{},
		&model.UploadStorageLock{},
		&model.UserDailyUploadUsage{},
		&model.Resource{},
		&model.ResourceObject{},
		&model.ResourceObjectPin{},
		&model.ResourceOffloadJob{},
		&model.StorageLocation{},
	); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db, New(db)
}

func TestSaveResourceWithinStorageLimitBindsPlatformS3ObjectOnCommit(t *testing.T) {
	db, repo := uploadObjectTestRepository(t)
	location := &model.StorageLocation{ID: "platform-s3", Scope: "platform", Provider: "s3", LocationDigest: "platform-s3", Active: true}
	if err := db.Create(location).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	reservation := &model.UploadReservation{ID: "upload-s3", UserID: "alice", Size: 32, Day: now.UTC().Format("2006-01-02"), ExpiresAt: now.Add(time.Hour)}
	if err := repo.ReserveUploadSession(reservation, 1000, 1000, 4); err != nil {
		t.Fatal(err)
	}
	resource := &model.Resource{
		ID: "s3-upload", UserID: "alice", Status: model.ResourceStatusReady, Provider: "s3",
		Endpoint: "https://source.example.com", Bucket: "source-bucket", StorageSettingID: location.ID,
		ObjectKey: "users/alice/image/upload.png", Kind: "image", MimeType: "image/png", Size: 32,
		ContentSHA256: "sha256-content", ETag: "source-etag",
	}
	if err := repo.SaveResourceWithinStorageLimit(resource, 1000, 1000, reservation.ID); err != nil {
		t.Fatal(err)
	}
	expectedObjectID := ResourceObjectIdentity(resource)
	if resource.ObjectID != expectedObjectID {
		t.Fatalf("returned object id = %q, want %q", resource.ObjectID, expectedObjectID)
	}

	var stored model.Resource
	if err := db.First(&stored, "id = ?", resource.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.ResourceStatusReady || stored.ObjectID != expectedObjectID {
		t.Fatalf("stored resource = %+v", stored)
	}
	var object model.ResourceObject
	if err := db.First(&object, "id = ?", expectedObjectID).Error; err != nil {
		t.Fatal(err)
	}
	if object.Status != "ready" || object.ResourceID != resource.ID || object.Provider != "s3" ||
		object.Endpoint != "https://source.example.com" || object.Bucket != "source-bucket" ||
		object.StorageSettingID != location.ID || object.ObjectKey != resource.ObjectKey ||
		object.Size != 32 || object.Kind != "image" || object.MimeType != "image/png" ||
		object.ContentSHA256 != "sha256-content" || object.ETag != "source-etag" {
		t.Fatalf("stored object = %+v", object)
	}
	var reservations int64
	if err := db.Model(&model.UploadReservation{}).Where("id = ?", reservation.ID).Count(&reservations).Error; err != nil || reservations != 0 {
		t.Fatalf("committed upload reservation count = %d err=%v", reservations, err)
	}

	candidates, hasMore, err := repo.S3MigrationCandidates("", 20, "s3", "https://target.example.com", "target-bucket")
	if err != nil || hasMore || len(candidates) != 1 || candidates[0].ID != expectedObjectID {
		t.Fatalf("saved upload is not a migration candidate: %+v hasMore=%v err=%v", candidates, hasMore, err)
	}
}

func TestSaveResourceWithinStorageLimitSkipsUntrustedAndPendingStorage(t *testing.T) {
	db, repo := uploadObjectTestRepository(t)
	if err := db.Create(&model.StorageLocation{ID: "platform", Scope: "platform", Provider: "s3", LocationDigest: "platform"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StorageLocation{ID: "private", Scope: "user", OwnerID: "alice", Provider: "s3", LocationDigest: "private"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ResourceOffloadJob{ID: "offload-pending", UserID: "alice", ResourceID: "offload-resource", LocalObjectKey: "users/alice/fallback.png", Status: model.ResourceOffloadStatusPending}).Error; err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		id               string
		provider         string
		storageSettingID string
		objectKey        string
		wantObject       bool
	}{
		{id: "personal", provider: "s3", storageSettingID: "private", objectKey: "users/alice/private.png"},
		{id: "unknown", provider: "s3", storageSettingID: "missing-location", objectKey: "users/alice/unknown.png"},
		{id: "offload", provider: "local", objectKey: "users/alice/fallback.png"},
		{id: "local", provider: "local", objectKey: "users/alice/local.png", wantObject: true},
	} {
		resource := &model.Resource{
			ID: fixture.id + "-resource", UserID: "alice", Status: model.ResourceStatusReady, Provider: fixture.provider,
			StorageSettingID: fixture.storageSettingID, ObjectKey: fixture.objectKey, Kind: "image", MimeType: "image/png", Size: 10,
		}
		if err := repo.SaveResourceWithinStorageLimit(resource, 1000, 1000, ""); err != nil {
			t.Fatalf("%s upload: %v", fixture.id, err)
		}
		var stored model.Resource
		if err := db.First(&stored, "id = ?", resource.ID).Error; err != nil {
			t.Fatal(err)
		}
		if fixture.wantObject {
			if resource.ObjectID == "" || stored.ObjectID != resource.ObjectID {
				t.Fatalf("%s resource was not objectified: %+v", fixture.id, stored)
			}
			continue
		}
		if resource.ObjectID != "" || stored.ObjectID != "" {
			t.Fatalf("%s resource was objectified: %+v", fixture.id, stored)
		}
		var count int64
		if err := db.Model(&model.ResourceObject{}).Where("id = ?", ResourceObjectIdentity(resource)).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("%s unexpected object count=%d err=%v", fixture.id, count, err)
		}
	}
}

func TestSaveResourceWithinStorageLimitRollsBackObjectAndReservationOnDeniedCommit(t *testing.T) {
	db, repo := uploadObjectTestRepository(t)
	location := &model.StorageLocation{ID: "platform-s3", Scope: "platform", Provider: "s3", LocationDigest: "platform-s3"}
	if err := db.Create(location).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{ID: "existing-stored", UserID: "alice", Provider: "local", ObjectKey: "users/alice/existing.png", Status: model.ResourceStatusReady, Size: 60}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{
		ID: "rollback-upload", UserID: "alice", Provider: "s3", Endpoint: "https://source.example.com", Bucket: "source-bucket",
		StorageSettingID: location.ID, ObjectKey: "users/alice/image/rollback.png", Status: model.ResourceStatusPending, Size: 60, Kind: "image", MimeType: "image/png",
	}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	reservation := &model.UploadReservation{ID: "upload-rollback", UserID: "alice", Size: 60, Day: now.UTC().Format("2006-01-02"), ExpiresAt: now.Add(time.Hour)}
	if err := repo.ReserveGeneratedUploadReservation(reservation, 1000, 1000); err != nil {
		t.Fatal(err)
	}
	resource := &model.Resource{
		ID: "rollback-upload", UserID: "alice", Status: model.ResourceStatusReady, Provider: "s3",
		Endpoint: "https://source.example.com", Bucket: "source-bucket", StorageSettingID: location.ID,
		ObjectKey: "users/alice/image/rollback.png", Kind: "image", MimeType: "image/png", Size: 60,
	}
	if err := repo.SaveResourceWithinStorageLimit(resource, 100, 1000, reservation.ID); !errors.Is(err, ErrUploadStorageLimit) {
		t.Fatalf("expected storage limit denial, got %v", err)
	}
	if resource.ObjectID != "" {
		t.Fatalf("denied commit mutated returned object id: %q", resource.ObjectID)
	}
	var stored model.Resource
	if err := db.First(&stored, "id = ?", resource.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.ResourceStatusPending || stored.ObjectID != "" {
		t.Fatalf("denied commit left ready binding: %+v", stored)
	}
	var objects int64
	if err := db.Model(&model.ResourceObject{}).Count(&objects).Error; err != nil || objects != 0 {
		t.Fatalf("denied commit left object rows: %d %v", objects, err)
	}
	var reservations int64
	if err := db.Model(&model.UploadReservation{}).Where("id = ?", reservation.ID).Count(&reservations).Error; err != nil || reservations != 1 {
		t.Fatalf("denied commit consumed reservation: %d %v", reservations, err)
	}

	if err := repo.SaveResourceWithinStorageLimit(resource, 1000, 1000, reservation.ID); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	if resource.ObjectID == "" {
		t.Fatal("retry did not bind object")
	}
	if err := db.First(&stored, "id = ?", resource.ID).Error; err != nil || stored.ObjectID != resource.ObjectID || stored.Status != model.ResourceStatusReady {
		t.Fatalf("retry did not persist binding: %+v err=%v", stored, err)
	}
	if err := db.Model(&model.UploadReservation{}).Where("id = ?", reservation.ID).Count(&reservations).Error; err != nil || reservations != 0 {
		t.Fatalf("retry did not consume reservation: %d %v", reservations, err)
	}
}
