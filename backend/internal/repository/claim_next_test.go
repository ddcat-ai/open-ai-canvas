package repository

import (
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestClaimNextResourceJobsRespectLease(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:claim-resource?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ResourceDeletionJob{}, &model.ResourceOffloadJob{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&model.ResourceDeletionJob{ID: "del-1", Status: model.ResourceDeletionStatusPending, NextAttemptAt: now.Add(-time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ResourceOffloadJob{ID: "off-1", ResourceID: "res-1", Status: model.ResourceOffloadStatusPending, NextAttemptAt: now.Add(-time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)

	claimed, err := repo.ClaimNextResourceDeletionJob("worker-1", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim deletion: %v %v", claimed, err)
	}
	if claimed.Status != model.ResourceDeletionStatusProcessing || claimed.LeaseOwner != "worker-1" || claimed.Attempts != 1 {
		t.Fatalf("claimed deletion = %+v", claimed)
	}
	second, err := repo.ClaimNextResourceDeletionJob("worker-2", time.Minute)
	if err != nil || second != nil {
		t.Fatalf("second deletion claim = %v %v", second, err)
	}
	if err := db.Model(&model.ResourceDeletionJob{}).Where("id = ?", claimed.ID).Update("lease_expires_at", now.Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	reclaimed, err := repo.ClaimNextResourceDeletionJob("worker-2", time.Minute)
	if err != nil || reclaimed == nil {
		t.Fatalf("reclaim deletion: %v %v", reclaimed, err)
	}
	if reclaimed.LeaseOwner != "worker-2" || reclaimed.Attempts != 2 {
		t.Fatalf("reclaimed deletion = %+v", reclaimed)
	}

	offload, err := repo.ClaimNextResourceOffloadJob("worker-1", time.Minute)
	if err != nil || offload == nil {
		t.Fatalf("claim offload: %v %v", offload, err)
	}
	if offload.Status != model.ResourceOffloadStatusProcessing || offload.LeaseOwner != "worker-1" || offload.Attempts != 1 {
		t.Fatalf("claimed offload = %+v", offload)
	}
	secondOffload, err := repo.ClaimNextResourceOffloadJob("worker-2", time.Minute)
	if err != nil || secondOffload != nil {
		t.Fatalf("second offload claim = %v %v", secondOffload, err)
	}
}

func TestClaimNextTaskProviderCancellationRespectsLease(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:claim-provider-cancel?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	requestedAt := time.Now().Add(-time.Minute)
	task := model.Task{
		ID:                        "cancel-1",
		UserID:                    "user",
		Status:                    model.TaskStatusCancelled,
		ProviderCancelStatus:      model.ProviderCancelStatusRequested,
		ProviderCancelRequestedAt: &requestedAt,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	claimed, err := repo.ClaimNextTaskProviderCancellation("worker-1", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim provider cancellation: %v %v", claimed, err)
	}
	if claimed.LeaseOwner != "worker-1" || claimed.ProviderCancelAttempts != 1 {
		t.Fatalf("claimed provider cancellation = %+v", claimed)
	}
	second, err := repo.ClaimNextTaskProviderCancellation("worker-2", time.Minute)
	if err != nil || second != nil {
		t.Fatalf("second provider cancellation claim = %v %v", second, err)
	}
}
