package repository

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

func newM027Repository(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "m027-recommendations.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// 并发批准与驳回（带状态条件的写入）只能有一方生效，且推荐状态与正式素材必须一致。
func TestM027ApproveAndRejectRaceKeepsRecommendationConsistent(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("rec-m027-%d", i)
		now := time.Now().UTC()
		row := model.OfficialAssetRecommendation{ID: id, AssetID: "asset-1", SubmitterID: "user-1", Title: "t", Status: model.OfficialAssetRecommendationPending, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}

		reviewedAt := time.Now().UTC()
		approveFields := map[string]any{
			"status":            model.OfficialAssetRecommendationApproved,
			"official_asset_id": "oas-" + id,
			"reviewer_id":       "admin-approve",
			"reviewed_at":       reviewedAt,
			"updated_at":        reviewedAt,
		}
		rejectFields := map[string]any{
			"status":      model.OfficialAssetRecommendationRejected,
			"reviewer_id": "admin-reject",
			"reviewed_at": reviewedAt,
			"updated_at":  reviewedAt,
		}
		official := &model.OfficialAsset{ID: "oas-" + id, ResourceID: "res-1", Title: "t", Status: model.OfficialAssetStatusPublished, CreatedBy: "admin-approve", CreatedAt: reviewedAt, UpdatedAt: reviewedAt}

		start := make(chan struct{})
		var approveErr, rejectErr error
		var rejected bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			approveErr = repo.ApproveOfficialAssetRecommendation(id, official, approveFields)
		}()
		go func() {
			defer wg.Done()
			<-start
			var err error
			rejected, err = repo.UpdateOfficialAssetRecommendationIfStatus(id, []model.OfficialAssetRecommendationStatus{model.OfficialAssetRecommendationPending, model.OfficialAssetRecommendationChangesRequested}, rejectFields)
			rejectErr = err
		}()
		close(start)
		wg.Wait()

		if approveErr != nil && !errors.Is(approveErr, gorm.ErrRecordNotFound) {
			t.Fatalf("approve unexpected error: %v", approveErr)
		}
		if rejectErr != nil {
			t.Fatalf("reject CAS unexpected error: %v", rejectErr)
		}
		approved := approveErr == nil
		if approved == rejected {
			t.Fatalf("iteration %d: exactly one of approve/reject must win, approved=%v rejected=%v", i, approved, rejected)
		}

		var got model.OfficialAssetRecommendation
		if err := db.First(&got, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		var officialCount int64
		if err := db.Model(&model.OfficialAsset{}).Where("id = ?", "oas-"+id).Count(&officialCount).Error; err != nil {
			t.Fatal(err)
		}
		if approved {
			if got.Status != model.OfficialAssetRecommendationApproved || got.OfficialAssetID != "oas-"+id || officialCount != 1 {
				t.Fatalf("iteration %d: approve winner inconsistent: status=%q official_asset_id=%q official_count=%d", i, got.Status, got.OfficialAssetID, officialCount)
			}
		} else {
			if got.Status != model.OfficialAssetRecommendationRejected || got.OfficialAssetID != "" || officialCount != 0 {
				t.Fatalf("iteration %d: reject winner inconsistent: status=%q official_asset_id=%q official_count=%d", i, got.Status, got.OfficialAssetID, officialCount)
			}
		}
	}
}

// 驳回与用户重新提交（状态条件写入）并发时，已驳回的推荐不得被改回 pending。
func TestM027RejectAndResubmitRaceOnlyOneTransitionWins(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("rec-m027-resubmit-%d", i)
		now := time.Now().UTC()
		row := model.OfficialAssetRecommendation{ID: id, AssetID: "asset-1", SubmitterID: "user-1", Title: "t", Status: model.OfficialAssetRecommendationChangesRequested, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		// 两位参与者都读到了 changes_requested；CAS 的 from 必须是各自读取到的确切状态，
		// 不能传 [pending, changes_requested] 这样的宽集合，否则先重提为 pending 后旧的驳回仍会命中。
		observed := []model.OfficialAssetRecommendationStatus{model.OfficialAssetRecommendationChangesRequested}
		start := make(chan struct{})
		var rejectErr, resubmitErr error
		var rejected, resubmitted bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			rejected, rejectErr = repo.UpdateOfficialAssetRecommendationIfStatus(id, observed, map[string]any{"status": model.OfficialAssetRecommendationRejected, "updated_at": now})
		}()
		go func() {
			defer wg.Done()
			<-start
			resubmitted, resubmitErr = repo.UpdateOfficialAssetRecommendationIfStatus(id, []model.OfficialAssetRecommendationStatus{model.OfficialAssetRecommendationChangesRequested}, map[string]any{"status": model.OfficialAssetRecommendationPending, "updated_at": now})
		}()
		close(start)
		wg.Wait()
		if rejectErr != nil || resubmitErr != nil {
			t.Fatalf("iteration %d unexpected errors: reject=%v resubmit=%v", i, rejectErr, resubmitErr)
		}
		if rejected == resubmitted {
			t.Fatalf("iteration %d: exactly one transition must win, rejected=%v resubmitted=%v", i, rejected, resubmitted)
		}
		var got model.OfficialAssetRecommendation
		if err := db.First(&got, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if rejected && got.Status != model.OfficialAssetRecommendationRejected {
			t.Fatalf("iteration %d: rejected winner final status=%q", i, got.Status)
		}
		if resubmitted && got.Status != model.OfficialAssetRecommendationPending {
			t.Fatalf("iteration %d: resubmitted winner final status=%q", i, got.Status)
		}
	}
}
