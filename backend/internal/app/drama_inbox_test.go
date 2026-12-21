package app

import (
	"encoding/json"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestDramaInboxSegmentListLimit(t *testing.T) {
	cases := []struct{ existing, limit, want int }{
		{0, 99, 99},
		{10, 99, 89},
		{99, 99, 0},
		{120, 99, 0},
		{0, 0, 0},
	}
	for _, tc := range cases {
		if got := dramaInboxSegmentListLimit(tc.existing, tc.limit); got != tc.want {
			t.Fatalf("dramaInboxSegmentListLimit(%d, %d) = %d, want %d", tc.existing, tc.limit, got, tc.want)
		}
	}
}

func TestDramaInboxCapsFailedSegmentsAndReportsTotal(t *testing.T) {
	svc, fake := newDramaTestService(t)
	settings := DramaSettings{ReviewMode: DramaReviewAuto, MediaMode: DramaMediaManual, Concurrency: 16, Models: fakeDramaModels, EpisodeMode: DramaEpisodeModeChapter, ChaptersPerEpisode: 1}
	settings.EpisodeSeconds = 60
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "待处理列表", Start: true, Settings: settings, Chapters: []DramaChapterInput{{Title: "第一章", Text: "周大明在修收音机。"}}})
	if err != nil {
		t.Fatal(err)
	}
	productionRow, err := svc.repo.DramaProduction(summary.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	productionRow.Stage = model.DramaStageProduce
	if err := svc.repo.SaveDramaProductionProgress(productionRow, productionRow.Status, false); err != nil {
		t.Fatal(err)
	}
	episodes, err := svc.repo.DramaEpisodes(summary.Project.ID)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("need an episode: %+v %v", episodes, err)
	}
	now := time.Now()
	if err := svc.repo.CreateDramaCasts([]model.DramaCast{{
		ID: newID(), ProjectID: summary.Project.ID, Kind: "character", Name: "张维民", AliasesJSON: "[]",
		ImageStatus: model.DramaMediaFailed, CreatedAt: now, UpdatedAt: now,
	}}); err != nil {
		t.Fatal(err)
	}
	segments := make([]model.DramaSegment, 0, 120)
	for i := 0; i < 120; i++ {
		segments = append(segments, model.DramaSegment{
			ID: newID(), ProjectID: summary.Project.ID, EpisodeID: episodes[0].ID, SegmentIndex: i,
			VideoStatus: model.DramaMediaFailed, VideoError: "上游失败", CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := fake.db.Create(&segments).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.UpdateDramaEpisodeUser(episodes[0].ID, map[string]any{"warning": "台词出处待核对"}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.DramaSummary("usr-drama", summary.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.InboxCount != 122 || view.InboxFailureCount != 121 || view.Workflow.WarningItems != 1 {
		t.Fatalf("true totals must include every failed item: count=%d failures=%d", view.InboxCount, view.InboxFailureCount)
	}
	if len(view.Inbox) != 99 {
		t.Fatalf("inbox list must cap at 99, got %d", len(view.Inbox))
	}
	casts, segmentsListed := 0, 0
	for _, item := range view.Inbox {
		switch item.Kind {
		case "cast_failed":
			casts++
		case "segment_failed":
			segmentsListed++
		}
	}
	if casts != 1 || segmentsListed != 98 {
		t.Fatalf("keep non-segment items and fill the rest with failed segments: casts=%d segments=%d inbox=%+v", casts, segmentsListed, view.Inbox[:3])
	}
	if view.InboxRetryCounts.Images != 1 || view.InboxRetryCounts.Videos != 120 {
		t.Fatalf("wrong full-project media counts: %+v", view.InboxRetryCounts)
	}
	result, err := svc.RetryFailedDrama("usr-drama", summary.Project.ID, "videos")
	if err != nil || result["segments"] != 120 || result["casts"] != 0 {
		t.Fatalf("video retry must include unlisted segments: %v %v", result, err)
	}
	view, err = svc.DramaSummary("usr-drama", summary.Project.ID)
	if err != nil || view.InboxRetryCounts.Images != 1 || view.InboxRetryCounts.Videos != 0 || view.InboxFailureCount != 1 {
		t.Fatalf("unexpected remaining failures: %+v %v", view.InboxRetryCounts, err)
	}
}

func TestDramaScopedRetryPreservesOtherFailuresAndPaidResults(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	episode := model.DramaEpisode{ID: newID(), ProjectID: project, Number: 42, Error: "剧本错误"}
	cast := model.DramaCast{ID: newID(), ProjectID: project, ImageStatus: model.DramaMediaFailed}
	segment := model.DramaSegment{ID: newID(), EpisodeID: episode.ID, ProjectID: project, PromptStatus: model.DramaMediaFailed, PromptError: "提示词错误", VideoStatus: model.DramaMediaFailed, VideoError: "视频错误", VideoResourceID: "paid-video"}
	for _, row := range []any{&episode, &cast, &segment} {
		if err := fake.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	jobs := map[string]string{}
	for _, kind := range []string{model.DramaJobCastImage, model.DramaJobSegmentVideo, model.DramaJobSegmentPrompt} {
		task := model.Task{ID: newID(), ProjectID: project, UserID: "usr-drama", Status: model.TaskStatusSucceeded, Type: "canvas_text"}
		job := model.DramaJob{ID: newID(), ProjectID: project, Kind: kind, Status: model.DramaJobFailed, TaskID: task.ID, EpisodeID: episode.ID, PayloadJSON: encodeDramaRevision(segment.Revision)}
		if kind == model.DramaJobCastImage {
			job.CastID, job.PayloadJSON, task.Type = cast.ID, encodeDramaRevision(cast.Revision), "canvas_image"
		} else {
			job.ShotID = segment.ID
			if kind == model.DramaJobSegmentVideo {
				task.Type = "canvas_video"
			}
		}
		run := dramaRun{project: &model.Project{ID: project}}
		input, err := json.Marshal(map[string]any{"metadata": run.metadata(&job)})
		if err != nil {
			t.Fatal(err)
		}
		task.InputJSON = string(input)
		for _, row := range []any{&task, &job} {
			if err := fake.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		jobs[kind] = job.ID
	}
	for _, denied := range []struct{ user, scope string }{{"other", "images"}, {"usr-drama", "unknown"}} {
		if _, err := svc.RetryFailedDrama(denied.user, project, denied.scope); err == nil {
			t.Fatalf("unexpected retry for %+v", denied)
		}
	}
	checkJob := func(kind, want string) {
		t.Helper()
		job, err := svc.repo.DramaJob(project, jobs[kind])
		if err != nil || job.Status != want || job.TaskID == "" {
			t.Fatalf("%s job: %+v %v, want %s with original task", kind, job, err, want)
		}
	}
	if err := svc.repo.UpdateDramaProduction(project, map[string]any{"status": model.DramaStatusPaused, "pause_reason": ""}); err != nil {
		t.Fatal(err)
	}
	result, err := svc.RetryFailedDrama("usr-drama", project, "images")
	if err != nil || result["casts"] != 1 || result["segments"] != 0 {
		t.Fatalf("image retry: %v %v", result, err)
	}
	production, err := svc.repo.DramaProduction(project)
	if err != nil || production.Status != model.DramaStatusRunning {
		t.Fatalf("paused image retry: %+v %v", production, err)
	}
	checkJob(model.DramaJobCastImage, model.DramaJobRunning)
	checkJob(model.DramaJobSegmentVideo, model.DramaJobFailed)
	checkJob(model.DramaJobSegmentPrompt, model.DramaJobFailed)
	result, err = svc.RetryFailedDrama("usr-drama", project, "videos")
	if err != nil || result["casts"] != 0 || result["segments"] != 1 {
		t.Fatalf("video retry: %v %v", result, err)
	}
	checkJob(model.DramaJobSegmentVideo, model.DramaJobRunning)
	checkJob(model.DramaJobSegmentPrompt, model.DramaJobFailed)
	current, err := svc.repo.DramaSegments(episode.ID)
	if err != nil || len(current) != 1 || current[0].PromptError != segment.PromptError || current[0].PromptStatus != model.DramaMediaFailed || current[0].VideoStatus != model.DramaMediaRunning || current[0].VideoResourceID != segment.VideoResourceID {
		t.Fatalf("scoped segment update: %+v %v", current, err)
	}
	saved, err := svc.repo.DramaEpisode(project, episode.ID)
	if err != nil || saved.Error != episode.Error || saved.Revision != episode.Revision {
		t.Fatalf("scoped retry changed episode: %+v %v", saved, err)
	}
	if err := svc.repo.UpdateDramaProduction(project, map[string]any{"status": model.DramaStatusPaused}); err != nil {
		t.Fatal(err)
	}
	result, err = svc.RetryFailedDrama("usr-drama", project, "videos")
	if err != nil || result["segments"] != 0 {
		t.Fatalf("repeat video retry: %v %v", result, err)
	}
	production, err = svc.repo.DramaProduction(project)
	if err != nil || production.Status != model.DramaStatusPaused {
		t.Fatalf("empty scoped retry resumed work: %+v %v", production, err)
	}
}
