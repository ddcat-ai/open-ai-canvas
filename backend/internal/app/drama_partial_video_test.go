package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaSelectedVideoRetryRestoresPaidResultsWithoutReleasingEpisode(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual).Project
	runDramaTicks(t, svc, project.ID, 15)
	episodes, err := svc.repo.DramaEpisodes(project.ID)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("episodes: %v", err)
	}
	episode := episodes[0]
	rows, err := svc.repo.DramaSegments(episode.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("segments: %v", err)
	}
	if _, err := svc.SetDramaRunning(project.UserID, project.ID, false); err != nil {
		t.Fatal(err)
	}
	run := dramaRun{project: &project}
	paid := rows[0]
	job := model.DramaJob{ID: newID(), ProjectID: project.ID, EpisodeID: episode.ID, Kind: model.DramaJobSegmentVideo, ShotID: paid.ID, Status: model.DramaJobFailed, TaskID: newID(), PayloadJSON: encodeDramaRevision(paid.Revision)}
	input, err := json.Marshal(map[string]any{"metadata": run.metadata(&job)})
	if err != nil {
		t.Fatal(err)
	}
	resource := fake.resource(project.UserID, "video", "video/mp4")
	task := model.Task{ID: job.TaskID, UserID: project.UserID, ProjectID: project.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded, InputJSON: string(input), ResultJSON: `{"resourceId":"` + resource + `"}`}
	for _, item := range []any{&job, &task} {
		if err := fake.db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range rows {
		if err := svc.repo.UpdateDramaSegmentFields(row.ID, map[string]any{"video_status": model.DramaMediaFailed, "prompt_status": model.DramaPromptReview}); err != nil {
			t.Fatal(err)
		}
	}
	request := GenerateDramaSegmentsRequest{Segments: []int{0, 1}, RetryFailed: true, OnlySelected: true}
	generate := func() (map[string]any, error) {
		return svc.GenerateDramaSegments(project.UserID, project.ID, episode.ID, request)
	}
	if _, err := generate(); err == nil {
		t.Fatal("unconfirmed prompt allowed fresh generation")
	}
	if stored, err := svc.repo.DramaJob(project.ID, job.ID); err != nil || stored.Status != model.DramaJobFailed {
		t.Fatalf("partial recovery committed despite invalid selection: %+v, %v", stored, err)
	}
	request.Segments = []int{0}
	request.OnlySelected = false
	if _, err := generate(); err == nil {
		t.Fatal("retry released entire episode")
	}
	request.OnlySelected, request.VideoModel = true, &fakeDramaModels.Video
	if _, err := generate(); err == nil {
		t.Fatal("retry silently changed the original model")
	}
	request.VideoModel = nil
	before := len(fake.requests)
	if result, err := generate(); err != nil || result["queued"] != 1 {
		t.Fatalf("paid recovery: %+v, %v", result, err)
	}
	var conflict *AppError
	if _, err := generate(); !errors.As(err, &conflict) || conflict.Status != 409 {
		t.Fatalf("repeated click should conflict, got %v", err)
	}
	runDramaTicks(t, svc, project.ID, 3)
	current, err := svc.repo.DramaSegments(episode.ID)
	if err != nil || current[0].VideoResourceID != resource || current[0].VideoStatus != model.DramaMediaReady || current[0].Revision != paid.Revision || current[1].VideoStatus != model.DramaMediaFailed {
		t.Fatalf("recovery changed another segment or lost the paid output: %+v, %v", current, err)
	}
	saved, err := svc.repo.DramaEpisode(project.ID, episode.ID)
	if err != nil || saved.MediaReleased || mustDramaProduction(t, svc, project.ID).Status != model.DramaStatusPaused || len(fake.requests) != before {
		t.Fatalf("retry changed production or submitted a new task: %+v, %v", saved, err)
	}
	if err := svc.repo.UpdateDramaSegmentFields(rows[1].ID, map[string]any{"prompt_status": model.DramaMediaReady}); err != nil {
		t.Fatal(err)
	}
	request.Segments = []int{1}
	if result, err := generate(); err != nil || result["queued"] != 1 {
		t.Fatalf("retry without saved result: %+v, %v", result, err)
	}
	jobs, err := svc.repo.DramaJobsByStatus(project.ID, model.DramaJobQueued)
	if err != nil || len(jobs) != 1 || jobs[0].ShotID != rows[1].ID || !jobs[0].RunWhilePaused {
		t.Fatalf("expected one scoped new job: %+v, %v", jobs, err)
	}
}

func TestDramaMixedRetryRollsBackInvalidatedRecovery(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,打开房门\n02,4,走进房间", DramaMediaAuto)
	project, episodeID := summary.Project, summary.Episodes[0].ID
	svc.dramaTailFrameHook = func(string, string, int64) (string, error) { return "", errors.New("尾帧读取失败") }
	runDramaTicks(t, svc, project.ID, 8)
	rows, err := svc.repo.DramaSegments(episodeID)
	if err != nil || len(rows) != 2 || rows[0].VideoResourceID == "" || rows[1].VideoResourceID == "" {
		t.Fatalf("initial videos: %+v, %v", rows, err)
	}
	// 前段保留旧片，但最近一次作业未提交成功。后段有原任务可恢复。
	if err := fake.db.Model(&model.DramaJob{}).Where("shot_id = ? AND kind = ?", rows[0].ID, model.DramaJobSegmentVideo).Update("task_id", "").Error; err != nil {
		t.Fatal(err)
	}
	req := GenerateDramaSegmentsRequest{Segments: []int{0, 1}, OnlySelected: true, RetryFailed: true}
	settings := parseDramaSettings(mustDramaProduction(t, svc, project.ID).SettingsJSON)
	for _, mode := range []string{DramaContinuityScene, DramaContinuityParallel} {
		settings.VideoContinuity = mode
		if err := svc.repo.UpdateDramaProduction(project.ID, map[string]any{"settings_json": encodeDramaSettings(settings)}); err != nil {
			t.Fatal(err)
		}
		result, requestErr := svc.GenerateDramaSegments(project.UserID, project.ID, episodeID, req)
		current, err := svc.repo.DramaSegments(episodeID)
		if err != nil || len(current) != 2 || current[1].Revision != rows[1].Revision {
			t.Fatalf("lost paid version: %+v, %v", current, err)
		}
		if mode == DramaContinuityParallel {
			if requestErr != nil || result["queued"] != 2 || current[0].VideoStatus != model.DramaMediaQueued || current[1].VideoStatus != model.DramaMediaRunning {
				t.Fatalf("independent retry: %+v, %v, %+v", result, requestErr, current)
			}
		} else {
			var conflict *AppError
			if !errors.As(requestErr, &conflict) || conflict.Status != 409 || current[0].VideoStatus != model.DramaMediaFailed || current[1].VideoStatus != model.DramaMediaFailed {
				t.Fatalf("linked retry must roll back: %v, %+v", requestErr, current)
			}
		}
	}
}

func TestDramaSegmentSelectionCoversFullEpisode(t *testing.T) {
	indexes := make([]int, production.MaxScriptShots)
	for index := range indexes {
		indexes[index] = index
	}
	selected, err := (GenerateDramaSegmentsRequest{Segments: indexes, OnlySelected: true}).segmentIndexes()
	if err != nil || len(selected) != len(indexes) {
		t.Fatalf("full episode selection = %d segments, %v", len(selected), err)
	}
}

func TestDramaReadySegmentsCanGenerateWhenAnotherPromptFails(t *testing.T) {
	const userID = "usr-drama"
	for _, testCase := range []struct{ review, media string }{{DramaReviewAuto, DramaMediaAuto}, {DramaReviewEvery, DramaMediaManual}} {
		t.Run(testCase.review, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			projectID := createTestDramaWithMedia(t, service, testCase.review, testCase.media).Project.ID
			promptCount := map[string]int{}
			service.dramaTaskHook = func(userID string, request CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
				task, err := upstream.submit(userID, request, timeline)
				config, ok := request.Input["config"].(map[string]any)
				if err != nil || request.Type != "canvas_text" || !ok || !strings.Contains(stringValue(config["systemPrompt"]), "整段视频提示词") {
					return task, err
				}
				episodeID := stringValue(request.Input["metadata"].(map[string]any)["episodeId"])
				promptCount[episodeID]++
				if promptCount[episodeID] == 2 {
					task.Status, task.Error = model.TaskStatusFailed, "上游撰写失败"
					return task, upstream.db.Save(task).Error
				}
				return task, nil
			}
			runDramaTicks(t, service, projectID, 24)
			summary, err := service.DramaSummary(userID, projectID)
			if err != nil || len(summary.Episodes) != 2 {
				t.Fatalf("load episode summaries: %+v, %v", summary.Episodes, err)
			}
			episode := summary.Episodes[0]
			if testCase.media == DramaMediaManual {
				if upstream.byKind["video"] != 0 || !episode.AwaitingMedia {
					t.Fatalf("manual mode should offer video for ready prompts after confirmation: %+v, %v", episode, upstream.byKind)
				}
				if _, err := service.ApproveDramaEpisode(userID, projectID, episode.ID, ApproveDramaEpisodeRequest{}); err == nil {
					t.Fatal("an episode with a failed prompt accepted whole-episode review")
				}
				if _, err := service.GenerateDramaSegments(userID, projectID, episode.ID, GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, service, projectID, 12)
				updated, err := service.DramaSummary(userID, projectID)
				if err != nil || updated.Episodes[0].MediaReleased || updated.Episodes[0].Approved || updated.Episodes[0].AwaitingMedia || upstream.byKind["video"] != 1 {
					t.Fatalf("selected generation must leave other segments held: %+v, %v, %v", updated.Episodes, upstream.byKind, err)
				}
				if refs := dramaVideoRequests(upstream)[0].Input["referenceImages"].([]any); len(refs) == 0 {
					t.Fatal("selected segment did not generate its referenced images")
				}
			} else if upstream.byKind["video"] != 2 {
				t.Fatalf("auto mode must start the ready first segment in each episode: %v", upstream.byKind)
			}
			segments, err := service.repo.DramaSegments(episode.ID)
			if err != nil || len(segments) != 2 || !dramaSegmentVideoDone(segments[0]) || segments[1].PromptStatus != model.DramaMediaFailed || segments[1].VideoResourceID != "" {
				t.Fatalf("expected only first video and untouched prompt failure: %+v, %v", segments, err)
			}
		})
	}
}
