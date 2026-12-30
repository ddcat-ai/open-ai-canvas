package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTaskResourceReferenceLifecycle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:task-resource-reference?mode=memory&cache=shared&_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	testTaskResourceReferenceLifecycle(t, db)
}

func TestTaskResourceReferenceLifecyclePostgres(t *testing.T) {
	db := ecommerceBatchTestPostgres(t)
	testTaskResourceReferenceLifecycle(t, db)
	testConcurrentTaskResourceDeletion(t, db)
}

func testTaskResourceReferenceLifecycle(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	input := model.Resource{ID: "input-resource", UserID: "owner", Status: model.ResourceStatusReady}
	output := model.Resource{ID: "result-resource", UserID: "owner", Status: model.ResourceStatusReady}
	if err := db.Create([]model.Resource{input, output}).Error; err != nil {
		t.Fatal(err)
	}
	task := model.Task{
		ID: "task", UserID: "owner", Status: model.TaskStatusSucceeded,
		InputJSON:  `{"resourceIds":["input-resource","input-resource"],"message":"unrelated-noise"}`,
		ResultJSON: `{"url":"/api/resources/result-resource/file"}`,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	check := func(want map[string]string, wantBlocked bool) {
		t.Helper()
		refs, err := repo.taskResourceReferences(task.UserID, []string{input.ID, output.ID, "unrelated-noise"})
		if err != nil || len(refs) != len(want) {
			t.Fatalf("references = %+v, err = %v, want %v", refs, err, want)
		}
		for _, ref := range refs {
			if want[ref.ResourceID] != ref.TaskResourceRole || ref.BlocksAssetDelete() != wantBlocked {
				t.Fatalf("unexpected reference or delete policy: %+v", ref)
			}
		}
	}
	both := map[string]string{input.ID: model.TaskResourceInput, output.ID: model.TaskResourceResult}
	check(both, false)
	if err := repo.BackfillTaskResourceReferences(50); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.Task(task.ID)
	if err != nil || !stored.ResourceReferencesIndexed {
		t.Fatalf("task was not indexed: %v", err)
	}
	check(both, false)
	if err := repo.DeleteDetachedResources([]model.Resource{output}, nil); !errors.Is(err, ErrResourceCleanupStillReferenced) {
		t.Fatalf("cleanup recheck = %v", err)
	}
	if err := db.Model(&task).Update("result_json", "{}").Error; err != nil {
		t.Fatal(err)
	}
	stored, err = repo.Task(task.ID)
	if err != nil || stored.ResourceReferencesIndexed {
		t.Fatalf("legacy write did not invalidate index: %v", err)
	}
	check(map[string]string{input.ID: model.TaskResourceInput}, false)
	if err := repo.BackfillTaskResourceReferences(50); err != nil {
		t.Fatal(err)
	}
	check(map[string]string{input.ID: model.TaskResourceInput}, false)
	if err := db.Delete(&task).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.TaskResourceReference{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("task delete left %d reference rows: %v", count, err)
	}

	task = model.Task{ID: "live", UserID: "owner", Status: model.TaskStatusQueued, InputJSON: `{"resourceId":"input-resource"}`}
	if err := repo.CreateTaskWithActiveLimit(&task, 5); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&task).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	retry := &model.Task{ID: task.ID, InputJSON: `{"resourceId":"result-resource"}`}
	if _, err := repo.RetryTaskWithBilling(task.UserID, retry, nil, 5); err != nil {
		t.Fatal(err)
	}
	check(map[string]string{output.ID: model.TaskResourceInput}, true)
	// 模拟用户发起删除后任务被重试，事务复查必须重新保护这份输入。
	asset := model.Asset{ID: "retry-input", UserID: task.UserID, PayloadJSON: `{"resourceId":"result-resource"}`}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	purge := func() error {
		return repo.DeleteAssetsAndResources(task.UserID, []string{asset.ID}, []string{output.ID}, nil, true)
	}
	if err := purge(); !errors.Is(err, ErrResourceCleanupStillReferenced) {
		t.Fatalf("purge during retry = %v, want active task rejection", err)
	}
	if err := db.Model(&task).Update("status", model.TaskStatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	completed, err := repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	completed.Status, completed.ResultJSON = model.TaskStatusSucceeded, `{"resourceId":"input-resource"}`
	if err := repo.SaveTaskCompletion(completed, model.TaskStatusRunning, nil); err != nil {
		t.Fatal(err)
	}
	check(map[string]string{input.ID: model.TaskResourceResult, output.ID: model.TaskResourceInput}, false)
	if err := repo.DeleteDetachedResources([]model.Resource{input}, nil); !errors.Is(err, ErrResourceCleanupStillReferenced) {
		t.Fatalf("cleanup recheck after completion = %v", err)
	}
	if err := purge(); err != nil {
		t.Fatalf("purge input after retry completed: %v", err)
	}
	check(map[string]string{input.ID: model.TaskResourceResult, output.ID: model.TaskResourceInput}, false)
	late := &model.Task{
		ID: "render", UserID: task.UserID, Type: model.TaskTypeTimelineRender, Status: model.TaskStatusQueued,
		InputJSON: `{"storageKey":"resource:unavailable-render-input"}`,
	}
	if err := repo.CreateTaskWithActiveLimit(late, 5); err != nil {
		t.Fatalf("render input validation moved ahead of the worker: %v", err)
	}
	refs, err := repo.taskResourceReferences(task.UserID, []string{"unavailable-render-input"})
	if err != nil || len(refs) != 1 || refs[0].ID != late.ID {
		t.Fatalf("render input reference = %+v, err = %v", refs, err)
	}
}

func testConcurrentTaskResourceDeletion(t *testing.T, db *gorm.DB) {
	t.Helper()
	resource := model.Resource{ID: "concurrent-resource", UserID: "owner", Status: model.ResourceStatusReady}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	deletion := db.Begin()
	if deletion.Error != nil {
		t.Fatal(deletion.Error)
	}
	defer deletion.Rollback()

	var deletionPID int
	if err := deletion.Raw("SELECT pg_backend_pid()").Scan(&deletionPID).Error; err != nil {
		t.Fatal(err)
	}
	if err := New(deletion).DeleteDetachedResources([]model.Resource{resource}, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	task := &model.Task{
		ID: "concurrent-task", UserID: resource.UserID, Status: model.TaskStatusQueued,
		InputJSON: `{"resourceId":"concurrent-resource"}`,
	}
	writer := make(chan error, 1)
	go func() { writer <- New(db.WithContext(ctx)).CreateTaskWithActiveLimit(task, 5) }()

	waitForPostgresLock(t, ctx, db, deletionPID, writer)
	if err := deletion.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-writer; !errors.Is(err, ErrResourceCleanupSetChanged) {
		t.Fatalf("task wrote a reference to a deleted resource: %v", err)
	}
	if _, err := New(db).Task(task.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("task write was not rolled back: %v", err)
	}
}

func waitForPostgresLock(t *testing.T, ctx context.Context, db *gorm.DB, blockerPID int, writer <-chan error) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err := db.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid)))", blockerPID).Scan(&blocked).Error
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-writer:
			t.Fatalf("writer did not wait for transaction %d: %v", blockerPID, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
}
