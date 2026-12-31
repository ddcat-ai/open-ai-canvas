package app

import (
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// TestDramaGroupingFailurePausesBeforeDispatch 证明按章分集在 plan 内失败并暂停作品后，
// 本轮的生成任务不会被派发出去。
func TestDramaGroupingFailurePausesBeforeDispatch(t *testing.T) {
	svc, fake := newDramaTestService(t)
	chapters := make([]DramaChapterInput, 0, 4)
	for i := 0; i < 4; i++ {
		chapters = append(chapters, DramaChapterInput{Title: "长章", Text: strings.Repeat("字", 11000)})
	}
	settings := DramaSettings{ReviewMode: DramaReviewAuto, MediaMode: DramaMediaManual, Concurrency: 16, Models: fakeDramaModels}
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "分集失败暂停", Start: true, Settings: settings, Chapters: chapters})
	if err != nil {
		t.Fatal(err)
	}
	project := summary.Project.ID
	row, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	row.Stage, row.PlanDone, row.PlanCursor = model.DramaStageProduce, false, 0
	if err := svc.repo.UpdateDramaProduction(project, map[string]any{"stage": model.DramaStageProduce, "plan_done": false, "plan_cursor": 0}); err != nil {
		t.Fatal(err)
	}
	next := parseDramaSettings(row.SettingsJSON)
	next.EpisodeMode, next.ChaptersPerEpisode = DramaEpisodeModeChapter, 4
	if _, err := svc.UpdateDramaSettings("usr-drama", project, UpdateDramaSettingsRequest{Settings: &next}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cast := model.DramaCast{ID: newID(), ProjectID: project, Kind: "character", Name: "甲", Appearance: "黑发少年", ImageStatus: model.DramaMediaQueued, Position: 0, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := fake.db.Create(&cast).Error; err != nil {
		t.Fatal(err)
	}
	production, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.tickDrama(production); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != model.DramaStatusPaused || saved.PauseReason == "" {
		t.Fatalf("grouping failure must pause the production: %+v", saved)
	}
	if len(fake.requests) != 0 {
		t.Fatalf("paused tick must not dispatch generation tasks: %+v", fake.requests)
	}
	var jobs []model.DramaJob
	if err := fake.db.Where("project_id = ? AND kind = ?", project, model.DramaJobCastImage).Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	for _, job := range jobs {
		if job.Status != model.DramaJobQueued {
			t.Fatalf("cast job must remain queued while paused: %+v", job)
		}
	}
}
