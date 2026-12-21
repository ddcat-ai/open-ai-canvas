package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaMediaResultsRequireOwnedReadyResources(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	run := dramaRun{s: svc, project: &project}
	for _, kind := range []string{"image", "video"} {
		job := model.DramaJob{ID: newID(), ProjectID: project.ID, PayloadJSON: encodeDramaRevision(1)}
		ownerID, historyKind, mime := newID(), "video", "video/mp4"
		var row any
		if kind == "image" {
			job.Kind, job.CastID = model.DramaJobCastImage, ownerID
			historyKind, mime = "cast", "image/png"
			row = &model.DramaCast{ID: ownerID, ProjectID: project.ID, Revision: 2, Kind: "character", ImageStatus: model.DramaMediaQueued}
		} else {
			job.Kind, job.ShotID = model.DramaJobSegmentVideo, ownerID
			row = &model.DramaSegment{ID: ownerID, ProjectID: project.ID, EpisodeID: newID(), Revision: 2, VideoStatus: model.DramaMediaQueued}
		}
		if err := fake.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
		var issue *dramaResultIssue
		if err := run.applyJob(&job, &model.Task{ID: newID(), ResultJSON: "{"}); !errors.As(err, &issue) || !strings.Contains(issue.message, "格式错误") {
			t.Fatalf("malformed %s result lost its cause: %v", kind, err)
		}
		apply := func(id string) error {
			task := model.Task{ID: newID(), Type: "canvas_" + kind, ResultJSON: `{"resourceId":"` + id + `"}`}
			return run.applyJob(&job, &task)
		}
		pending := fake.resource(project.UserID, kind, mime)
		if err := fake.db.Model(&model.Resource{}).Where("id = ?", pending).Update("status", "pending").Error; err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"", "missing", pending, fake.resource("other", kind, mime), fake.resource(project.UserID, "audio", "audio/mpeg")} {
			if err := apply(id); !errors.As(err, &issue) {
				t.Fatalf("%s invalid resource %q: %v", kind, id, err)
			}
		}
		late := fake.resource(project.UserID, kind, mime)
		if err := apply(late); err != nil {
			t.Fatal(err)
		}
		if kind == "image" {
			cast, err := svc.repo.DramaCast(project.ID, ownerID)
			if err != nil || cast.ImageResourceID != "" || cast.ImageStatus != model.DramaMediaQueued {
				t.Fatalf("late image replaced a new request: %+v, %v", cast, err)
			}
			job.AutoRetry = 1
			if task, skip, err := run.submitCastImage(&job); err != nil || !skip || task != nil || fake.byKind["image"] != 0 {
				t.Fatalf("retried a superseded image request: %+v, %v, %v", task, skip, err)
			}
		} else {
			segment, err := svc.repo.DramaSegment(project.ID, ownerID)
			if err != nil || segment.VideoResourceID != "" || segment.VideoStatus != model.DramaMediaQueued {
				t.Fatalf("late video replaced a new request: %+v, %v", segment, err)
			}
		}
		if err := fake.db.Delete(row).Error; err != nil {
			t.Fatal(err)
		}
		if err := apply(fake.resource(project.UserID, kind, mime)); err != nil {
			t.Fatal(err)
		}
		history, err := svc.repo.DramaTakes(project.ID, ownerID, historyKind, 10)
		if err != nil || len(history) != 1 || history[0].ResourceID != late {
			t.Fatalf("%s should retain only the valid late version: %+v, %v", kind, history, err)
		}
	}
}

func TestDramaFailedMediaTaskWithResourceIsAppliedWithoutRegeneration(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	cast := model.DramaCast{ID: newID(), ProjectID: project.ID, Revision: 1, Kind: "character", ImageStatus: model.DramaMediaFailed}
	if err := fake.db.Create(&cast).Error; err != nil {
		t.Fatal(err)
	}
	resourceID := fake.resource("usr-drama", "image", "image/png")
	task := model.Task{
		ID:         newID(),
		UserID:     project.UserID,
		ProjectID:  project.ID,
		Type:       "canvas_image",
		Status:     model.TaskStatusFailed,
		ResultJSON: `{"images":[{"resourceId":"` + resourceID + `"}]}`,
		Error:      "保存阶段失败",
	}
	job := model.DramaJob{
		ID:          newID(),
		ProjectID:   project.ID,
		Kind:        model.DramaJobCastImage,
		CastID:      cast.ID,
		TaskID:      task.ID,
		Status:      model.DramaJobFailed,
		PayloadJSON: encodeDramaRevision(1),
	}
	inputJSON, err := json.Marshal(map[string]any{"metadata": map[string]any{"source": "drama_production", "domainProjectId": project.ID, "dramaJobId": job.ID}})
	if err != nil {
		t.Fatal(err)
	}
	task.InputJSON = string(inputJSON)
	if err := fake.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := fake.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	result, err := svc.RetryFailedDrama(project.UserID, project.ID, "images")
	if err != nil || result["casts"] != 1 || len(fake.requests) != 0 {
		t.Fatalf("manual retry regenerated or skipped the saved result: result=%v err=%v requests=%d", result, err, len(fake.requests))
	}
	currentJob, err := svc.repo.DramaJob(project.ID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := dramaRun{s: svc, project: &project, production: &model.DramaProduction{ProjectID: project.ID}}
	job = *currentJob
	if err := run.syncRunningJob(&job); err != nil {
		t.Fatal(err)
	}
	current, err := svc.repo.DramaCast(project.ID, cast.ID)
	if err != nil || current.ImageResourceID != resourceID || current.ImageStatus != model.DramaMediaReady {
		t.Fatalf("failed task result was not applied: %+v, %v", current, err)
	}
	if job.Status != model.DramaJobSucceeded || len(fake.requests) != 0 {
		t.Fatalf("paid result was regenerated or job stayed failed: status=%s requests=%d", job.Status, len(fake.requests))
	}
}

func TestDramaCastVoiceEditPreservesInFlightImage(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	cast := model.DramaCast{ID: newID(), ProjectID: project, Revision: 1, Kind: "character", ImageStatus: model.DramaMediaRunning}
	if err := fake.db.Create(&cast).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.UpdateDramaCastFields(cast.ID, map[string]any{"voice_instructions": "轻声"}); err != nil {
		t.Fatal(err)
	}
	current, err := svc.repo.DramaCast(project, cast.ID)
	if err != nil || current.Revision != cast.Revision || current.ImageStatus != model.DramaMediaRunning {
		t.Fatalf("voice change invalidated image: %+v, %v", current, err)
	}
	if err := svc.repo.UpdateDramaCastFields(cast.ID, map[string]any{"appearance": "灰衣"}); err != nil {
		t.Fatal(err)
	}
	current, err = svc.repo.DramaCast(project, cast.ID)
	if err != nil || current.Revision == cast.Revision || current.ImageStatus != model.DramaMediaStale {
		t.Fatalf("appearance change left image running: %+v, %v", current, err)
	}
}

func TestDramaRegeneratedVideoAfterEarlierShotDeletion(t *testing.T) {
	for _, tc := range []struct {
		name, mode, change string
		adopt              bool
	}{
		{"parallel delete before regeneration", DramaContinuityParallel, "delete-before", true},
		{"parallel delete during generation", DramaContinuityParallel, "delete-during", true},
		{"parallel regenerate earlier segment", DramaContinuityParallel, "regenerate-earlier", true},
		{"parallel edit own segment", DramaContinuityParallel, "edit-own", false},
		{"tail frame delete before regeneration", DramaContinuityTailFrame, "delete-before", true},
		{"tail frame delete during generation", DramaContinuityTailFrame, "delete-during", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, fake := newDramaTestService(t)
			summary := createTestDrama(t, svc, DramaReviewAuto)
			project := summary.Project.ID
			settings := summary.Production.Settings
			settings.VideoContinuity = tc.mode
			settingsJSON, err := json.Marshal(settings)
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.repo.UpdateDramaProduction(project, map[string]any{"settings_json": string(settingsJSON)}); err != nil {
				t.Fatal(err)
			}
			episode := model.DramaEpisode{ID: "episode", ProjectID: project, Number: 1, Stage: model.DramaEpisodeVideo, Revision: 1}
			if err := fake.db.Create(&episode).Error; err != nil {
				t.Fatal(err)
			}
			shots := []model.DramaShot{
				{ID: "delete-me", ProjectID: project, EpisodeID: episode.ID, Position: 0, SegmentIndex: 0, DurationMs: 1000},
				{ID: "keep-earlier", ProjectID: project, EpisodeID: episode.ID, Position: 1, SegmentIndex: 0, DurationMs: 1000},
				{ID: "target-shot", ProjectID: project, EpisodeID: episode.ID, Position: 2, SegmentIndex: 1, DurationMs: 5000},
			}
			if err := fake.db.Create(&shots).Error; err != nil {
				t.Fatal(err)
			}
			segments := []model.DramaSegment{
				{ID: "earlier", ProjectID: project, EpisodeID: episode.ID, SegmentIndex: 0, Revision: 1, PromptStatus: model.DramaMediaReady, VideoStatus: model.DramaMediaReady, VideoResourceID: "old-earlier", VideoPrompt: "earlier prompt"},
				{ID: "target", ProjectID: project, EpisodeID: episode.ID, SegmentIndex: 1, Revision: 1, PromptStatus: model.DramaMediaReady, VideoStatus: model.DramaMediaReady, VideoResourceID: "old-target", VideoPrompt: "target prompt"},
			}
			if err := fake.db.Create(&segments).Error; err != nil {
				t.Fatal(err)
			}
			if tc.change == "delete-before" {
				if err := svc.DeleteDramaShot("usr-drama", project, shots[0].ID); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := svc.repo.RequestDramaSegmentWork(project, episode.ID, []int{1}, model.DramaJobSegmentVideo, nil); err != nil {
				t.Fatal(err)
			}
			target, err := svc.repo.DramaSegment(project, "target")
			if err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(dramaRevisionPayload{Revision: target.Revision, Seconds: 5})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.repo.UpdateDramaSegmentFields(target.ID, map[string]any{"video_status": model.DramaMediaRunning}); err != nil {
				t.Fatal(err)
			}
			queued := []model.DramaJob{
				{ID: "target-queued", ProjectID: project, EpisodeID: episode.ID, ShotID: target.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued},
				{ID: "earlier-queued", ProjectID: project, EpisodeID: episode.ID, ShotID: "earlier", Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued},
				{ID: "render-queued", ProjectID: project, EpisodeID: episode.ID, Kind: model.DramaJobRender, Status: model.DramaJobQueued},
			}
			if err := fake.db.Create(&queued).Error; err != nil {
				t.Fatal(err)
			}
			switch tc.change {
			case "delete-during":
				if err := svc.DeleteDramaShot("usr-drama", project, shots[0].ID); err != nil {
					t.Fatal(err)
				}
			case "regenerate-earlier":
				if _, err := svc.repo.RequestDramaSegmentWork(project, episode.ID, []int{0}, model.DramaJobSegmentVideo, nil); err != nil {
					t.Fatal(err)
				}
			case "edit-own":
				action := "new action after submission"
				if _, err := svc.UpdateDramaShot("usr-drama", project, shots[2].ID, UpdateDramaShotRequest{Action: &action}); err != nil {
					t.Fatal(err)
				}
			}
			current, err := svc.repo.DramaSegment(project, target.ID)
			if err != nil {
				t.Fatal(err)
			}
			if (current.Revision == target.Revision) != tc.adopt {
				t.Fatalf("target revision=%d submitted=%d, adopt=%v", current.Revision, target.Revision, tc.adopt)
			}
			if tc.change == "delete-before" || tc.change == "delete-during" {
				shot, err := svc.repo.DramaShot(project, shots[2].ID)
				if err != nil || shot.Position != 1 || shot.SegmentIndex != 1 {
					t.Fatalf("renumbered shot lost segment identity: %+v %v", shot, err)
				}
			}
			if tc.change == "delete-during" || tc.change == "regenerate-earlier" {
				for _, queuedJob := range queued {
					job, err := svc.repo.DramaJob(project, queuedJob.ID)
					if err != nil {
						t.Fatal(err)
					}
					want := model.DramaJobCanceled
					if tc.mode == DramaContinuityParallel && queuedJob.ID == "target-queued" {
						want = model.DramaJobQueued
					}
					if job.Status != want {
						t.Fatalf("job %s status=%s want=%s", job.ID, job.Status, want)
					}
				}
			}
			resource := fake.resource("usr-drama", "video", "video/mp4")
			task := &model.Task{ID: "regenerated-video", Prompt: "new target video", ResultJSON: `{"mode":"video","video":{"resourceId":"` + resource + `"}}`}
			run := &dramaRun{s: svc, project: &summary.Project}
			if err := run.applySegmentVideo(&model.DramaJob{ShotID: target.ID, PayloadJSON: string(payload)}, task); err != nil {
				t.Fatal(err)
			}
			current, err = svc.repo.DramaSegment(project, target.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.adopt {
				if current.VideoResourceID != resource || current.VideoStatus != model.DramaMediaReady || current.TailFrameResourceID == "" || current.VideoSeconds != 5 {
					t.Fatalf("new video not attached: %+v", current)
				}
			} else if current.VideoResourceID != "old-target" {
				t.Fatal("stale result overwrote newer intent")
			}
			takes, err := svc.repo.DramaTakes(project, target.ID, "video", 10)
			if err != nil || len(takes) != 1 || takes[0].ResourceID != resource {
				t.Fatalf("paid result not preserved: %+v %v", takes, err)
			}
		})
	}
}

func TestDramaPaidVideoResultRemainsVisibleAfterRevisionChange(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary := createTestDrama(t, svc, DramaReviewAuto)
	projectID := summary.Project.ID
	runDramaTicks(t, svc, projectID, 20)
	summary, err := svc.DramaSummary("usr-drama", projectID)
	if err != nil || len(summary.Episodes) == 0 {
		t.Fatalf("load generated episode: %+v %v", summary.Episodes, err)
	}
	episodeID := summary.Episodes[0].ID
	segments, err := svc.repo.DramaSegments(episodeID)
	if err != nil || len(segments) == 0 {
		t.Fatalf("load segments: %+v %v", segments, err)
	}
	segment := segments[0]
	submittedRevision := segment.Revision
	if err := svc.repo.UpdateDramaSegmentFields(segment.ID, map[string]any{
		"revision":                  submittedRevision + 1,
		"video_status":              model.DramaMediaStale,
		"video_resource_id":         "",
		"video_content_duration_ms": 0,
		"tail_frame_resource_id":    "",
	}); err != nil {
		t.Fatal(err)
	}
	resourceID := fake.resource("usr-drama", "video", "video/mp4")
	payload, err := json.Marshal(dramaRevisionPayload{Revision: submittedRevision, Seconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ID: "paid-stale-video", Prompt: "paid video", ResultJSON: `{"mode":"video","video":{"resourceId":"` + resourceID + `"}}`}
	run := &dramaRun{s: svc, project: &summary.Project}
	if err := run.applySegmentVideo(&model.DramaJob{ShotID: segment.ID, PayloadJSON: string(payload)}, task); err != nil {
		t.Fatal(err)
	}
	current, err := svc.repo.DramaSegment(projectID, segment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.VideoResourceID != resourceID || current.VideoStatus != model.DramaMediaStale {
		t.Fatalf("paid result must remain visible as a stale video: %+v", current)
	}
	takes, err := svc.repo.DramaTakes(projectID, segment.ID, "video", 10)
	if err != nil || len(takes) == 0 || takes[0].ResourceID != resourceID {
		t.Fatalf("paid stale result was not retained: %+v %v", takes, err)
	}
}
