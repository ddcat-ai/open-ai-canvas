package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func TestHomeHallModeFeatureAvailabilitySwitch(t *testing.T) {
	svc, _ := newFeatureAvailabilityTestService(t)
	admin := &model.User{ID: "admin-hall", Role: model.UserRoleAdmin}

	initial, err := svc.FeatureAvailability()
	if err != nil {
		t.Fatal(err)
	}
	if initial.HomeHallMode != platform.HomeHallModeInspirations {
		t.Fatalf("default HomeHallMode = %q, want %q", initial.HomeHallMode, platform.HomeHallModeInspirations)
	}

	for _, mode := range []string{platform.HomeHallModeDiscover, platform.HomeHallModeBoth, platform.HomeHallModeInspirations} {
		next := initial.FeatureAvailability
		next.HomeHallMode = mode
		updated, err := svc.UpdateFeatureAvailability(admin, next)
		if err != nil {
			t.Fatalf("UpdateFeatureAvailability(%q): %v", mode, err)
		}
		if updated.HomeHallMode != mode {
			t.Fatalf("HomeHallMode = %q, want %q", updated.HomeHallMode, mode)
		}
	}

	// 兼容旧客户端未传 homeHallMode 时保留既有配置，不意外重置。
	preserve := initial.FeatureAvailability
	preserve.HomeHallMode = platform.HomeHallModeDiscover
	if _, err := svc.UpdateFeatureAvailability(admin, preserve); err != nil {
		t.Fatal(err)
	}
	withoutMode := initial.FeatureAvailability
	withoutMode.HomeHallMode = ""
	kept, err := svc.UpdateFeatureAvailability(admin, withoutMode)
	if err != nil {
		t.Fatal(err)
	}
	if kept.HomeHallMode != platform.HomeHallModeDiscover {
		t.Fatalf("empty HomeHallMode should preserve %q, got %q", platform.HomeHallModeDiscover, kept.HomeHallMode)
	}

	bad := initial.FeatureAvailability
	bad.HomeHallMode = "invalid-mode"
	if _, err := svc.UpdateFeatureAvailability(admin, bad); err == nil {
		t.Fatal("expected error for invalid homeHallMode")
	}
}

func seedLocalTestImageResource(t *testing.T, svc *Service, userID string, content []byte) *model.Resource {
	t.Helper()
	res, _, err := svc.storeResource(userID, "image", "sample.png", "image/png", int64(len(content)), 1080, 1920, 0, bytes.NewReader(content), nil, true)
	if err != nil {
		t.Fatalf("storeResource: %v", err)
	}
	return res
}

func TestDiscoverCanvasPublishIsolationAndDeleteProtection(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	admin := &model.User{ID: "admin-1", Username: "admin-1", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(admin).Error; err != nil {
		t.Fatal(err)
	}

	imgBytes := []byte("fake-png-bytes-for-discover-snapshot")
	res := seedLocalTestImageResource(t, svc, admin.ID, imgBytes)
	srcAsset := &model.Asset{
		ID:          "asset-src-1",
		UserID:      admin.ID,
		Kind:        "image",
		Category:    model.AssetCategoryMaterial,
		Status:      model.AssetVersionStatusConfirmed,
		Title:       "原图素材",
		PayloadJSON: `{"id":"asset-src-1","kind":"image","title":"原图素材","coverUrl":"","tags":[],"data":{"storageKey":"resource:` + res.ID + `","dataUrl":"","width":1080,"height":1920,"bytes":36,"mimeType":"image/png"}}`,
	}
	if err := db.Create(srcAsset).Error; err != nil {
		t.Fatal(err)
	}
	srcCanvasPayload := `{"id":"canvas-src-1","title":"源画布","nodes":[{"id":"n1","type":"image","title":"主视觉","position":{"x":0,"y":0},"width":320,"height":240,"metadata":{"assetId":"asset-src-1","storageKey":"resource:` + res.ID + `","prompt":"赛博雨夜镜头","apiKey":"top-secret-key"}}],"connections":[]}`
	if err := db.Create(&model.CanvasProject{ID: "canvas-src-1", UserID: admin.ID, Title: "源画布", PayloadJSON: srcCanvasPayload, Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}

	created, err := svc.AdminCreateDiscoverCanvas(admin, AdminCreateDiscoverCanvasRequest{
		SourceCanvasID: "canvas-src-1",
		Title:          "赛博短剧模板",
		Description:    "测试快照隔离",
		Category:       "短剧分镜",
		Tags:           []string{"赛博", "分镜"},
		PublishNow:     true,
	})
	if err != nil {
		t.Fatalf("AdminCreateDiscoverCanvas: %v", err)
	}
	if created.CoverResourceID != res.ID || created.NodeCount != 1 || created.AssetCount != 1 {
		t.Fatalf("unexpected discover item stats: %+v", created)
	}

	// 删除源画布后，发现广场预览仍完整可用且不包含敏感字段。
	if err := db.Delete(&model.CanvasProject{}, "id = ?", "canvas-src-1").Error; err != nil {
		t.Fatal(err)
	}
	detail, err := svc.GetPublicDiscoverCanvas("", created.ID)
	if err != nil {
		t.Fatalf("GetPublicDiscoverCanvas after source delete: %v", err)
	}
	encoded, _ := json.Marshal(detail.Project)
	text := string(encoded)
	if strings.Contains(text, "top-secret-key") {
		t.Fatalf("snapshot leaked secret: %s", text)
	}
	wantURL := "/api/public/discover/canvases/" + created.ID + "/resources/" + res.ID + "/file"
	if !strings.Contains(text, wantURL) || !strings.Contains(text, "赛博雨夜镜头") {
		t.Fatalf("unexpected public preview payload: %s", text)
	}

	// 源资产的物理删除必须被发现广场引用保护拦截。
	if err := svc.deleteUserAssetWithResources(admin.ID, srcAsset.ID, true); err == nil || !strings.Contains(err.Error(), "发现广场") {
		t.Fatalf("expected discover reference protection error, got: %v", err)
	}

	// 已上架条目不可直接删除，须先下架。
	if err := svc.AdminDeleteDiscoverCanvas(admin, created.ID); err == nil {
		t.Fatal("expected error deleting published discover canvas")
	}
	if _, err := svc.AdminUnpublishDiscoverCanvas(admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AdminDeleteDiscoverCanvas(admin, created.ID); err != nil {
		t.Fatalf("AdminDeleteDiscoverCanvas after unpublish: %v", err)
	}
}

func TestDiscoverCanvasCoverFollowsSnapshotAndPreservesOverride(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	admin := &model.User{ID: "cover-curator", Username: "cover_curator", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	owner := &model.User{ID: "cover-author", Username: "cover_author", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, user := range []*model.User{admin, owner} {
		if err := db.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := seedLocalTestImageResource(t, svc, owner.ID, []byte("first-frame"))
	second := seedLocalTestImageResource(t, svc, owner.ID, []byte("second-frame"))
	payload := func(id string) string {
		return `{"id":"pinned","title":"cover","nodes":[],"connections":[],"cover":{"storageKey":"resource:` + id + `"}}`
	}
	project := model.CanvasProject{ID: "pinned", UserID: owner.ID, Title: "cover", PayloadJSON: payload(first.ID), Revision: 1}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	page, err := svc.UserCanvasProjectsPage(owner.ID, 1, 40, "", "", "")
	if err != nil || len(page.Projects) != 1 || page.Projects[0].Cover == nil || page.Projects[0].Cover.StorageKey != "resource:"+first.ID {
		t.Fatalf("list cover without preview nodes: %+v, %v", page, err)
	}
	item, err := svc.AdminCreateDiscoverCanvas(admin, AdminCreateDiscoverCanvasRequest{SourceCanvasID: project.ID, PublishNow: true})
	if err != nil || item.CustomCover || item.CoverResourceID != first.ID {
		t.Fatalf("create: %+v, %v", item, err)
	}
	update := func(req AdminUpdateDiscoverCanvasRequest, want string, custom bool) {
		t.Helper()
		result, err := svc.AdminUpdateDiscoverCanvas(admin, item.ID, req)
		if err != nil || result.CoverResourceID != want || result.CustomCover != custom {
			t.Fatalf("update: %+v, %v", result, err)
		}
	}
	if err := db.Model(&project).Update("payload_json", payload(second.ID)).Error; err != nil {
		t.Fatal(err)
	}
	detail, err := svc.GetPublicDiscoverCanvas("", item.ID)
	if err != nil || detail.Item.CoverResourceID != first.ID {
		t.Fatalf("snapshot changed before refresh: %+v, %v", detail, err)
	}
	update(AdminUpdateDiscoverCanvasRequest{RefreshSnapshot: true}, second.ID, false)
	update(AdminUpdateDiscoverCanvasRequest{CoverResourceID: &second.ID}, second.ID, true)
	if err := db.Model(&project).Update("payload_json", payload(first.ID)).Error; err != nil {
		t.Fatal(err)
	}
	update(AdminUpdateDiscoverCanvasRequest{RefreshSnapshot: true}, second.ID, true)
	row, err := svc.repo.DiscoverCanvasByID(item.ID)
	if err != nil || row.CoverMode != "snapshot_custom" || containsString(model.DecodeDiscoverStringSlice(row.SnapshotResourceIDsJSON), second.ID) {
		t.Fatalf("pinned image should be independent of the refreshed nodes: %+v, %v", row, err)
	}
	if err := db.Delete(&project).Error; err != nil {
		t.Fatal(err)
	}
	reset := ""
	update(AdminUpdateDiscoverCanvasRequest{CoverResourceID: &reset}, first.ID, false)
}

func TestDiscoverCanvasRejectsCrossUserResourceReferences(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	admin := &model.User{ID: "discover-admin-cross-user", Username: "discover-admin-cross-user", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	owner := &model.User{ID: "discover-owner-cross-user", Username: "discover-owner-cross-user", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, user := range []*model.User{admin, owner} {
		if err := db.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	foreign := seedLocalTestImageResource(t, svc, owner.ID, []byte("foreign-resource"))
	payload := `{"id":"cross-user-canvas","title":"越权引用","nodes":[{"id":"n1","type":"image","metadata":{"storageKey":"resource:` + foreign.ID + `"}}],"connections":[]}`
	if err := db.Create(&model.CanvasProject{ID: "cross-user-canvas", UserID: admin.ID, Title: "越权引用", PayloadJSON: payload}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminCreateDiscoverCanvas(admin, AdminCreateDiscoverCanvasRequest{SourceCanvasID: "cross-user-canvas", PublishNow: true}); err == nil {
		t.Fatal("expected cross-user resource reference to be rejected")
	}
}

func TestDiscoverCanvasPlanADeepCopyAndLike(t *testing.T) {
	svc, db, dataDir := newResourceDeletionTestService(t)
	admin := &model.User{ID: "admin-2", Username: "admin-2", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	viewer := &model.User{ID: "user-viewer", Username: "user-viewer", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{admin, viewer} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}

	imgBytes := []byte("real-image-payload-bytes-1234567890")
	srcRes := seedLocalTestImageResource(t, svc, admin.ID, imgBytes)
	srcCanvasPayload := `{"id":"canvas-src-2","title":"商拍模板","nodes":[{"id":"n-img","type":"image","title":"商品首帧","position":{"x":10,"y":20},"width":320,"height":240,"metadata":{"storageKey":"resource:` + srcRes.ID + `","content":"resource:` + srcRes.ID + `","prompt":"棚拍白底图"}},{"id":"n-txt","type":"text","title":"分镜脚本","position":{"x":380,"y":20},"width":280,"height":180,"metadata":{"content":"镜头 1：产品特写"}}],"connections":[{"id":"c1","fromNodeId":"n-txt","toNodeId":"n-img"}]}`
	if err := db.Create(&model.CanvasProject{ID: "canvas-src-2", UserID: admin.ID, Title: "商拍模板", PayloadJSON: srcCanvasPayload, Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}

	item, err := svc.AdminCreateDiscoverCanvas(admin, AdminCreateDiscoverCanvasRequest{
		SourceCanvasID: "canvas-src-2",
		Title:          "电商羽绒服模板",
		Category:       "电商商拍",
		PublishNow:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 点赞去重切换校验
	liked, likeCount, err := svc.ToggleDiscoverCanvasLike(viewer.ID, item.ID)
	if err != nil || !liked || likeCount != 1 {
		t.Fatalf("first like = (%v, %d, %v)", liked, likeCount, err)
	}
	liked, likeCount, err = svc.ToggleDiscoverCanvasLike(viewer.ID, item.ID)
	if err != nil || liked || likeCount != 0 {
		t.Fatalf("unlike = (%v, %d, %v)", liked, likeCount, err)
	}

	// 方案 A 一键同款（物理深拷贝）
	cloneRes, err := svc.StartDiscoverCanvasClone(viewer.ID, item.ID)
	if err != nil {
		t.Fatalf("StartDiscoverCanvasClone: %v", err)
	}
	if cloneRes.Status != model.DiscoverCloneStatusSucceeded || cloneRes.NewCanvasID == "" || cloneRes.CopiedAssetCount != 1 {
		t.Fatalf("unexpected clone status: %+v", cloneRes)
	}

	// 校验新 Resource 归属 viewer、ObjectKey 独立且磁盘字节完整一致
	var viewerResources []model.Resource
	if err := db.Where("user_id = ?", viewer.ID).Find(&viewerResources).Error; err != nil {
		t.Fatal(err)
	}
	if len(viewerResources) != 1 {
		t.Fatalf("viewer resources = %d, want 1", len(viewerResources))
	}
	copiedRes := viewerResources[0]
	if copiedRes.ID == srcRes.ID || copiedRes.ObjectKey == srcRes.ObjectKey {
		t.Fatalf("resource was not physically deep-copied: src=%+v copied=%+v", srcRes, copiedRes)
	}
	diskBytes, err := os.ReadFile(filepath.Join(dataDir, "resources", filepath.FromSlash(copiedRes.ObjectKey)))
	if err != nil {
		t.Fatalf("read copied file from disk: %v", err)
	}
	if !bytes.Equal(diskBytes, imgBytes) {
		t.Fatalf("copied file bytes mismatch: got %q, want %q", string(diskBytes), string(imgBytes))
	}

	// 校验新 Asset、AssetVersion、AssetRepresentation 及新画布通过 ValidateCanvasMediaAssets
	var viewerAssets []model.Asset
	if err := db.Where("user_id = ?", viewer.ID).Find(&viewerAssets).Error; err != nil {
		t.Fatal(err)
	}
	if len(viewerAssets) != 1 || viewerAssets[0].PrimaryVersionID == "" {
		t.Fatalf("unexpected viewer assets: %+v", viewerAssets)
	}
	newCanvas, err := svc.repo.CanvasProjectForUser(viewer.ID, cloneRes.NewCanvasID)
	if err != nil {
		t.Fatalf("load cloned canvas: %v", err)
	}
	if strings.Contains(newCanvas.PayloadJSON, srcRes.ID) {
		t.Fatalf("cloned canvas still references source resource ID %s", srcRes.ID)
	}
	if !strings.Contains(newCanvas.PayloadJSON, copiedRes.ID) || !strings.Contains(newCanvas.PayloadJSON, viewerAssets[0].ID) {
		t.Fatalf("cloned canvas missing remapped IDs: %s", newCanvas.PayloadJSON)
	}
	if err := svc.validateCanvasMediaAssets(viewer.ID, json.RawMessage(newCanvas.PayloadJSON)); err != nil {
		t.Fatalf("validateCanvasMediaAssets on cloned canvas failed: %v", err)
	}
	var clonedPayload map[string]any
	if err := json.Unmarshal([]byte(newCanvas.PayloadJSON), &clonedPayload); err != nil {
		t.Fatalf("unmarshal cloned canvas payload: %v", err)
	}
	vp, ok := clonedPayload["viewport"].(map[string]any)
	if !ok || vp == nil {
		t.Fatalf("cloned canvas viewport should be non-nil object, got %#v", clonedPayload["viewport"])
	}
	if k, ok := vp["k"].(float64); !ok || k <= 0 {
		t.Fatalf("cloned canvas viewport.k should be positive number, got %#v", vp["k"])
	}

	// 校验 clone_count 递增
	updatedItem, err := svc.repo.DiscoverCanvasByID(item.ID)
	if err != nil || updatedItem.CloneCount != 1 {
		t.Fatalf("discover cloneCount = %v, err=%v", updatedItem, err)
	}
}

func TestDiscoverCanvasCloneQuotaExceededLeavesNoOrphans(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	admin := &model.User{ID: "admin-3", Username: "admin-3", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	poorUser := &model.User{ID: "user-full", Username: "user-full", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{admin, poorUser} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 把系统基础单账号存储限制调小并给 poorUser 填满容量（storedFileLimit 最小走 runtime policy）
	policy, err := svc.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	limitBytes := gigabytes(policy.Resource.StoredFileGB)
	if err := db.Create(&model.Resource{
		ID: "res-existing-full", UserID: poorUser.ID, Kind: "image", Status: model.ResourceStatusReady,
		Provider: "local", ObjectKey: "users/user-full/full.png", Size: limitBytes - 10,
	}).Error; err != nil {
		t.Fatal(err)
	}

	srcRes := seedLocalTestImageResource(t, svc, admin.ID, []byte("exceeds-remaining-10-bytes-limit"))
	srcCanvasPayload := `{"id":"canvas-src-3","title":"超限模板","nodes":[{"id":"n1","type":"image","title":"图","position":{"x":0,"y":0},"width":320,"height":240,"metadata":{"storageKey":"resource:` + srcRes.ID + `"}}],"connections":[]}`
	if err := db.Create(&model.CanvasProject{ID: "canvas-src-3", UserID: admin.ID, Title: "超限模板", PayloadJSON: srcCanvasPayload, Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}
	item, err := svc.AdminCreateDiscoverCanvas(admin, AdminCreateDiscoverCanvasRequest{
		SourceCanvasID: "canvas-src-3", Title: "超限测试", PublishNow: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.StartDiscoverCanvasClone(poorUser.ID, item.ID); err == nil {
		t.Fatal("expected quota exceeded error")
	}

	var resCount, assetCount, canvasCount int64
	db.Model(&model.Resource{}).Where("user_id = ?", poorUser.ID).Count(&resCount)
	db.Model(&model.Asset{}).Where("user_id = ?", poorUser.ID).Count(&assetCount)
	db.Model(&model.CanvasProject{}).Where("user_id = ?", poorUser.ID).Count(&canvasCount)
	if resCount != 1 || assetCount != 0 || canvasCount != 0 {
		t.Fatalf("unexpected orphan counts: res=%d asset=%d canvas=%d", resCount, assetCount, canvasCount)
	}
}
