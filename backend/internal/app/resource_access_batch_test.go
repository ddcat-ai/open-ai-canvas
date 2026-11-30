package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound/outboundtest"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

func TestResourceAccessBatchReusesStorageSettingsForStoryboard(t *testing.T) {
	outboundtest.PublicDNS(t, "s3.amazonaws.com")
	service, db := newStorageAccessBatchTestService(t)
	storageSettings := ossSettingValue{Enabled: true, Provider: aliyunOSSProvider, Endpoint: "https://s3.amazonaws.com", Bucket: "frames", AccessKeyID: "frames-key", AccessKeySecret: strings.Repeat("k", 32)}
	location, err := service.upsertStorageLocation("platform", "", storageSettings)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: encodeStorageSettingsForAccessTest(t, service, storageSettings)}); err != nil {
		t.Fatal(err)
	}
	resources := make([]model.Resource, 18)
	requests := make([]ResourceAccessRequest, len(resources))
	for index := range resources {
		id := fmt.Sprintf("frame-%02d", index)
		resources[index] = model.Resource{ID: id, UserID: "owner", Kind: "image", Status: model.ResourceStatusReady, Provider: storageSettings.Provider, Endpoint: storageSettings.Endpoint, Bucket: storageSettings.Bucket, StorageSettingID: location.ID, ObjectKey: "still/" + id + ".png", MimeType: "image/png", ThumbnailStatus: model.ThumbnailStatusReady}
		requests[index] = ResourceAccessRequest{ResourceID: id, AccessOptions: ResourceAccessOptions{Variant: assets.VariantThumbnail}}
	}
	if err := db.Create(&resources).Error; err != nil {
		t.Fatal(err)
	}
	reads := countStorageAccessBatchQueries(t, db)
	results, err := service.ResourceAccessBatch("owner", requests)
	if err != nil || len(results) != len(requests) {
		t.Fatalf("batch = %d items, %v", len(results), err)
	}
	for index, item := range results {
		if item.Access == nil || item.Access.ResourceID != resources[index].ID || item.Access.ActualVariant != assets.VariantThumbnail || item.Access.Delivery != assets.DeliveryOrigin {
			t.Fatalf("item %d = %+v", index, item)
		}
		expectedPath := "/" + assets.ThumbnailObjectKey(resources[index].ObjectKey)
		parsed, err := url.Parse(item.Access.URL)
		if err != nil || !strings.HasSuffix(parsed.Path, expectedPath) || parsed.Query().Get("Signature") == "" {
			t.Fatalf("item %d did not sign its thumbnail object", index)
		}
	}
	t.Logf("18 thumbnail descriptors used %v", reads)
	if reads["resources"] != 1 || reads["storage_locations"] != 1 || reads["system_settings"] != 2 {
		t.Errorf("expected 1 resource, 1 location, and 2 system setting reads, got %v", reads)
	}
}

func TestResourceAccessBatchIsolatesStorageSettingsAndItemErrors(t *testing.T) {
	outboundtest.PublicDNS(t, "s3.amazonaws.com")
	service, db := newStorageAccessBatchTestService(t)
	const endpoint = "https://s3.amazonaws.com"
	const bucket = "frames"
	settings := ossSettingValue{Enabled: true, Provider: aliyunOSSProvider, Endpoint: endpoint, Bucket: bucket, AccessKeySecret: strings.Repeat("k", 32), Delivery: storage.DeliverySettings{CDNAuthMode: "public"}}
	for _, ownerID := range []string{"owner", "publisher"} {
		settings.AccessKeyID = ownerID + "-key"
		settings.CDNBaseURL = "https://" + ownerID + ".example.com"
		if err := service.repo.CreateUserOSSSetting(&model.UserOSSSetting{ID: ownerID + "-storage", UserID: ownerID, Enabled: true, ValueJSON: encodeStorageSettingsForAccessTest(t, service, settings)}); err != nil {
			t.Fatal(err)
		}
	}
	settings.AccessKeyID, settings.CDNBaseURL = "archive-key", "https://archive.example.com"
	archive, err := service.upsertStorageLocation("platform", "", settings)
	if err != nil {
		t.Fatal(err)
	}
	broken := &model.StorageLocation{ID: "broken", Scope: "platform", Provider: aliyunOSSProvider, LocationDigest: "broken", ValueJSON: "invalid JSON"}
	if err := service.repo.CreateStorageLocation(broken); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		id, ownerID, locationID, objectBucket, wantHost string
		wantError                                       int
	}{
		{id: "personal", ownerID: "owner", objectBucket: bucket, wantHost: "owner.example.com"},
		{id: "official", ownerID: "publisher", objectBucket: bucket, wantHost: "publisher.example.com"},
		{id: "private", ownerID: "publisher", objectBucket: bucket, wantError: http.StatusNotFound},
		{id: "broken-1", ownerID: "owner", locationID: broken.ID, objectBucket: bucket, wantError: http.StatusServiceUnavailable},
		{id: "broken-2", ownerID: "owner", locationID: broken.ID, objectBucket: bucket, wantError: http.StatusServiceUnavailable},
		{id: "archive", ownerID: "owner", locationID: archive.ID, objectBucket: bucket, wantHost: "archive.example.com"},
		{id: "archive-moved", ownerID: "owner", locationID: archive.ID, objectBucket: "other", wantHost: "other.s3.amazonaws.com"},
	}
	requests := make([]ResourceAccessRequest, 0, len(fixtures))
	for _, fixture := range fixtures {
		resource := &model.Resource{ID: fixture.id, UserID: fixture.ownerID, Kind: "image", Status: model.ResourceStatusReady, Provider: settings.Provider, Endpoint: endpoint, Bucket: fixture.objectBucket, StorageSettingID: fixture.locationID, ObjectKey: "still/" + fixture.id + ".png", MimeType: "image/png"}
		if err := service.repo.CreateResource(resource); err != nil {
			t.Fatal(err)
		}
		requests = append(requests, ResourceAccessRequest{ResourceID: fixture.id})
	}
	if err := db.Create(&model.OfficialAsset{ID: "published", ResourceID: "official", Status: model.OfficialAssetStatusPublished}).Error; err != nil {
		t.Fatal(err)
	}
	reads := countStorageAccessBatchQueries(t, db)
	results, err := service.ResourceAccessBatch("owner", requests)
	if err != nil || len(results) != len(fixtures) {
		t.Fatalf("batch = %d items, %v", len(results), err)
	}
	for index, item := range results {
		fixture := fixtures[index]
		if fixture.wantError != 0 {
			if item.Access != nil || item.Error == nil || item.Error.Code != fixture.wantError {
				t.Errorf("item %s = %+v, want error %d", fixture.id, item, fixture.wantError)
			}
			continue
		}
		if item.Access == nil {
			t.Fatalf("item %s = %+v, want access", fixture.id, item)
		}
		parsed, err := url.Parse(item.Access.URL)
		if err != nil || parsed.Host != fixture.wantHost || !strings.HasSuffix(parsed.Path, "/"+fixture.id+".png") {
			t.Errorf("item %s did not use its own storage location", fixture.id)
		}
	}
	if reads["storage_locations"] != 3 || reads["user_oss_settings"] != 2 {
		t.Errorf("expected 3 location and 2 owner settings reads, got %v", reads)
	}
}

func newStorageAccessBatchTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.Resource{}, &model.OfficialAsset{}, &model.StorageLocation{}, &model.SystemSetting{}, &model.UserOSSSetting{}); err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db), dataDir: t.TempDir()}, db
}

func encodeStorageSettingsForAccessTest(t *testing.T, service *Service, setting ossSettingValue) string {
	t.Helper()
	encrypted, err := service.encryptOSSSettingSecrets(setting)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func countStorageAccessBatchQueries(t *testing.T, db *gorm.DB) map[string]int {
	t.Helper()
	reads := make(map[string]int)
	callback := db.Callback().Query()
	const name = "test:count_resource_access_storage"
	if err := callback.After("gorm:query").Register(name, func(query *gorm.DB) {
		reads[query.Statement.Table]++
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = callback.Remove(name) })
	return reads
}
