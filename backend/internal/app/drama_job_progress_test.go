package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestDramaFailedTaskDoesNotWaitTwiceForBilling(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	for _, tc := range []struct {
		name, kind  string
		orderStatus model.BillingStatus
		want        string
	}{
		{"reserved", model.DramaJobScript, model.BillingStatusReserved, model.DramaJobFailed},
		{"running", model.DramaJobSegmentVideo, model.BillingStatusRunning, model.DramaJobFailed},
		{"missing", model.DramaJobScript, "", model.DramaJobFailed},
		{"refunded", model.DramaJobScript, model.BillingStatusRefunded, model.DramaJobQueued},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := dramaRun{s: svc, project: &project, production: mustDramaProduction(t, svc, project.ID), settings: DramaSettings{MediaRetries: 1}}
			old := time.Now().Add(-dramaBillingSettleGrace - time.Minute)
			task := model.Task{ID: newID(), UserID: project.UserID, ProjectID: project.ID, Type: "canvas_text", BillingOrderID: newID(), Status: model.TaskStatusFailed, Error: "HTTP 503", CompletedAt: &old}
			job := model.DramaJob{ID: newID(), ProjectID: project.ID, EpisodeID: newID(), Kind: tc.kind, Status: model.DramaJobRunning, TaskID: task.ID, PayloadJSON: encodeDramaRevision(1)}
			if tc.kind == model.DramaJobSegmentVideo {
				task.Type, job.ShotID = "canvas_video", newID()
			}
			if tc.orderStatus != "" {
				order := model.BillingOrder{ID: task.BillingOrderID, TaskID: task.ID, UserID: project.UserID, IdempotencyKey: task.ID, Status: tc.orderStatus, AmountMicrocredits: 100}
				if err := fake.db.Create(&order).Error; err != nil {
					t.Fatal(err)
				}
			}
			call := model.ApiCallLog{ID: newID(), TaskID: task.ID, Status: model.ApiCallStatusFailed, StatusCode: 503, ErrorCode: "service_unavailable"}
			for _, row := range []any{&task, &job, &call} {
				if err := fake.db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := run.syncRunningJob(&job); err != nil {
				t.Fatalf("terminal task still blocking the worker: %v", err)
			}
			saved, err := svc.repo.DramaJob(project.ID, job.ID)
			if err != nil || saved.Status != tc.want || !dramaAttemptRecorded(saved, task.ID) || len(fake.requests) != 0 {
				t.Fatalf("job after settlement: %+v, %v", saved, err)
			}
		})
	}
}

func TestDramaCastContinuationRequiresCurrentJobAndSlot(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	cast := model.DramaCast{ID: newID(), ProjectID: project.ID, ImageStatus: model.DramaMediaRunning, Revision: 3}
	job := model.DramaJob{ID: newID(), ProjectID: project.ID, Kind: model.DramaJobCastImage, CastID: cast.ID, TaskID: newID(), PayloadJSON: encodeDramaRevision(cast.Revision), Status: model.DramaJobRunning}
	for _, row := range []any{&cast, &job} {
		if err := fake.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	stale := job
	task := &model.Task{ID: newID(), UserID: project.UserID, ProjectID: project.ID, Type: "canvas_text", Status: model.TaskStatusQueued, InputJSON: "{}"}
	if _, err := svc.persistDramaTask(&job, task, nil); err != nil {
		t.Fatalf("running cast job could not bind its follow-up task: %v", err)
	}
	if job.TaskID != task.ID {
		t.Fatal("follow-up task was not bound")
	}
	task.ID = newID()
	if _, err := svc.persistDramaTask(&stale, task, nil); !errors.Is(err, repository.ErrDramaJobChanged) {
		t.Fatalf("previous task rebound: %v", err)
	}
	if err := fake.db.Model(&cast).Update("image_status", model.DramaMediaQueued).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.persistDramaTask(&job, task, nil); !errors.Is(err, repository.ErrDramaJobChanged) {
		t.Fatalf("new user request overwritten: %v", err)
	}
	run := dramaRun{s: svc, project: &project, production: mustDramaProduction(t, svc, project.ID)}
	next := job
	if handled, err := run.submitTextContinuation(&job, &next, fakeDramaModels.Text, "继续修订", map[string]any{}); err != nil || !handled {
		t.Fatalf("stale continuation: %v, %v", handled, err)
	}
	current, err := svc.repo.DramaCast(project.ID, cast.ID)
	if err != nil || job.Status != model.DramaJobCanceled || current.ImageStatus != model.DramaMediaQueued {
		t.Fatalf("obsolete continuation blocked newer request: %+v, %+v, %v", job, current, err)
	}
}

func TestDramaObsoleteQueueItemDoesNotBlockOtherEpisodes(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,打开房门", DramaMediaManual)
	project := summary.Project
	runDramaTicks(t, svc, project.ID, 3)
	obsolete := model.DramaJob{ID: newID(), ProjectID: project.ID, EpisodeID: newID(), ShotID: newID(), Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued, PayloadJSON: encodeDramaRevision(1), Priority: dramaPriorityBible}
	if err := fake.db.Create(&obsolete).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GenerateDramaSegments(project.UserID, project.ID, summary.Episodes[0].ID, GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, project.ID, 4)
	job, err := svc.repo.DramaJob(project.ID, obsolete.ID)
	if err != nil || job.Status != model.DramaJobCanceled || fake.byKind["video"] != 1 {
		t.Fatalf("orphan queue blocked active episode: %+v, %v, %v", job, err, fake.byKind)
	}
}

func TestDramaReplayingVideoNeverPurchasesQCRetry(t *testing.T) {
	for _, via := range []string{"reprocess", "selected", "videos"} {
		t.Run(via, func(t *testing.T) {
			svc, fake := newDramaTestService(t)
			summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4,打开房门", DramaMediaAuto)
			project, episodeID := summary.Project, summary.Episodes[0].ID
			svc.dramaTailFrameHook = func(string, string, int64) (string, error) { return "", errors.New("尾帧读取失败") }
			runDramaTicks(t, svc, project.ID, 8)
			svc.dramaTailFrameHook = func(string, string, int64) (string, error) {
				return "", &dramaVideoQCIssue{message: "原视频时长不足"}
			}
			var err error
			switch via {
			case "reprocess":
				_, err = svc.ReprocessDramaSegmentVideo(project.UserID, project.ID, episodeID, 0)
			case "selected":
				_, err = svc.GenerateDramaSegments(project.UserID, project.ID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true, RetryFailed: true})
			case "videos":
				_, err = svc.RetryFailedDrama(project.UserID, project.ID, "videos")
			}
			if err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, svc, project.ID, 6)
			rows, err := svc.repo.DramaSegments(episodeID)
			if err != nil || len(rows) != 1 || rows[0].VideoStatus != model.DramaMediaFailed || !strings.Contains(rows[0].VideoError, "时长不足") || fake.byKind["video"] != 1 {
				t.Fatalf("replay unexpectedly scheduled another video: %+v, %v, %v", rows, err, fake.byKind)
			}
		})
	}
}

func TestDramaRetryAfterFailedRewriteDoesNotWaitForNonexistentVideoJob(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	seg := model.DramaSegment{ID: newID(), ProjectID: project.ID, EpisodeID: newID(), VideoStatus: model.DramaMediaFailed, VideoResourceID: "old-take", Revision: 3}
	job := model.DramaJob{ID: newID(), ProjectID: project.ID, EpisodeID: seg.EpisodeID, Kind: model.DramaJobSegmentVideo, ShotID: seg.ID, Status: model.DramaJobFailed, TaskID: newID(), PayloadJSON: `{"revision":3,"safeRewritten":1}`}
	run := dramaRun{project: &project}
	input, err := json.Marshal(map[string]any{"metadata": run.metadata(&job)})
	if err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: job.TaskID, UserID: project.UserID, ProjectID: project.ID, Status: model.TaskStatusFailed, Type: "canvas_text", InputJSON: string(input)}
	for _, row := range []any{&seg, &job, &task} {
		if err := fake.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.RetryFailedDrama(project.UserID, project.ID, "videos"); err != nil {
		t.Fatal(err)
	}
	row, err := svc.repo.DramaSegment(project.ID, seg.ID)
	if err != nil || row.VideoStatus != model.DramaMediaQueued || row.VideoResourceID != seg.VideoResourceID {
		t.Fatalf("old video cannot stand in for a running job: %+v, %v", row, err)
	}
}

func TestDramaStaleTextResultsReleaseSlot(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	run := dramaRun{s: svc, project: &project, production: mustDramaProduction(t, svc, project.ID)}
	for _, kind := range []string{model.DramaJobSegmentPrompt, model.DramaJobScript} {
		task := model.Task{ID: newID(), UserID: project.UserID, ProjectID: project.ID, Type: "canvas_text", Status: model.TaskStatusSucceeded, ResultJSON: `{"text":"已删除目标的旧稿"}`}
		job := model.DramaJob{ID: newID(), ProjectID: project.ID, EpisodeID: newID(), ShotID: newID(), Kind: kind, Status: model.DramaJobRunning, TaskID: task.ID, PayloadJSON: encodeDramaRevision(1)}
		for _, row := range []any{&job, &task} {
			if err := fake.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := run.syncRunningJob(&job); err != nil {
			t.Errorf("%s repeats the same missing target: %v", kind, err)
		}
		saved, err := svc.repo.DramaJob(project.ID, job.ID)
		if err != nil || saved.Status != model.DramaJobCanceled || saved.TaskID != task.ID || !dramaAttemptRecorded(saved, task.ID) {
			t.Errorf("stale %s did not release the slot: %+v, %v", kind, saved, err)
		}
	}
}
