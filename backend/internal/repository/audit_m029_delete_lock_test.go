package repository

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestAssetDeleteRechecksActiveTaskResourceReference(t *testing.T) {
	repo, db := newWP06Repository(t)
	resource := model.Resource{ID: "res-lock-target", UserID: "u-lock", Provider: "local", ObjectKey: "res-lock-target.png", Status: model.ResourceStatusReady}
	asset := model.Asset{ID: "asset-lock-target", UserID: "u-lock", Title: "任务引用素材", PayloadJSON: `{"data":{"storageKey":"resource:res-lock-target"}}`}
	task := model.Task{ID: "task-lock-target", UserID: "u-lock", Status: model.TaskStatusRunning, InputJSON: `{"resourceId":"res-lock-target"}`}
	for _, item := range []any{&resource, &asset, &task} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}

	for _, purge := range []bool{false, true} {
		err := repo.DeleteAssetsAndResources("u-lock", []string{asset.ID}, []string{resource.ID}, nil, purge)
		if !errors.Is(err, ErrResourceCleanupStillReferenced) {
			t.Fatalf("DeleteAssetsAndResources(purge=%t) err = %v, want ErrResourceCleanupStillReferenced", purge, err)
		}
	}
	var assetCount int64
	if err := db.Model(&model.Asset{}).Where("id = ?", asset.ID).Count(&assetCount).Error; err != nil {
		t.Fatal(err)
	}
	if assetCount != 1 {
		t.Fatalf("asset count = %d, want 1", assetCount)
	}
}

func TestResourceReferenceSnapshotSkipsLogsAndResultsWhenNoResourceIDs(t *testing.T) {
	repo, db := newWP06Repository(t)
	if err := db.Create(&model.Result{ID: "empty-r1", UserID: "u-empty", TaskID: "t-empty", Kind: "image", URL: "/api/resources/whatever/file", Payload: `{"resourceId":"whatever"}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.TaskLog{ID: "empty-l1", UserID: "u-empty", TaskID: "t-empty", Message: "log", Payload: `{"storageKey":"resource:whatever"}`}).Error; err != nil {
		t.Fatal(err)
	}

	snapshot, err := repo.ResourceReferenceSnapshotExcludingAssets("u-empty", []string{"asset-x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range snapshot.Documents {
		if doc.Kind == "任务结果" || doc.Kind == "任务日志" {
			t.Fatalf("empty resourceIDs must skip full scan, got %s %s", doc.Kind, doc.ID)
		}
	}
}
