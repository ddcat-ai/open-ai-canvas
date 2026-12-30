package app

import (
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// TestDramaDirectStoryboardDBErrorKeepsEpisodeRetryable 证明分镜导入遇到未分类的数据库错误时
// 不把错误写进 episode.error，下一轮 tick 仍会重新进入导入并成功。
func TestDramaDirectStoryboardDBErrorKeepsEpisodeRetryable(t *testing.T) {
	svc, fake := newDramaTestService(t)
	settings := DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, ReviewMode: DramaReviewAuto, EpisodeMode: DramaEpisodeModeChapter, ChaptersPerEpisode: 1}
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	const board = "场景\t动作\t时长\t转场\n客运总站\t旅客停下\t2\tcut\n老车站\t两人对望\t2\tcut"
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "清晨班车", SourceFormat: production.SourceStoryboard, Settings: settings, Start: true, Chapters: []DramaChapterInput{{Title: "相遇", Text: board}}})
	if err != nil || len(summary.Episodes) != 1 {
		t.Fatalf("create storyboard drama: %v", err)
	}
	project := summary.Project.ID
	episodeID := summary.Episodes[0].ID
	// 跳过作品圣经，直接进入分集制作，让本轮 tick 走到分镜导入。
	if err := svc.repo.UpdateDramaProduction(project, map[string]any{"stage": model.DramaStageProduce}); err != nil {
		t.Fatal(err)
	}

	// 本轮 tick 的第一次 DramaCasts 查询来自 loadCasts，第二次来自 applyScriptShots；
	// 只让后者失败，模拟分镜导入内部的数据库瞬时错误。
	var castsReads atomic.Int32
	inject := true
	if err := fake.db.Callback().Query().After("gorm:query").Register("audit_m038_drama_casts_read", func(query *gorm.DB) {
		if query.Error != nil || query.Statement.Table != "drama_casts" {
			return
		}
		if inject && castsReads.Add(1) == 2 {
			query.AddError(errors.New("audit: database is busy"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Query().Remove("audit_m038_drama_casts_read") })

	production, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	tickErr := svc.tickDrama(production)
	if tickErr == nil {
		t.Fatal("unclassified storyboard import error must be returned so the next tick retries")
	}
	inject = false
	held, err := svc.repo.DramaEpisode(project, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if held.Error != "" {
		t.Fatalf("transient DB error must not be written into episode.error: %q", held.Error)
	}
	if (held.Stage != model.DramaEpisodeQueued && held.Stage != model.DramaEpisodeScript) || held.ShotCount != 0 {
		t.Fatalf("transient DB error must leave the episode at the import step: %+v", held)
	}

	runDramaTicks(t, svc, project, 1)
	retried, err := svc.repo.DramaEpisode(project, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Error != "" || retried.Stage != model.DramaEpisodePrompts || retried.ShotCount != 2 {
		t.Fatalf("next tick must re-enter storyboard import and succeed: %+v", retried)
	}
}
