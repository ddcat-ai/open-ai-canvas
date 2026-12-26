package repository

import (
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
)

func newM046Repository(t *testing.T) *Repository {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "m046-rewrite.db") + "?_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.DramaEpisode{}, &model.DramaSegment{}); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func seedM046Rewrite(t *testing.T, repo *Repository, stage string, review bool, segmentRevision int64) (string, string, string) {
	t.Helper()
	const projectID, episodeID, segmentID = "m046-project", "m046-episode", "m046-segment"
	episode := model.DramaEpisode{ID: episodeID, ProjectID: projectID, Number: 1, Stage: stage, RewriteReviewRequired: review, Revision: 11}
	if err := repo.db.Create(&episode).Error; err != nil {
		t.Fatal(err)
	}
	segment := model.DramaSegment{ID: segmentID, ProjectID: projectID, EpisodeID: episodeID, SegmentIndex: 1, Revision: segmentRevision, VideoPrompt: "旧提示词", PromptStatus: model.DramaMediaRunning}
	if err := repo.db.Create(&segment).Error; err != nil {
		t.Fatal(err)
	}
	return projectID, episodeID, segmentID
}

func m046RewriteFields() map[string]any {
	return map[string]any{"video_prompt": "新提示词", "prompt_status": model.DramaMediaReady, "prompt_error": ""}
}

// 段落 revision 在作业提交前被用户递增：改写结果必须报过期，不能静默丢弃后按成功结束。
func TestAuditM046ApplyDramaRewritePromptRejectsStaleSegmentRevision(t *testing.T) {
	repo := newM046Repository(t)
	projectID, episodeID, segmentID := seedM046Rewrite(t, repo, model.DramaEpisodePrompts, true, 7)
	if err := repo.db.Model(&model.DramaSegment{}).Where("id = ?", segmentID).Update("revision", 8).Error; err != nil {
		t.Fatal(err)
	}
	err := repo.ApplyDramaRewritePrompt(projectID, episodeID, segmentID, 7, m046RewriteFields())
	if !errors.Is(err, ErrDramaRewriteStale) {
		t.Fatalf("ApplyDramaRewritePrompt() error = %v, want ErrDramaRewriteStale", err)
	}
	segment, err := repo.DramaSegment(projectID, segmentID)
	if err != nil {
		t.Fatal(err)
	}
	if segment.VideoPrompt != "旧提示词" || segment.PromptStatus != model.DramaMediaRunning || segment.Revision != 8 {
		t.Fatalf("stale rewrite must not touch the segment: %+v", segment)
	}
	episode, err := repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if episode.Stage != model.DramaEpisodePrompts {
		t.Fatalf("stale rewrite must roll back the episode lock update, stage = %q", episode.Stage)
	}
}

// 剧集已离开提示词阶段或改写标记已清除：同样必须报过期。
func TestAuditM046ApplyDramaRewritePromptRejectsStaleEpisodeState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stage  string
		review bool
	}{
		{name: "stage_changed", stage: model.DramaEpisodeReview, review: true},
		{name: "review_cleared", stage: model.DramaEpisodePrompts, review: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newM046Repository(t)
			projectID, episodeID, segmentID := seedM046Rewrite(t, repo, tc.stage, tc.review, 7)
			err := repo.ApplyDramaRewritePrompt(projectID, episodeID, segmentID, 7, m046RewriteFields())
			if !errors.Is(err, ErrDramaRewriteStale) {
				t.Fatalf("ApplyDramaRewritePrompt() error = %v, want ErrDramaRewriteStale", err)
			}
			segment, err := repo.DramaSegment(projectID, segmentID)
			if err != nil {
				t.Fatal(err)
			}
			if segment.VideoPrompt != "旧提示词" || segment.PromptStatus != model.DramaMediaRunning {
				t.Fatalf("stale rewrite must not touch the segment: %+v", segment)
			}
		})
	}
}

// 版本与阶段都仍然匹配时，改写照常落库并在全部段处理完后进入审阅阶段。
func TestAuditM046ApplyDramaRewritePromptAppliesWhenCurrent(t *testing.T) {
	repo := newM046Repository(t)
	projectID, episodeID, segmentID := seedM046Rewrite(t, repo, model.DramaEpisodePrompts, true, 7)
	if err := repo.ApplyDramaRewritePrompt(projectID, episodeID, segmentID, 7, m046RewriteFields()); err != nil {
		t.Fatalf("ApplyDramaRewritePrompt() error = %v", err)
	}
	segment, err := repo.DramaSegment(projectID, segmentID)
	if err != nil {
		t.Fatal(err)
	}
	if segment.VideoPrompt != "新提示词" || segment.PromptStatus != model.DramaMediaReady {
		t.Fatalf("current rewrite was not applied: %+v", segment)
	}
	episode, err := repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if episode.Stage != model.DramaEpisodeReview {
		t.Fatalf("episode stage = %q, want review", episode.Stage)
	}
}
