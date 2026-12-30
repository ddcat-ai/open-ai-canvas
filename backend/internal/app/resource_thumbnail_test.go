package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func TestResourceThumbnailLocalDeliveryAndCleanup(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	svc.startResourceThumbnailWorker()
	original := thumbnailTestPNG(t, 1536, 864)
	resource, err := svc.UploadResourceFile("user-1", "reference.png", int64(len(original)), "image", 1536, 864, 0, bytes.NewReader(original))
	if err != nil {
		t.Fatal(err)
	}
	request := []ResourceAccessRequest{{ResourceID: resource.ID, AccessOptions: ResourceAccessOptions{Variant: assets.VariantThumbnail}}}
	other, err := svc.ResourceAccessBatch("user-2", request)
	if err != nil || len(other) != 1 || other[0].Access != nil || other[0].Error == nil || other[0].Error.Code != http.StatusNotFound {
		t.Fatalf("unauthorized access = %#v, %v", other, err)
	}
	stored, err := svc.repo.Resource(resource.ID)
	if err != nil || stored.ThumbnailStatus != "" {
		t.Fatalf("resource changed before authorized access: %#v, %v", stored, err)
	}
	initial := thumbnailAccess(t, svc, resource)
	if initial.ActualVariant != assets.VariantOriginal || initial.FallbackReason != "thumbnail_processing" || initial.RefreshAt.Sub(initial.IssuedAt) != resourceThumbnailRefreshDelay {
		t.Fatalf("initial thumbnail access = %#v", initial)
	}
	access := awaitResourceThumbnail(t, svc, resource)
	if access.ActualVariant != assets.VariantThumbnail || access.Delivery != assets.DeliveryLocal || access.Revision == initial.Revision {
		t.Fatalf("ready thumbnail access = %#v", access)
	}
	signed, err := url.Parse(access.URL)
	if err != nil {
		t.Fatal(err)
	}
	query := signed.Query()
	delivery, err := svc.PreparePublicResourceDelivery(resource.ID, query.Get("expires"), query.Get("signature"), ResourceAccessOptions{Variant: assets.ResourceVariant(query.Get("variant"))}, "")
	if err != nil {
		t.Fatal(err)
	}
	if delivery.Stream.Resource.MimeType != "image/jpeg" {
		t.Fatalf("thumbnail MIME = %q", delivery.Stream.Resource.MimeType)
	}
	assertResourceThumbnailImage(t, delivery.Stream.Body, len(original))

	download, err := svc.PrepareResourceDelivery(resource.UserID, resource.ID, ResourceAccessOptions{Purpose: assets.PurposeDownload, Variant: assets.VariantThumbnail}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer download.Stream.Body.Close()
	body, err := io.ReadAll(download.Stream.Body)
	if err != nil || download.Access.ActualVariant != assets.VariantOriginal || !bytes.Equal(body, original) {
		t.Fatalf("original download = %s, %d bytes, %v", download.Access.ActualVariant, len(body), err)
	}
	asset := model.Asset{ID: "thumbnail-asset", UserID: resource.UserID, PayloadJSON: `{"data":{"storageKey":"resource:` + resource.ID + `"}}`}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	sharedResource := *resource
	sharedResource.ID = "thumbnail-shared-resource"
	if err := db.Create(&sharedResource).Error; err != nil {
		t.Fatal(err)
	}
	sharedAsset := model.Asset{ID: "thumbnail-shared-asset", UserID: resource.UserID, PayloadJSON: `{"data":{"storageKey":"resource:` + sharedResource.ID + `"}}`}
	if err := db.Create(&sharedAsset).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUserAsset(asset.UserID, asset.ID); err != nil {
		t.Fatal(err)
	}
	keys := []string{resource.ObjectKey, assets.ThumbnailObjectKey(resource.ObjectKey)}
	for _, key := range keys {
		if _, err := os.Stat(svc.resourceObjectPath(key)); err != nil {
			t.Fatalf("shared object %q: %v", key, err)
		}
	}
	assertModelCount(t, db, &model.ResourceDeletionJob{}, "resource_id = ?", 0, resource.ID)
	if err := svc.DeleteUserAsset(sharedAsset.UserID, sharedAsset.ID); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		waitForResourceThumbnail(t, func() bool {
			_, err := os.Stat(svc.resourceObjectPath(key))
			return os.IsNotExist(err)
		})
	}
}

func TestResourceThumbnailReadsExistingS3ObjectAndDeliversFromCDN(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, _, _ := newResourceDeletionTestService(t)
	const originalKey = "users/user-1/image/existing-reference.png"
	thumbnailKey := assets.ThumbnailObjectKey(originalKey)
	original := thumbnailTestPNG(t, 1536, 864)
	var thumbnails sync.Map
	origin := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/bucket/"+originalKey:
			writer.Header().Set("Content-Type", "image/png")
			_, _ = writer.Write(original)
		case request.Method == http.MethodPut && request.URL.Path == "/bucket/"+thumbnailKey:
			if request.Header.Get("Content-Type") != "image/jpeg" {
				t.Errorf("thumbnail upload MIME = %q", request.Header.Get("Content-Type"))
			}
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Error(err)
			}
			thumbnails.Store(thumbnailKey, body)
		case request.Method == http.MethodGet && request.URL.Path == "/"+thumbnailKey:
			if body, ok := thumbnails.Load(thumbnailKey); ok {
				writer.Header().Set("Content-Type", "image/jpeg")
				_, _ = writer.Write(body.([]byte))
				return
			}
			http.NotFound(writer, request)
		default:
			t.Errorf("unexpected storage request %s %s", request.Method, request.URL.Path)
			http.NotFound(writer, request)
		}
	}))
	defer origin.Close()
	settings, err := json.Marshal(ossSettingValue{
		Enabled: true, Provider: s3Provider, Endpoint: origin.URL, Region: "us-east-1", Bucket: "bucket",
		AccessKeyID: "fixture-access", AccessKeySecret: strings.Repeat("k", 32), CDNBaseURL: origin.URL,
		Delivery: storage.DeliverySettings{CDNAuthMode: "public"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: string(settings)}); err != nil {
		t.Fatal(err)
	}
	resource := &model.Resource{ID: "existing-resource", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, Provider: s3Provider, Endpoint: origin.URL, Bucket: "bucket", ObjectKey: originalKey, MimeType: "image/png", Size: int64(len(original))}
	if err := svc.repo.CreateResource(resource); err != nil {
		t.Fatal(err)
	}
	svc.startResourceThumbnailWorker()
	access := awaitResourceThumbnail(t, svc, resource)
	if access.ActualVariant != assets.VariantThumbnail || access.Delivery != assets.DeliveryCDN || !strings.HasSuffix(access.URL, "/"+thumbnailKey) {
		t.Fatalf("thumbnail delivery = %#v", access)
	}
	response, err := origin.Client().Get(access.URL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("CDN status = %d", response.StatusCode)
	}
	assertResourceThumbnailImage(t, response.Body, len(original))
}

func TestResourceThumbnailFallbackForInvalidAndSmallImages(t *testing.T) {
	svc, _, _ := newResourceDeletionTestService(t)
	svc.startResourceThumbnailWorker()
	for _, fixture := range []struct {
		id, reason string
		data       []byte
	}{
		{id: "small", reason: "thumbnail_not_needed", data: thumbnailTestPNG(t, 48, 48)},
		{id: "invalid", reason: "thumbnail_failed", data: []byte("corrupt png")},
	} {
		resource, _, err := svc.storeResource("user-1", "image", fixture.id+".png", "image/png", int64(len(fixture.data)), 0, 0, 0, bytes.NewReader(fixture.data), nil, true)
		if err != nil {
			t.Fatal(err)
		}
		access := awaitResourceThumbnail(t, svc, resource)
		if access.ActualVariant != assets.VariantOriginal || access.FallbackReason != fixture.reason {
			t.Fatalf("%s fallback = %#v", fixture.id, access)
		}
	}
}

func TestResourceThumbnailOffloadRejectsStaleSignatureAndMetadata(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	svc.startResourceThumbnailWorker()
	original := thumbnailTestPNG(t, 900, 700)
	resource, _, err := svc.storeResource("user-1", "image", "offloaded.png", "image/png", int64(len(original)), 900, 700, 0, bytes.NewReader(original), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// 普通上传会绑定共享对象；这里恢复为尚未对象化、等待补传的本地资源。
	if resource.ObjectID != "" {
		if err := db.Delete(&model.ResourceObject{}, "id = ?", resource.ObjectID).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&model.Resource{}).Where("id = ?", resource.ID).UpdateColumn("object_id", "").Error; err != nil {
			t.Fatal(err)
		}
		resource.ObjectID = ""
	}
	access := awaitResourceThumbnail(t, svc, resource)
	if access.ActualVariant != assets.VariantThumbnail {
		t.Fatalf("access before offload = %#v", access)
	}
	job := &model.ResourceOffloadJob{
		ResourceID: resource.ID, UserID: resource.UserID, LocalObjectKey: resource.ObjectKey,
		TargetProvider: s3Provider, TargetEndpoint: "https://example.com", TargetBucket: "bucket", TargetObjectKey: resource.ObjectKey,
	}
	switched, err := svc.repo.SwitchResourceToObjectStorage(job, "new-etag")
	if err != nil || !switched {
		t.Fatalf("switch resource = %t, %v", switched, err)
	}
	updated, err := svc.repo.UpdateResourceThumbnail(resource, map[string]any{"thumbnail_status": model.ThumbnailStatusReady})
	if err != nil || updated {
		t.Fatalf("old location updated thumbnail = %t, %v", updated, err)
	}
	current, err := svc.repo.Resource(resource.ID)
	if err != nil || current.ThumbnailStatus != "" || current.ThumbnailSize != 0 {
		t.Fatalf("offloaded thumbnail metadata = %#v, %v", current, err)
	}
	parsed, err := url.Parse(access.URL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	delivery, err := svc.PreparePublicResourceDelivery(resource.ID, query.Get("expires"), query.Get("signature"), ResourceAccessOptions{Variant: assets.VariantThumbnail}, "")
	if err == nil || delivery != nil {
		t.Fatalf("stale thumbnail signature resolved to %#v, %v", delivery, err)
	}
	if !svc.removeUnreferencedLocalObject(resource.ObjectKey, "") {
		t.Fatal("offloaded files were not cleaned up")
	}
	if _, err := os.Stat(svc.resourceObjectPath(assets.ThumbnailObjectKey(resource.ObjectKey))); !os.IsNotExist(err) {
		t.Fatalf("old local thumbnail remained: %v", err)
	}
}

func thumbnailTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var output bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, width, height))
	_, _ = rand.New(rand.NewSource(10)).Read(pixels.Pix)
	if err := png.Encode(&output, pixels); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func thumbnailAccess(t *testing.T, svc *Service, resource *model.Resource) *ResourceAccess {
	t.Helper()
	results, err := svc.ResourceAccessBatch(resource.UserID, []ResourceAccessRequest{{ResourceID: resource.ID, AccessOptions: ResourceAccessOptions{Variant: assets.VariantThumbnail}}})
	if err != nil || len(results) != 1 || results[0].Access == nil {
		t.Fatalf("thumbnail access = %#v, %v", results, err)
	}
	return results[0].Access
}

func awaitResourceThumbnail(t *testing.T, svc *Service, resource *model.Resource) *ResourceAccess {
	t.Helper()
	var access *ResourceAccess
	waitForResourceThumbnail(t, func() bool {
		access = thumbnailAccess(t, svc, resource)
		return access.FallbackReason != "thumbnail_processing"
	})
	return access
}

func waitForResourceThumbnail(t *testing.T, settled func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !settled() {
		if time.Now().After(deadline) {
			t.Fatal("thumbnail operation did not settle")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertResourceThumbnailImage(t *testing.T, body io.ReadCloser, originalBytes int) {
	t.Helper()
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	dimensions, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || dimensions.Width != 512 || dimensions.Height != 288 || len(data) >= originalBytes/10 {
		t.Fatalf("thumbnail = %dx%d, %d bytes from %d original bytes, %v", dimensions.Width, dimensions.Height, len(data), originalBytes, err)
	}
	t.Logf("thumbnail %dx%d: %d bytes from %d original bytes", dimensions.Width, dimensions.Height, len(data), originalBytes)
}
