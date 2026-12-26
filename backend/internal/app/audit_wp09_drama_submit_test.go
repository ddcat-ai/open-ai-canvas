package app

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// TestDramaDispatchTransientSubmitErrorKeepsJobQueued 证明提交阶段读库失败不会把作业判失败、暂停作品。
func TestDramaDispatchTransientSubmitErrorKeepsJobQueued(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewEvery).Project.ID
	var episode model.DramaEpisode
	for range 20 {
		runDramaTicks(t, svc, project, 1)
		if err := fake.db.Where("project_id = ? AND stage = ?", project, model.DramaEpisodeReview).First(&episode).Error; err == nil {
			break
		}
	}
	if episode.ID == "" {
		t.Fatal("episode did not reach prompt review")
	}
	var segment model.DramaSegment
	if err := fake.db.Where("episode_id = ?", episode.ID).First(&segment).Error; err != nil {
		t.Fatalf("load segment: %v", err)
	}
	if err := fake.db.Model(&model.DramaSegment{}).Where("id = ?", segment.ID).Update("prompt_status", "").Error; err != nil {
		t.Fatal(err)
	}
	job := model.DramaJob{ID: newID(), ProjectID: project, EpisodeID: episode.ID, ShotID: segment.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued, Priority: segmentPriority(dramaRankPrompt, episode.Number, segment.SegmentIndex), Label: "audit transient submit"}
	if err := fake.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	injected := false
	if err := fake.db.Callback().Query().After("gorm:query").Register("audit_wp09_drama_segment_read", func(query *gorm.DB) {
		if !injected || query.Error != nil {
			return
		}
		if query.Statement.Table == "drama_segments" && strings.HasSuffix(strings.TrimSpace(query.Statement.SQL.String()), "LIMIT 1") {
			query.AddError(errors.New("audit: database is busy"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Query().Remove("audit_wp09_drama_segment_read") })

	production, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	injected = true
	tickErr := svc.tickDrama(production)
	injected = false
	if tickErr == nil {
		t.Fatal("transient submit error must be returned so the next tick retries")
	}
	stored, err := svc.repo.DramaJob(project, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.DramaJobQueued || stored.TaskID != "" {
		t.Fatalf("transient submit error must keep the job queued: %+v", stored)
	}
	if strings.Contains(stored.AttemptsJSON, "rejected") {
		t.Fatalf("transient submit error must not record a rejected attempt: %s", stored.AttemptsJSON)
	}
	after, err := svc.repo.DramaSegment(project, segment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.PromptStatus == model.DramaMediaFailed || after.PromptError != "" {
		t.Fatalf("transient submit error must not fail the segment: %+v", after)
	}
	fresh, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Status != model.DramaStatusRunning {
		t.Fatalf("transient submit error must not pause the production: %+v", fresh)
	}
}
