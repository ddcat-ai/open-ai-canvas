package repository

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCancelQueuedTaskRejectsStaleSnapshot(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:queued-task-cancel?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	task := model.Task{ID: "task-1", UserID: "user-1", Status: model.TaskStatusQueued}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimNextTask("worker-1", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim task: %+v, %v", claimed, err)
	}
	if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{"status": model.TaskStatusFailed, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.RequeueTaskMediaRecovery(&task, "checkpoint"); err != nil {
		t.Fatal(err)
	}
	intent := model.TaskCancellationIntent{Source: model.TaskCancellationUserRequest, ActorID: task.UserID}
	canceled, err := repo.CancelQueuedTaskIfCurrent(&task, time.Now(), intent)
	if err != nil || canceled {
		t.Fatalf("cancel with stale snapshot = %v, %v", canceled, err)
	}
}

func TestClaimTaskProviderCancellationOnlySucceedsOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:provider-cancel-claim?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "task-1", UserID: "user-1", Status: model.TaskStatusCancelled}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	repo := New(db)
	if err := repo.ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := repo.ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); !errors.Is(err, ErrTaskProviderCancellationConflict) {
		t.Fatalf("expected cancellation claim conflict, got %v", err)
	}
	stored, err := repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ProviderCancelStatus != model.ProviderCancelStatusRequested || stored.ProviderCancelAttempts != 1 {
		t.Fatalf("unexpected cancellation state: status=%s attempts=%d", stored.ProviderCancelStatus, stored.ProviderCancelAttempts)
	}
}
