package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

const (
	s3MigrationRepoSourceEndpoint = "https://source.example.com"
	s3MigrationRepoSourceBucket   = "source-bucket"
	s3MigrationRepoTargetEndpoint = "https://target.example.com"
	s3MigrationRepoTargetBucket   = "target-bucket"
	s3MigrationRepoObjectKey      = "assets/shared.png"
)

func s3MigrationRepoFixture(t *testing.T) (*Repository, *gorm.DB, *model.ResourceObject, []model.Resource, S3MigrationSwitchParams, string) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "s3-migration.db")+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.Resource{},
		&model.ResourceObject{},
		&model.ResourceObjectPin{},
		&model.ResourceDeletionJob{},
		&model.StorageLocation{},
		&model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	location := &model.StorageLocation{
		ID: "target-location", Scope: "platform", OwnerID: "", Provider: "s3",
		LocationDigest: "target-location-digest", TestedDigest: "target-tested-digest",
		TestedAt: &now, Active: true, ValueJSON: "{}",
	}
	if err := db.Create(location).Error; err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("shared-content"))
	contentSHA := hex.EncodeToString(sum[:])
	sourceID := ResourceObjectIdentity(&model.Resource{
		Provider: "s3", Endpoint: s3MigrationRepoSourceEndpoint, Bucket: s3MigrationRepoSourceBucket, ObjectKey: s3MigrationRepoObjectKey,
	})
	resources := []model.Resource{
		{
			ID: "resource-a", ObjectID: sourceID, UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady,
			Provider: "s3", Endpoint: s3MigrationRepoSourceEndpoint, Bucket: s3MigrationRepoSourceBucket,
			StorageSettingID: "source-location", ObjectKey: s3MigrationRepoObjectKey, MimeType: "image/png",
			Size: 64, ContentSHA256: contentSHA, ThumbnailStatus: model.ThumbnailStatusNone, PlaybackStatus: model.PlaybackStatusNone,
		},
		{
			ID: "resource-b", ObjectID: sourceID, UserID: "user-2", Kind: "image", Status: model.ResourceStatusReady,
			Provider: "s3", Endpoint: s3MigrationRepoSourceEndpoint, Bucket: s3MigrationRepoSourceBucket,
			StorageSettingID: "source-location", ObjectKey: s3MigrationRepoObjectKey, MimeType: "image/png",
			Size: 64, ContentSHA256: contentSHA, ThumbnailStatus: model.ThumbnailStatusNone, PlaybackStatus: model.PlaybackStatusNone,
		},
	}
	source := &model.ResourceObject{
		ID: sourceID, Status: "ready", ResourceID: "resource-a",
		Provider: "s3", Endpoint: s3MigrationRepoSourceEndpoint, Bucket: s3MigrationRepoSourceBucket,
		StorageSettingID: "source-location", ObjectKey: s3MigrationRepoObjectKey, MimeType: "image/png", Kind: "image",
		Size: 64, ContentSHA256: contentSHA, ETag: "source-etag",
		ThumbnailStatus: model.ThumbnailStatusNone, PlaybackStatus: model.PlaybackStatusNone,
	}
	if err := db.Create(source).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&resources).Error; err != nil {
		t.Fatal(err)
	}
	targetID := ResourceObjectIdentity(&model.Resource{
		Provider: "s3", Endpoint: s3MigrationRepoTargetEndpoint, Bucket: s3MigrationRepoTargetBucket, ObjectKey: s3MigrationRepoObjectKey,
	})
	params := S3MigrationSwitchParams{
		SourceObjectID:           sourceID,
		TargetLocationID:         location.ID,
		TargetProvider:           "s3",
		TargetEndpoint:           s3MigrationRepoTargetEndpoint,
		TargetBucket:             s3MigrationRepoTargetBucket,
		TargetLocationDigest:     location.LocationDigest,
		TargetTestedDigest:       location.TestedDigest,
		TargetETag:               "target-etag",
		ExpectedProvider:         "s3",
		ExpectedEndpoint:         s3MigrationRepoSourceEndpoint,
		ExpectedBucket:           s3MigrationRepoSourceBucket,
		ExpectedStorageSettingID: "source-location",
		ExpectedObjectKey:        s3MigrationRepoObjectKey,
		ExpectedSize:             64,
		ExpectedContentSHA256:    contentSHA,
		Audit: model.AdminAuditEvent{
			ID: "audit-1", Action: "storage.s3_migration.switch", TargetType: "resource_object", TargetID: sourceID,
		},
		Now: now,
	}
	return New(db), db, source, resources, params, targetID
}

func s3MigrationRepoTargetObject(targetID string, contentSHA string) *model.ResourceObject {
	return &model.ResourceObject{
		ID: targetID, Status: "ready", ResourceID: "existing-resource",
		Provider: "s3", Endpoint: s3MigrationRepoTargetEndpoint, Bucket: s3MigrationRepoTargetBucket,
		StorageSettingID: "target-location", ObjectKey: s3MigrationRepoObjectKey, MimeType: "image/png", Kind: "image",
		Size: 64, ContentSHA256: contentSHA, ETag: "existing-etag",
		ThumbnailStatus: model.ThumbnailStatusNone, PlaybackStatus: model.PlaybackStatusNone,
	}
}

func TestSwitchS3MigrationObjectLocksAndReusesExistingTarget(t *testing.T) {
	repo, db, source, resources, params, targetID := s3MigrationRepoFixture(t)
	existing := s3MigrationRepoTargetObject(targetID, params.ExpectedContentSHA256)
	if err := db.Create(existing).Error; err != nil {
		t.Fatal(err)
	}
	oldUpdatedAt := time.Now().Add(-time.Hour)
	if err := db.Model(&model.ResourceObject{}).Where("id = ?", targetID).UpdateColumn("updated_at", oldUpdatedAt).Error; err != nil {
		t.Fatal(err)
	}

	result, err := repo.SwitchS3MigrationObject(params)
	if err != nil {
		t.Fatal(err)
	}
	if result.TargetObjectID != targetID || result.ResourceCount != len(resources) {
		t.Fatalf("result = %+v", result)
	}
	var target model.ResourceObject
	if err := db.First(&target, "id = ?", targetID).Error; err != nil {
		t.Fatal(err)
	}
	if target.Status != "ready" || !target.UpdatedAt.After(oldUpdatedAt) {
		t.Fatalf("existing target should be locked ready: %+v", target)
	}
	var targetCount int64
	if err := db.Model(&model.ResourceObject{}).Where("id = ?", targetID).Count(&targetCount).Error; err != nil {
		t.Fatal(err)
	}
	if targetCount != 1 {
		t.Fatalf("target object count = %d", targetCount)
	}
	var retired model.ResourceObject
	if err := db.First(&retired, "id = ?", source.ID).Error; err != nil {
		t.Fatal(err)
	}
	if retired.Status != resourceObjectStatusMigrated {
		t.Fatalf("source status = %q", retired.Status)
	}
	for _, resource := range resources {
		var current model.Resource
		if err := db.First(&current, "id = ?", resource.ID).Error; err != nil {
			t.Fatal(err)
		}
		if current.ObjectID != targetID || current.Endpoint != s3MigrationRepoTargetEndpoint || current.Bucket != s3MigrationRepoTargetBucket ||
			current.StorageSettingID != params.TargetLocationID || current.ObjectKey != s3MigrationRepoObjectKey || current.ETag != params.TargetETag {
			t.Fatalf("resource binding = %+v", current)
		}
	}
	var audits int64
	if err := db.Model(&model.AdminAuditEvent{}).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audit count = %d", audits)
	}
}

func TestSwitchS3MigrationObjectRejectsRacingReclaimOfExistingTarget(t *testing.T) {
	for _, status := range []string{"deleting", resourceObjectStatusMigrated} {
		t.Run(status, func(t *testing.T) {
			repo, db, source, resources, params, targetID := s3MigrationRepoFixture(t)
			existing := s3MigrationRepoTargetObject(targetID, params.ExpectedContentSHA256)
			existing.Status = status
			if err := db.Create(existing).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := repo.SwitchS3MigrationObject(params); !errors.Is(err, ErrS3MigrationTargetObjectConflict) {
				t.Fatalf("switch against %s target = %v, want target object conflict", status, err)
			}
			var target model.ResourceObject
			if err := db.First(&target, "id = ?", targetID).Error; err != nil {
				t.Fatal(err)
			}
			if target.Status != status {
				t.Fatalf("target status = %q, want %q", target.Status, status)
			}
			var currentSource model.ResourceObject
			if err := db.First(&currentSource, "id = ?", source.ID).Error; err != nil {
				t.Fatal(err)
			}
			if currentSource.Status != "ready" {
				t.Fatalf("source status = %q", currentSource.Status)
			}
			for _, resource := range resources {
				var current model.Resource
				if err := db.First(&current, "id = ?", resource.ID).Error; err != nil {
					t.Fatal(err)
				}
				if current.ObjectID != source.ID || current.Endpoint != s3MigrationRepoSourceEndpoint {
					t.Fatalf("resource mutated: %+v", current)
				}
			}
			var audits int64
			if err := db.Model(&model.AdminAuditEvent{}).Count(&audits).Error; err != nil {
				t.Fatal(err)
			}
			if audits != 0 {
				t.Fatalf("audit count = %d", audits)
			}
		})
	}
}

func TestSwitchS3MigrationObjectRejectsIncompatibleExistingTarget(t *testing.T) {
	repo, db, source, resources, params, targetID := s3MigrationRepoFixture(t)
	existing := s3MigrationRepoTargetObject(targetID, params.ExpectedContentSHA256)
	existing.Size = 65
	if err := db.Create(existing).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SwitchS3MigrationObject(params); !errors.Is(err, ErrS3MigrationTargetObjectConflict) {
		t.Fatalf("switch against incompatible target = %v", err)
	}
	var currentSource model.ResourceObject
	if err := db.First(&currentSource, "id = ?", source.ID).Error; err != nil {
		t.Fatal(err)
	}
	if currentSource.Status != "ready" {
		t.Fatalf("source status = %q", currentSource.Status)
	}
	var current model.Resource
	if err := db.First(&current, "id = ?", resources[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.ObjectID != source.ID {
		t.Fatalf("resource mutated: %+v", current)
	}
}
