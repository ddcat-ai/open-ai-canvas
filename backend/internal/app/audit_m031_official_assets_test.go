package app

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// TestM031OfficialAssetsPageBatchesResourceLookup 守的是官方素材分页不再对
// 每条素材单独查一次 Resource：一页 120 条只能触发一次 resources 表查询。
func TestM031OfficialAssetsPageBatchesResourceLookup(t *testing.T) {
	svc, db := newProjectAssetLinkTestService(t)
	if err := db.AutoMigrate(&model.OfficialAsset{}, &model.OfficialAssetImport{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 120; i++ {
		resourceID := fmt.Sprintf("m031-res-%03d", i)
		if err := db.Create(&model.Resource{ID: resourceID, UserID: "m031-admin", Kind: "image", Width: 640, Height: 360, Size: 100, Status: model.ResourceStatusReady}).Error; err != nil {
			t.Fatal(err)
		}
		asset := model.OfficialAsset{
			ID: "m031-oa-" + resourceID, ResourceID: resourceID, Title: fmt.Sprintf("M031 官方素材 %03d", i),
			MediaType: model.OfficialAssetMediaTypeImage, Status: model.OfficialAssetStatusPublished, CreatedBy: "m031-admin",
		}
		if err := db.Create(&asset).Error; err != nil {
			t.Fatal(err)
		}
	}

	var resourceQueries int64
	if err := db.Callback().Query().Before("gorm:query").Register("m031_count_official_res_queries", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "resources" {
			atomic.AddInt64(&resourceQueries, 1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	page, err := svc.officialAssetsPage("", 1, 120, OfficialAssetPageFilter{}, true)
	db.Callback().Query().Remove("m031_count_official_res_queries")
	if err != nil {
		t.Fatalf("officialAssetsPage failed: %v", err)
	}
	if page.Total != 120 || len(page.Items) != 120 {
		t.Fatalf("page = total %d items %d, want 120/120", page.Total, len(page.Items))
	}
	if n := atomic.LoadInt64(&resourceQueries); n != 1 {
		t.Fatalf("resources table queries = %d, want 1 for a 120-item page", n)
	}
	for _, item := range page.Items {
		if item.Width != 640 || item.Height != 360 {
			t.Fatalf("resource dimensions missing for %s: width=%d height=%d", item.ID, item.Width, item.Height)
		}
	}
}

// TestM031OfficialAssetResourceOwnershipValidation 守的是官方素材只能引用
// 当前管理员自己的资源或平台存储位置的资源，且创建、改资源两处都校验。
func TestM031OfficialAssetResourceOwnershipValidation(t *testing.T) {
	svc, db := newProjectAssetLinkTestService(t)
	if err := db.AutoMigrate(&model.OfficialAsset{}, &model.OfficialAssetImport{}, &model.StorageLocation{}); err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "m031-admin", Role: model.UserRoleAdmin}
	other := &model.User{ID: "m031-other"}
	locations := []model.StorageLocation{
		{ID: "m031-loc-platform", Scope: "platform", Provider: "aliyun", LocationDigest: "m031-platform", Active: true},
		{ID: "m031-loc-user", Scope: "user", OwnerID: other.ID, Provider: "aliyun", LocationDigest: "m031-user", Active: true},
	}
	for i := range locations {
		if err := db.Create(&locations[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	resources := []model.Resource{
		{ID: "m031-res-foreign-local", UserID: other.ID, Kind: "image", Provider: "local", ObjectKey: "f.png", Status: model.ResourceStatusReady},
		{ID: "m031-res-admin-own", UserID: admin.ID, Kind: "image", Provider: "local", ObjectKey: "own.png", Status: model.ResourceStatusReady},
		{ID: "m031-res-foreign-platform", UserID: other.ID, Kind: "image", Provider: "aliyun", StorageSettingID: "m031-loc-platform", ObjectKey: "p.png", Status: model.ResourceStatusReady},
		{ID: "m031-res-foreign-user-oss", UserID: other.ID, Kind: "image", Provider: "aliyun", StorageSettingID: "m031-loc-user", ObjectKey: "u.png", Status: model.ResourceStatusReady},
	}
	for i := range resources {
		if err := db.Create(&resources[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	assertBadRequest := func(t *testing.T, err error) {
		t.Helper()
		var appErr *AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("err = %v, want 400 AppError", err)
		}
		if !strings.Contains(appErr.Message, "不属于当前管理员") {
			t.Fatalf("err message = %q, want ownership rejection", appErr.Message)
		}
	}

	_, err := svc.CreateOfficialAsset(admin, CreateOfficialAssetRequest{ResourceID: "m031-res-foreign-local", Title: "M031 外来私有图", MediaType: "image"})
	assertBadRequest(t, err)
	_, err = svc.CreateOfficialAsset(admin, CreateOfficialAssetRequest{ResourceID: "m031-res-foreign-user-oss", Title: "M031 外来用户 OSS 图", MediaType: "image"})
	assertBadRequest(t, err)
	var rejectedRows int64
	if err := db.Model(&model.OfficialAsset{}).Where("resource_id IN ?", []string{"m031-res-foreign-local", "m031-res-foreign-user-oss"}).Count(&rejectedRows).Error; err != nil {
		t.Fatal(err)
	}
	if rejectedRows != 0 {
		t.Fatalf("rejected resource created %d official asset rows", rejectedRows)
	}

	detail, err := svc.CreateOfficialAsset(admin, CreateOfficialAssetRequest{ResourceID: "m031-res-admin-own", Title: "M031 管理员自有图", MediaType: "image"})
	if err != nil {
		t.Fatalf("admin own resource should be accepted: %v", err)
	}
	if detail.ResourceID != "m031-res-admin-own" {
		t.Fatalf("created resource = %q, want m031-res-admin-own", detail.ResourceID)
	}
	if _, err := svc.CreateOfficialAsset(admin, CreateOfficialAssetRequest{ResourceID: "m031-res-foreign-platform", Title: "M031 平台存储图", MediaType: "image"}); err != nil {
		t.Fatalf("platform-scoped storage resource should be accepted: %v", err)
	}

	foreignID := "m031-res-foreign-local"
	_, err = svc.UpdateOfficialAsset(admin, detail.ID, UpdateOfficialAssetRequest{ResourceID: &foreignID})
	assertBadRequest(t, err)
	var got model.OfficialAsset
	if err := db.First(&got, "id = ?", detail.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.ResourceID != "m031-res-admin-own" {
		t.Fatalf("rejected update changed resource_id to %q", got.ResourceID)
	}
}
