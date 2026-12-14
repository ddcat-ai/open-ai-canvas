package app

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound/outboundtest"
)

func TestResourceObjectSignsOriginalPlatformLocationForRecipient(t *testing.T) {
	outboundtest.PublicDNS(t, "s3.amazonaws.com")
	svc, db := newStorageAccessBatchTestService(t)
	if err := db.AutoMigrate(&model.ResourceObject{}, &model.ResourceObjectPin{}); err != nil {
		t.Fatal(err)
	}
	setting := ossSettingValue{Enabled: true, Provider: aliyunOSSProvider, Endpoint: "https://s3.amazonaws.com", Bucket: "original", AccessKeyID: "original-key", AccessKeySecret: strings.Repeat("s", 32)}
	location, err := svc.upsertStorageLocation("platform", "", setting)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: encodeStorageSettingsForAccessTest(t, svc, setting)}); err != nil {
		t.Fatal(err)
	}
	source := &model.Resource{ID: "platform-source", UserID: "alice", Provider: setting.Provider, Endpoint: setting.Endpoint, Bucket: setting.Bucket, StorageSettingID: location.ID, ObjectKey: "users/alice/original.png", Status: model.ResourceStatusReady, Kind: "image", MimeType: "image/png", ThumbnailStatus: model.ThumbnailStatusNone}
	if err := svc.repo.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.repo.EnsureResourceObject(source); err != nil {
		t.Fatal(err)
	}
	clone, err := svc.repo.CloneResourceObjectForUser(source, "bob", "platform-copy")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.DeleteResource("alice", source.ID); err != nil {
		t.Fatal(err)
	}
	access, err := svc.resolveResourceAccess(clone, ResourceAccessOptions{Variant: assets.VariantOriginal})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(access.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(parsed.Path, "/"+source.ObjectKey) || parsed.Query().Get("OSSAccessKeyId") != "original-key" || access.ResourceID != clone.ID {
		t.Fatalf("recipient did not use immutable original location: %+v", access)
	}
}

func TestResourceObjectStaleOutboxProtectsImportedFiles(t *testing.T) {
	svc, db, dataDir := newResourceDeletionTestService(t)
	if err := db.AutoMigrate(&model.ResourceObject{}, &model.ResourceObjectPin{}); err != nil {
		t.Fatal(err)
	}
	source := &model.Resource{ID: "transfer-source", UserID: "alice", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "users/alice/image.png", Kind: "image", Size: 5}
	if err := svc.repo.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.repo.EnsureResourceObject(source); err != nil {
		t.Fatal(err)
	}
	clone, err := svc.repo.CloneResourceObjectForUser(source, "bob", "transfer-copy")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dataDir, "resources", filepath.FromSlash(source.ObjectKey))
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{path, path + ".thumb-v1.jpg"} {
		if err := os.WriteFile(file, []byte("image"), 0640); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.repo.DeleteResource("alice", source.ID); err != nil {
		t.Fatal(err)
	}
	// 模拟旧版本已排队、尚未执行的删除任务；不能信任排队时的引用检查。
	job := resourceObjectDeletionJob("alice", source, source.ObjectKey, time.Now())
	job.ObjectID = ""
	if err := svc.repo.EnqueueResourceDeletionJob(&job); err != nil {
		t.Fatal(err)
	}
	svc.drainResourceDeletionJobs(1)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stale outbox removed imported file: %v", err)
	}
	if _, err := svc.repo.ResourceForUser("alice", clone.ID); err == nil {
		t.Fatal("source owner gained clone access")
	}
	if err := svc.repo.DeleteResource("bob", clone.ID); err != nil {
		t.Fatal(err)
	}
	job = resourceObjectDeletionJob("bob", clone, clone.ObjectKey, time.Now())
	if err := svc.repo.EnqueueResourceDeletionJob(&job); err != nil {
		t.Fatal(err)
	}
	svc.drainResourceDeletionJobs(1)
	for _, file := range []string{path, path + ".thumb-v1.jpg"} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("last reference not reclaimed %s: %v", file, err)
		}
	}
}
