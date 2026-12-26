package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func newResourceAccessDimensionsService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.Resource{}, &model.ResourceObject{}, &model.OfficialAsset{}, &model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	// 本地资源访问地址用平台签名；预置密钥避免测试触发 settings-key 的原子落盘。
	if err := os.WriteFile(filepath.Join(dataDir, ".settings-key"), bytes.Repeat([]byte{7}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db), dataDir: dataDir}, db
}

func localImageResource(id, owner string, width, height int) *model.Resource {
	return &model.Resource{
		ID: id, UserID: owner, Kind: "image", Status: model.ResourceStatusReady, Provider: "local",
		ObjectKey: "users/" + owner + "/image/" + id + ".png", MimeType: "image/png", ETag: "etag-" + id,
		Width: width, Height: height,
	}
}

func TestResourceAccessOriginalDimensionsPerVariantAndUnknown(t *testing.T) {
	service, db := newResourceAccessDimensionsService(t)
	known := localImageResource("known", "owner", 2048, 1365)
	known.ThumbnailStatus, known.ThumbnailWidth, known.ThumbnailHeight = model.ThumbnailStatusReady, 512, 341
	unknown := localImageResource("unknown", "owner", 0, 0)
	unknown.ThumbnailStatus, unknown.ThumbnailWidth, unknown.ThumbnailHeight = model.ThumbnailStatusReady, 512, 512
	partial := localImageResource("partial", "owner", 1024, 0)
	video := &model.Resource{
		ID: "video", UserID: "owner", Kind: "video", Status: model.ResourceStatusReady, Provider: "local",
		ObjectKey: "users/owner/video/video.mp4", MimeType: "video/mp4", ETag: "etag-video", Width: 1920, Height: 1080,
	}
	for _, resource := range []*model.Resource{known, unknown, partial, video} {
		if err := db.Create(resource).Error; err != nil {
			t.Fatal(err)
		}
	}
	results, err := service.ResourceAccessBatch("owner", []ResourceAccessRequest{
		{ResourceID: "known", AccessOptions: ResourceAccessOptions{Variant: assets.VariantThumbnail}},
		{ResourceID: "unknown", AccessOptions: ResourceAccessOptions{Variant: assets.VariantThumbnail}},
		{ResourceID: "partial", AccessOptions: ResourceAccessOptions{Variant: assets.VariantOriginal}},
		{ResourceID: "video", AccessOptions: ResourceAccessOptions{Variant: assets.VariantOriginal}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("got %d results", len(results))
	}
	if results[0].Error != nil || results[0].Access == nil {
		t.Fatalf("known access error = %+v", results[0].Error)
	}
	if results[0].Access.ActualVariant != assets.VariantThumbnail {
		t.Fatalf("known actual variant = %q, want thumbnail", results[0].Access.ActualVariant)
	}
	if results[0].Access.OriginalWidth != 2048 || results[0].Access.OriginalHeight != 1365 {
		t.Fatalf("thumbnail request must report original dimensions, got %dx%d", results[0].Access.OriginalWidth, results[0].Access.OriginalHeight)
	}
	for index := 1; index < len(results); index++ {
		if results[index].Error != nil || results[index].Access == nil {
			t.Fatalf("item %d access = %+v", index, results[index])
		}
		if results[index].Access.OriginalWidth != 0 || results[index].Access.OriginalHeight != 0 {
			t.Fatalf("item %d leaked dimensions %dx%d", index, results[index].Access.OriginalWidth, results[index].Access.OriginalHeight)
		}
	}
}

func TestResourceAccessDimensionsFollowResourceObjectResolution(t *testing.T) {
	service, db := newResourceAccessDimensionsService(t)
	resource := &model.Resource{
		ID: "object-resource", UserID: "owner", ObjectID: "object-digest", Kind: "image", Status: model.ResourceStatusReady,
		Provider: "local", ObjectKey: "users/owner/image/object-resource.png", MimeType: "image/png", ETag: "etag-object",
		Width: 0, Height: 0,
	}
	object := &model.ResourceObject{
		ID: "object-digest", Status: "ready", ResourceID: resource.ID, Provider: "local",
		ObjectKey: resource.ObjectKey, MimeType: "image/png", Kind: "image", ETag: "etag-object",
		Width: 800, Height: 600, ThumbnailWidth: 160, ThumbnailHeight: 120,
	}
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(object).Error; err != nil {
		t.Fatal(err)
	}
	results, err := service.ResourceAccessBatch("owner", []ResourceAccessRequest{{ResourceID: resource.ID}})
	if err != nil || len(results) != 1 || results[0].Access == nil {
		if len(results) == 1 {
			t.Fatalf("item error = %+v", results[0].Error)
		}
		t.Fatalf("batch = %+v, %v", results, err)
	}
	if results[0].Access.OriginalWidth != 800 || results[0].Access.OriginalHeight != 600 {
		t.Fatalf("object dimensions = %dx%d, want 800x600", results[0].Access.OriginalWidth, results[0].Access.OriginalHeight)
	}
}

func TestResourceAccessSharedOfficialDimensionsAndForeignDenial(t *testing.T) {
	service, db := newResourceAccessDimensionsService(t)
	published := localImageResource("shared-image", "publisher", 1280, 720)
	if err := db.Create(published).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.OfficialAsset{ID: "official", ResourceID: published.ID, Status: model.OfficialAssetStatusPublished}).Error; err != nil {
		t.Fatal(err)
	}
	results, err := service.ResourceAccessBatch("viewer", []ResourceAccessRequest{{ResourceID: published.ID}})
	if err != nil || len(results) != 1 || results[0].Access == nil {
		t.Fatalf("shared access = %+v, %v", results, err)
	}
	if results[0].Access.OriginalWidth != 1280 || results[0].Access.OriginalHeight != 720 {
		t.Fatalf("shared dimensions = %dx%d", results[0].Access.OriginalWidth, results[0].Access.OriginalHeight)
	}
	private := localImageResource("private-image", "publisher", 640, 480)
	if err := db.Create(private).Error; err != nil {
		t.Fatal(err)
	}
	results, err = service.ResourceAccessBatch("viewer", []ResourceAccessRequest{{ResourceID: private.ID}})
	if err != nil || len(results) != 1 {
		t.Fatalf("private batch = %+v, %v", results, err)
	}
	if results[0].Access != nil || results[0].Error == nil || results[0].Error.Code != 404 {
		t.Fatalf("foreign resource leaked access: %+v", results[0])
	}
}

func TestResourceAccessTeamDimensionsUseTeamProxyContract(t *testing.T) {
	service, db := newResourceAccessDimensionsService(t)
	ownerKey := model.TeamContentKey("team-a")
	resource := localImageResource("team-image", ownerKey, 1600, 900)
	resource.ThumbnailStatus, resource.ThumbnailWidth, resource.ThumbnailHeight = model.ThumbnailStatusReady, 512, 288
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	results, err := service.ResourceAccessBatch(ownerKey, []ResourceAccessRequest{
		{ResourceID: resource.ID, AccessOptions: ResourceAccessOptions{Variant: assets.VariantThumbnail}},
	})
	if err != nil || len(results) != 1 || results[0].Access == nil {
		t.Fatalf("team access = %+v, %v", results, err)
	}
	access := results[0].Access
	if access.Delivery != assets.DeliveryProxy || !strings.Contains(access.URL, "/api/teams/team-a/workspace/resources/team-image/file") {
		t.Fatalf("team access = %+v", access)
	}
	if access.ActualVariant != assets.VariantThumbnail || !strings.Contains(access.URL, "variant=thumbnail") {
		t.Fatalf("team thumbnail access = %+v", access)
	}
	if access.OriginalWidth != 1600 || access.OriginalHeight != 900 {
		t.Fatalf("team dimensions = %dx%d", access.OriginalWidth, access.OriginalHeight)
	}
}
