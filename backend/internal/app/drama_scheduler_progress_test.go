package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaKeyframeOnlyRunsOncePerVideoJob(t *testing.T) {
	for _, outcome := range []string{"rejected", "failed", "empty", "ready"} {
		t.Run(outcome, func(t *testing.T) {
			svc, upstream := newDramaTestService(t)
			summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{
				Name: "起幅", Start: true, SourceFormat: model.DramaSourceStoryboard,
				Settings: DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaAuto, ReviewMode: DramaReviewAuto,
					VideoContinuity: DramaContinuityParallel, Passthrough: true, KeyframeFirst: true},
				Chapters: []DramaChapterInput{{Title: "第一集", Text: "镜号,时长,动作\n01,4,在窗边抬手"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			keyframes := 0
			svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
				if outcome == "rejected" && req.Type == "canvas_image" {
					keyframes++
					return nil, BadAuthRequest("图片参数无效")
				}
				task, err := upstream.submit(user, req, timeline)
				if err != nil || req.Type != "canvas_image" || req.Input["metadata"].(map[string]any)["dramaKeyframe"] != true {
					return task, err
				}
				keyframes++
				switch outcome {
				case "failed":
					task.Status, task.Error, task.ResultJSON = model.TaskStatusFailed, "起幅生成失败", ""
				case "empty":
					task.ResultJSON = `{"images":[]}`
				}
				return task, upstream.db.Save(task).Error
			}
			runDramaTicks(t, svc, summary.Project.ID, 12)
			videos := dramaVideoRequests(upstream)
			if outcome == "rejected" {
				segments, err := svc.repo.DramaSegments(summary.Episodes[0].ID)
				if err != nil || len(segments) != 1 || segments[0].VideoStatus != model.DramaMediaFailed || keyframes != 1 || len(videos) != 0 {
					t.Fatalf("rejected keyframe bypassed admission: %d, %d, %+v, %v", keyframes, len(videos), segments, err)
				}
				return
			}
			if keyframes != 1 || len(videos) != 1 {
				t.Fatalf("expected a single keyframe attempt and a single video, got %d and %d", keyframes, len(videos))
			}
			if (videos[0].Operation == "image_to_video") != (outcome == "ready") {
				t.Fatalf("unexpected video operation after %s keyframe: %s", outcome, videos[0].Operation)
			}
			segments, err := svc.repo.DramaSegments(summary.Episodes[0].ID)
			if err != nil || len(segments) != 1 || !dramaSegmentVideoDone(segments[0]) {
				t.Fatalf("video did not finish: %+v, %v", segments, err)
			}
		})
	}
}

func startDramaWindow(t *testing.T, svc *Service, strict bool) DramaSummary {
	t.Helper()
	chapters := make([]DramaChapterInput, dramaEpisodeWindow+1)
	for i := range chapters {
		chapters[i] = DramaChapterInput{Title: fmt.Sprintf("第%d集", i+1), Text: "镜号,时长,动作\n01,4,在窗边抬手"}
	}
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{
		Name: "长篇", Start: true, SourceFormat: model.DramaSourceStoryboard,
		Settings: DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaAuto, ReviewMode: DramaReviewAuto,
			VideoContinuity: DramaContinuityParallel, Passthrough: true, StrictCastReferences: strict},
		Chapters: chapters,
	})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, summary.Project.ID, 1)
	last := summary.Episodes[dramaEpisodeWindow].ID
	episode, err := svc.repo.DramaEpisode(summary.Project.ID, last)
	if err != nil || episode.Stage != model.DramaEpisodeQueued {
		t.Fatalf("initial window exceeded: %+v, %v", episode, err)
	}
	return summary
}

func TestDramaEpisodeWindowDoesNotBlockOnManualIntervention(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := startDramaWindow(t, svc, false)
	for i, e := range summary.Episodes[:dramaEpisodeWindow] {
		var err error
		switch i % 4 {
		case 0:
			err = upstream.db.Model(&model.DramaEpisode{}).Where("id = ?", e.ID).
				Updates(map[string]any{"stage": model.DramaEpisodeScript, "error": "分镜待修正"}).Error
		default:
			status := []string{"", model.DramaMediaFailed, model.DramaPromptReview, model.DramaPromptConflict}[i%4]
			err = upstream.db.Model(&model.DramaSegment{}).Where("episode_id = ?", e.ID).Update("prompt_status", status).Error
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	runDramaTicks(t, svc, summary.Project.ID, 8)
	episode, err := svc.repo.DramaEpisode(summary.Project.ID, summary.Episodes[dramaEpisodeWindow].ID)
	if err != nil || episode.Stage != model.DramaEpisodeRender || upstream.byKind["video"] != 1 {
		t.Fatalf("last episode should finish independently: %+v, %v, tasks %v", episode, err, upstream.byKind)
	}
}

func TestDramaStrictCastFailureReleasesWindowButKeepsVideoHeld(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := startDramaWindow(t, svc, true)
	projectID := summary.Project.ID
	actor := createDramaMaterial(t, svc, projectID, "character", "林晚")
	if err := svc.repo.UpdateDramaCastFields(actor.ID, map[string]any{"image_status": model.DramaMediaFailed}); err != nil {
		t.Fatal(err)
	}
	// 前十二集已有分镜，第十三集尚未开始，不引用这个角色。
	if err := upstream.db.Model(&model.DramaShot{}).Where("project_id = ?", projectID).
		Update("cast_ids_json", encodeStringList([]string{actor.ID})).Error; err != nil {
		t.Fatal(err)
	}
	if err := upstream.db.Model(&model.DramaEpisode{}).Where("project_id = ? AND number <= ?", projectID, dramaEpisodeWindow).
		Update("stage", model.DramaEpisodeVideo).Error; err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, projectID, 8)
	last, err := svc.repo.DramaEpisode(projectID, summary.Episodes[dramaEpisodeWindow].ID)
	if err != nil || last.Stage != model.DramaEpisodeRender || upstream.byKind["video"] != 1 || upstream.byKind["image"] != 0 {
		t.Fatalf("only the independent episode should run: %+v, %v, tasks %v", last, err, upstream.byKind)
	}
}

func TestDramaPausedSelectionExplainsUnstartedReference(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,在窗边抬手", DramaMediaManual)
	projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
	runDramaTicks(t, svc, projectID, 3)
	actor := createDramaMaterial(t, svc, projectID, "character", "林晚")
	if err := upstream.db.Model(&model.DramaShot{}).Where("episode_id = ?", episodeID).
		Update("cast_ids_json", encodeStringList([]string{actor.ID})).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RegenerateDramaCast("usr-drama", projectID, actor.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetDramaRunning("usr-drama", projectID, false); err != nil {
		t.Fatal(err)
	}
	req := GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}
	if _, err := svc.GenerateDramaSegments("usr-drama", projectID, episodeID, req); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, projectID, 3)
	detail, err := svc.DramaEpisodeDetail("usr-drama", projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	wait := detail.Segments[0].VideoWait
	if !strings.Contains(wait, actor.Name) || !strings.Contains(wait, "继续制作") || len(upstream.requests) != 0 {
		t.Fatalf("expected paused reference dependency without new charges: wait %q, tasks %v", wait, upstream.byKind)
	}
}

func TestDramaManualDraftDoesNotBecomeAnUnresolvableWait(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,在窗边抬手", DramaMediaManual)
	projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
	runDramaTicks(t, svc, projectID, 3)
	if _, err := svc.ReleaseDramaMedia("usr-drama", projectID, ReleaseDramaMediaRequest{Target: "all"}); err != nil {
		t.Fatal(err)
	}
	manual := createDramaMaterial(t, svc, projectID, "character", "手动角色")
	if err := upstream.db.Model(&model.DramaShot{}).Where("episode_id = ?", episodeID).Update("cast_ids_json", encodeStringList([]string{manual.ID})).Error; err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, projectID, 8)
	current, err := svc.repo.DramaCast(projectID, manual.ID)
	if err != nil || current.ImageStatus != model.DramaMediaDraft || upstream.byKind["image"] != 0 || upstream.byKind["video"] != 1 {
		t.Fatalf("unrequested draft must stay untouched without blocking video: %+v, %v, tasks %v", current, err, upstream.byKind)
	}
}

func TestDramaManualOnlySelectedCanFinishWithoutReleasingEpisode(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,在窗边抬手\n02,4,推开窗户", DramaMediaManual)
	projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
	runDramaTicks(t, svc, projectID, 3)
	for index, stage := range []string{model.DramaEpisodeReview, model.DramaEpisodeRender} {
		req := GenerateDramaSegmentsRequest{Segments: []int{index}, OnlySelected: true}
		if _, err := svc.GenerateDramaSegments("usr-drama", projectID, episodeID, req); err != nil {
			t.Fatal(err)
		}
		runDramaTicks(t, svc, projectID, 6)
		current, err := svc.DramaSummary("usr-drama", projectID)
		if err != nil {
			t.Fatal(err)
		}
		episode := current.Episodes[0]
		if episode.Stage != stage || episode.MediaReleased || episode.AwaitingMedia != (index == 0) || upstream.byKind["video"] != index+1 {
			t.Fatalf("selected segment %d: episode %+v, tasks %v", index, episode, upstream.byKind)
		}
	}
}

func TestDramaSceneContinuityCanStartNewSceneAfterFailure(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	projectID := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	settings := parseDramaSettings(mustDramaProduction(t, svc, projectID).SettingsJSON)
	settings.VideoContinuity = DramaContinuityScene
	if err := svc.repo.UpdateDramaProduction(projectID, map[string]any{"settings_json": encodeDramaSettings(settings)}); err != nil {
		t.Fatal(err)
	}
	svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := upstream.submit(user, req, timeline)
		if err != nil || req.Type != "canvas_video" || upstream.byKind["video"] != 1 {
			return task, err
		}
		task.Status, task.ResultJSON, task.Error = model.TaskStatusFailed, "", "首段生成失败"
		return task, upstream.db.Save(task).Error
	}
	runDramaTicks(t, svc, projectID, 24)
	if upstream.byKind["video"] != 4 {
		t.Fatalf("a failed previous scene blocked independent video: %v", upstream.byKind)
	}
	episodes, err := svc.repo.DramaEpisodes(projectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range episodes {
		segments, err := svc.repo.DramaSegments(e.ID)
		if err != nil || len(segments) != 2 || !dramaSegmentVideoDone(segments[1]) {
			t.Fatalf("new scene did not finish: %+v, %v", segments, err)
		}
	}
}

func TestDramaDeferredQCUsesTheSameSingleRetryAsSynchronousQC(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,在窗边抬手", DramaMediaAuto)
	var background func()
	svc.dramaBackgroundRunner = func(fn func()) bool {
		background = fn
		return true
	}
	original := svc.dramaTailFrameHook
	svc.dramaTailFrameHook = func(string, string, int64) (string, error) {
		return "", &dramaVideoQCIssue{message: "时长不足"}
	}
	runDramaTicks(t, svc, summary.Project.ID, 8)
	if background == nil || upstream.byKind["video"] != 1 {
		t.Fatalf("video never reached deferred QC: %v", upstream.byKind)
	}
	background()
	svc.dramaTailFrameHook = original
	svc.dramaBackgroundRunner = func(fn func()) bool { fn(); return true }
	runDramaTicks(t, svc, summary.Project.ID, 8)
	jobs, err := svc.repo.DramaJobsByStatus(summary.Project.ID, model.DramaJobSucceeded)
	if err != nil || len(jobs) != 1 || upstream.byKind["video"] != 2 {
		t.Fatalf("expected a single QC retry and the same completed job, got %+v, %v, %v", jobs, upstream.byKind, err)
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(jobs[0].PayloadJSON), &payload); err != nil || payload.QCRetries != 1 {
		t.Fatalf("QC retry did not persist: %+v, %v", payload, err)
	}
}
