package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestDramaPromptResolutionAndCancellationLockSegmentFirstPostgres(t *testing.T) {
	db := newBillingTerminalDB(t, "postgres")
	if err := db.AutoMigrate(&model.DramaSegment{}, &model.DramaJob{}); err != nil {
		t.Fatal(err)
	}
	segment := model.DramaSegment{ID: "segment", ProjectID: "project", EpisodeID: "episode", Revision: 1, PromptStatus: model.DramaMediaRunning}
	job := model.DramaJob{ID: "job", ProjectID: segment.ProjectID, ShotID: segment.ID, EpisodeID: segment.EpisodeID, TaskID: "task", Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobRunning}
	for _, value := range []any{&segment, &job} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx := db.WithContext(ctx).Begin()
	defer tx.Rollback()
	var pid int
	if err := tx.Raw("SELECT pg_backend_pid() FROM drama_segments WHERE id = ? FOR UPDATE", segment.ID).Scan(&pid).Error; err != nil {
		t.Fatal(err)
	}
	writer := make(chan error, 1)
	rewrite := job
	rewrite.Status = model.DramaJobQueued
	go func() {
		writer <- New(db.WithContext(ctx)).ResolveInvalidDramaPrompt(&rewrite, job.TaskID, segment.Revision)
	}()
	waitForPostgresLock(t, ctx, db, pid, writer)
	canceled := job
	canceled.Status = model.DramaJobCanceled
	if err := New(tx).BindDramaJobTask(&canceled, job.Status, job.TaskID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-writer; !errors.Is(err, ErrDramaJobChanged) {
		t.Fatalf("stale prompt write: %v", err)
	}
	current, err := New(db).DramaSegment(segment.ProjectID, segment.ID)
	if err != nil || current.PromptStatus != segment.PromptStatus {
		t.Fatalf("stale prompt update was not rolled back: %+v, %v", current, err)
	}
}

func TestDramaRetryLocksOnlySelectedFailuresPostgres(t *testing.T) {
	db := newBillingTerminalDB(t, "postgres")
	if err := db.AutoMigrate(&model.DramaSegment{}, &model.DramaJob{}, &model.DramaCast{}, &model.DramaEpisode{}); err != nil {
		t.Fatal(err)
	}
	first := model.DramaSegment{ID: "first", ProjectID: "project", EpisodeID: "episode", VideoStatus: model.DramaMediaFailed}
	later := model.DramaSegment{ID: "later", ProjectID: first.ProjectID, EpisodeID: first.EpisodeID, SegmentIndex: 1, VideoStatus: model.DramaMediaRunning}
	if err := db.Create(&[]model.DramaSegment{first, later}).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx := db.WithContext(ctx).Begin()
	defer tx.Rollback()
	repo := New(tx)
	targets, err := repo.FailedDramaTargetsForUpdate(first.ProjectID, "")
	if err != nil || len(targets.Segments) != 1 || targets.Segments[0] != first.ID {
		t.Fatalf("targets: %+v, %v", targets, err)
	}
	// 收件箱读完失败项之后，另一个事务刚刚写回带原片的失败。它不属于用户请求的这批任务。
	if err := New(db.WithContext(ctx)).UpdateDramaSegmentFields(later.ID, map[string]any{"video_status": model.DramaMediaFailed, "video_resource_id": "paid"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LatestFailedDramaMediaJobs(first.ProjectID, targets); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.RetryFailedDramaSegments(first.ProjectID, targets.Segments, true); err != nil || n != 1 {
		t.Fatalf("unexpected number of updates: %d, %v", n, err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	current, err := New(db).DramaSegment(first.ProjectID, later.ID)
	if err != nil || current.VideoStatus != model.DramaMediaFailed || current.VideoResourceID != "paid" {
		t.Fatalf("concurrent failure bypassed recovery: %+v, %v", current, err)
	}
}
