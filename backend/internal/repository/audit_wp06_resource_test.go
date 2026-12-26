package repository

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newWP06Repository(t *testing.T) (*Repository, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:wp06-%s-%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	return New(db), db
}

func TestDeleteDetachedResourcesChecksProjectCoverAndWorkbenchTools(t *testing.T) {
	repo, db := newWP06Repository(t)
	for _, id := range []string{"rc-cover", "rc-icon", "rc-wbcover", "rc-free"} {
		if err := db.Create(&model.Resource{ID: id, UserID: "u1", Provider: "local", ObjectKey: id + ".png", Status: model.ResourceStatusReady}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Project{ID: "p-cover", UserID: "u1", Name: "封面项目", CoverResourceID: "rc-cover"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkbenchTool{ID: "wt-icon", Name: "工具图标", IconResourceID: "rc-icon", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkbenchTool{ID: "wt-cover", Name: "工具封面", CoverResourceID: "rc-wbcover", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"rc-cover", "rc-icon", "rc-wbcover"} {
		// 模拟快照未包含、但事务前被挂上的引用：DeleteDetachedResources 内二次校验必须拒绝。
		err := repo.DeleteDetachedResources([]model.Resource{{ID: id, UserID: "u1", Provider: "local", ObjectKey: id + ".png"}}, nil)
		if !errors.Is(err, ErrResourceCleanupStillReferenced) {
			t.Fatalf("DeleteDetachedResources(%s) err = %v, want ErrResourceCleanupStillReferenced", id, err)
		}
		var count int64
		db.Model(&model.Resource{}).Where("id = ?", id).Count(&count)
		if count != 1 {
			t.Fatalf("resource %s was deleted despite direct reference", id)
		}
	}
	if err := repo.DeleteDetachedResources([]model.Resource{{ID: "rc-free", UserID: "u1", Provider: "local", ObjectKey: "rc-free.png"}}, nil); err != nil {
		t.Fatalf("unreferenced resource should be deletable: %v", err)
	}
}

func TestResourceReferenceSnapshotFiltersTaskLogsAndResultsByResource(t *testing.T) {
	repo, db := newWP06Repository(t)
	const rid = "res-snap-target"
	for i := 0; i < 30; i++ {
		payload := `{"url":"/api/resources/unrelated/file"}`
		url := "/api/resources/unrelated/file"
		if i == 0 {
			payload = `{"resourceId":"res-snap-target"}`
			url = "/api/resources/res-snap-target/file"
		}
		if err := db.Create(&model.Result{ID: fmt.Sprintf("r-%d", i), UserID: "u-snap", TaskID: "t1", Kind: "image", URL: url, Payload: payload}).Error; err != nil {
			t.Fatal(err)
		}
		logPayload := `{"path":"/api/resources/unrelated/file"}`
		if i == 0 {
			logPayload = `{"storageKey":"resource:res-snap-target"}`
		}
		if err := db.Create(&model.TaskLog{ID: fmt.Sprintf("l-%d", i), UserID: "u-snap", TaskID: "t1", Message: "log", Payload: logPayload}).Error; err != nil {
			t.Fatal(err)
		}
	}

	snapshot, err := repo.ResourceReferenceSnapshotExcludingAssets("u-snap", []string{"asset-x"}, []string{rid})
	if err != nil {
		t.Fatal(err)
	}
	resultsCount, logsCount := 0, 0
	for _, doc := range snapshot.Documents {
		switch doc.Kind {
		case "任务结果":
			resultsCount++
		case "任务日志":
			logsCount++
		}
	}
	if resultsCount != 1 || logsCount != 1 {
		t.Fatalf("expected 1 matching result and 1 log after SQL filter, got results=%d logs=%d", resultsCount, logsCount)
	}
}

func TestBindUntrackedResourceStoragesAttributesFailingRow(t *testing.T) {
	repo, db := newWP06Repository(t)
	rows := []model.Resource{
		{ID: "bt-1", UserID: "u1", Provider: "local", ObjectKey: "k1", Status: model.ResourceStatusReady},
		{ID: "bt-2", UserID: "u1", Provider: "local", ObjectKey: "k2", Status: model.ResourceStatusReady},
		{ID: "bt-3", UserID: "u1", Provider: "local", ObjectKey: "k3", Status: model.ResourceStatusReady},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 第 3 行的 object_key 在快照后被改动，导致其 CAS 条件失败。
	if err := db.Model(&model.Resource{}).Where("id = ?", "bt-3").Update("object_key", "k3-moved").Error; err != nil {
		t.Fatal(err)
	}
	err := repo.BindUntrackedResourceStorages(rows, "loc-1")
	var transferErr *ResourceTransferError
	if !errors.As(err, &transferErr) {
		t.Fatalf("expected ResourceTransferError, got %v", err)
	}
	if transferErr.ResourceID != "bt-3" {
		t.Fatalf("ResourceTransferError.ResourceID = %q, want bt-3", transferErr.ResourceID)
	}
	// 事务必须整体回滚，前两行不能残留半绑定状态。
	for _, id := range []string{"bt-1", "bt-2"} {
		var got model.Resource
		if err := db.First(&got, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if got.StorageSettingID != "" {
			t.Fatalf("row %s storage_setting_id = %q, want rollback to empty", id, got.StorageSettingID)
		}
	}
}

func TestUpdateOfficialAssetRecommendationIfStatusCAS(t *testing.T) {
	repo, db := newWP06Repository(t)
	now := time.Now()
	row := model.OfficialAssetRecommendation{ID: "rec-cas", AssetID: "a1", SubmitterID: "u1", Title: "t", Status: model.OfficialAssetRecommendationChangesRequested, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	from := []model.OfficialAssetRecommendationStatus{model.OfficialAssetRecommendationChangesRequested}
	ok1, err := repo.UpdateOfficialAssetRecommendationIfStatus(row.ID, from, map[string]any{"status": model.OfficialAssetRecommendationPending, "note": "first", "updated_at": now})
	if err != nil || !ok1 {
		t.Fatalf("first CAS update ok=%v err=%v", ok1, err)
	}
	ok2, err := repo.UpdateOfficialAssetRecommendationIfStatus(row.ID, from, map[string]any{"note": "second"})
	if err != nil || ok2 {
		t.Fatalf("stale CAS update should not apply: ok=%v err=%v", ok2, err)
	}
	var got model.OfficialAssetRecommendation
	if err := db.First(&got, "id = ?", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Note != "first" || got.Status != model.OfficialAssetRecommendationPending {
		t.Fatalf("row overwritten after CAS mismatch: note=%q status=%q", got.Note, got.Status)
	}
}
