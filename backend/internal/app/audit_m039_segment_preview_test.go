package app

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// TestDramaSegmentPromptPreviewErrorDoesNotWriteUnlabeledPrompt 证明段提示词预演遇到资源查询失败时，
// 不会清空参考图编号继续撰写，而是把错误交回调度器等待下一轮重试。
func TestDramaSegmentPromptPreviewErrorDoesNotWriteUnlabeledPrompt(t *testing.T) {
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
	rid := fake.resource("usr-drama", "image", "image/png")
	if err := fake.db.Model(&model.DramaCast{}).Where("project_id = ?", project).Updates(map[string]any{"image_status": model.DramaMediaReady, "image_resource_id": rid}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fake.db.Model(&model.DramaSegment{}).Where("id = ?", segment.ID).Updates(map[string]any{"prompt_status": "", "video_prompt": ""}).Error; err != nil {
		t.Fatal(err)
	}
	job := model.DramaJob{ID: newID(), ProjectID: project, EpisodeID: episode.ID, ShotID: segment.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued, Priority: segmentPriority(dramaRankPrompt, episode.Number, segment.SegmentIndex), Label: "audit prompt preview resource error"}
	if err := fake.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	injected := false
	if err := fake.db.Callback().Query().After("gorm:query").Register("audit_m039_resource_read", func(query *gorm.DB) {
		if injected && query.Error == nil && query.Statement.Table == "resources" {
			query.AddError(errors.New("audit: database is busy"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Query().Remove("audit_m039_resource_read") })

	production, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	injected = true
	tickErr := svc.tickDrama(production)
	injected = false
	if tickErr == nil {
		t.Fatal("resource lookup error in preview must be returned so the next tick retries")
	}
	after, err := svc.repo.DramaSegment(project, segment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.PromptStatus == model.DramaMediaReady || after.VideoPrompt != "" {
		t.Fatalf("resource lookup error must not write an unlabeled prompt: %+v", after)
	}
	stored, err := svc.repo.DramaJob(project, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.DramaJobQueued {
		t.Fatalf("job must remain queued after transient preview error: %+v", stored)
	}
}
