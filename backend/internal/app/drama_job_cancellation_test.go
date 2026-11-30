package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestDramaCancelVideoWaitingForPreviousTail(t *testing.T) {
	const userID = "usr-drama"
	service, upstream := newDramaTestService(t)
	projectID := createTestDramaWithMedia(t, service, DramaReviewEvery, DramaMediaManual).Project.ID
	runDramaTicks(t, service, projectID, 20)
	summary, err := service.DramaSummary(userID, projectID)
	if err != nil {
		t.Fatal(err)
	}
	episodeID := summary.Episodes[0].ID
	request := GenerateDramaSegmentsRequest{Segments: []int{1}, OnlySelected: true}
	if _, err := service.GenerateDramaSegments(userID, projectID, episodeID, request); err != nil {
		t.Fatal(err)
	}
	jobs, err := service.repo.ActiveDramaEpisodeJobs(projectID, episodeID, 10)
	if err != nil || len(jobs) != 1 || jobs[0].Kind != model.DramaJobSegmentVideo {
		t.Fatalf("explicit requests must be visible immediately: %+v, %v", jobs, err)
	}
	if err := upstream.db.Delete(&jobs[0]).Error; err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 3)
	detail, err := service.DramaEpisodeDetail(userID, projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	job := detail.Segments[1].VideoJob
	if job == nil || job.ID == jobs[0].ID || !job.Cancelable || job.Status != model.DramaJobQueued || job.TaskID != "" || !strings.Contains(job.Wait, "上一段") {
		t.Fatalf("waiting video must be cancelable before dispatch: %+v", job)
	}
	if err := service.repo.CreateDramaJobs([]model.DramaJob{{ID: newID(), ProjectID: projectID, Status: model.DramaJobSucceeded}}); err != nil {
		t.Fatal(err)
	}
	queue, err := service.DramaJobs(userID, projectID, 1)
	if err != nil || len(queue) != 1 || queue[0].ID != job.ID {
		t.Fatalf("history limit hid active waiting work: %+v, %v", queue, err)
	}
	if _, err := service.CancelDramaJob("other-user", projectID, job.ID); err == nil {
		t.Fatal("another user canceled a project job")
	}
	stale, err := service.repo.DramaJob(projectID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	canceled, err := service.CancelDramaJob(userID, projectID, job.ID)
	if err != nil || canceled.Status != model.DramaJobCanceled || canceled.Cancelable {
		t.Fatalf("cancel waiting video: %+v, %v", canceled, err)
	}
	if _, err := service.CancelDramaJob(userID, projectID, job.ID); err != nil {
		t.Fatalf("repeat cancellation: %v", err)
	}
	raceTask := &model.Task{ID: newID(), UserID: userID, ProjectID: projectID, Type: "canvas_video", Status: model.TaskStatusQueued}
	if _, err := service.persistDramaTask(stale, raceTask, nil); !errors.Is(err, repository.ErrDramaJobChanged) {
		t.Fatalf("old dispatch after cancellation: %v", err)
	}
	if _, err := service.repo.Task(raceTask.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("canceled job left a bound task: %v", err)
	}
	if _, err := service.GenerateDramaSegments(userID, projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 10)
	detail, err = service.DramaEpisodeDetail(userID, projectID, episodeID)
	if err != nil || upstream.byKind["video"] != 1 || detail.Segments[1].VideoStatus != model.DramaMediaSkipped {
		t.Fatalf("canceled video was requeued or changed: %+v, videos=%d, %v", detail.Segments, upstream.byKind["video"], err)
	}
	if _, err := service.GenerateDramaSegments(userID, projectID, episodeID, request); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 8)
	if upstream.byKind["video"] != 2 {
		t.Fatalf("explicit requeue did not generate the canceled segment: %v", upstream.byKind)
	}
}

func TestDramaCancelBoundVideoRefundsQueuedTask(t *testing.T) {
	const userID = "usr-drama"
	for _, claimed := range []bool{false, true} {
		name := "waiting for worker"
		if claimed {
			name = "claimed by worker"
		}
		t.Run(name, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			projectID := createTestDramaWithMedia(t, service, DramaReviewEvery, DramaMediaManual).Project.ID
			runDramaTicks(t, service, projectID, 20)
			summary, err := service.DramaSummary(userID, projectID)
			if err != nil {
				t.Fatal(err)
			}
			episodeID := summary.Episodes[0].ID
			if _, err := service.GenerateDramaSegments(userID, projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}); err != nil {
				t.Fatal(err)
			}
			jobs, err := service.repo.ActiveDramaEpisodeJobs(projectID, episodeID, 10)
			if err != nil || len(jobs) != 1 || jobs[0].Kind != model.DramaJobSegmentVideo {
				t.Fatalf("expected one video job: %+v, %v", jobs, err)
			}
			job := &jobs[0]
			if err := upstream.db.Create(&model.CreditAccount{UserID: userID, AvailableMicrocredits: 100}).Error; err != nil {
				t.Fatal(err)
			}
			task := &model.Task{ID: newID(), UserID: userID, ProjectID: projectID, Type: "canvas_video", Status: model.TaskStatusQueued}
			order := &model.BillingOrder{ID: newID(), UserID: userID, TaskID: task.ID, IdempotencyKey: task.ID, AmountMicrocredits: 100, Status: model.BillingStatusReserved}
			if _, err := service.persistDramaTask(job, task, order); err != nil {
				t.Fatal(err)
			}
			if claimed {
				workerTask, err := service.repo.ClaimNextTask("test-drama-worker", time.Minute)
				if err != nil || workerTask == nil || workerTask.ID != task.ID {
					t.Fatalf("worker failed to claim task: %+v, %v", workerTask, err)
				}
			}
			view, err := service.DramaJobDetail(userID, projectID, job.ID)
			if err != nil || view.Job.Cancelable == claimed {
				t.Fatalf("cancelability at claimed=%t: %+v, %v", claimed, view.Job, err)
			}
			canceled, cancelErr := service.CancelDramaJob(userID, projectID, job.ID)
			storedTask, err := service.repo.Task(task.ID)
			if err != nil {
				t.Fatal(err)
			}
			storedOrder, err := service.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			if claimed {
				var conflict *AppError
				if !errors.As(cancelErr, &conflict) || conflict.Status != 409 || storedTask.Status != model.TaskStatusRunning || storedOrder.Status != model.BillingStatusReserved {
					t.Fatalf("claimed task was cancelable: err=%v, task=%s, billing=%s", cancelErr, storedTask.Status, storedOrder.Status)
				}
				return
			}
			if cancelErr != nil || canceled.Status != model.DramaJobCanceled || storedTask.Status != model.TaskStatusCancelled || storedTask.CancellationSource != model.TaskCancellationUserRequest || storedOrder.Status != model.BillingStatusRefunded || storedOrder.RefundedAmountMicrocredits != 100 {
				t.Fatalf("queued cancellation did not refund: %v, job=%s, task=%s, billing=%s", cancelErr, canceled.Status, storedTask.Status, storedOrder.Status)
			}
			segment, err := service.repo.DramaSegment(projectID, job.ShotID)
			if err != nil || segment.VideoStatus != model.DramaMediaSkipped || !dramaPromptReady(*segment) {
				t.Fatalf("cancel should withdraw only video work: %+v, %v", segment, err)
			}
		})
	}
}

func TestDramaCancelRedoPreservesPreviousSegmentWork(t *testing.T) {
	const userID = "usr-drama"
	for _, test := range []struct {
		name, kind string
		stale      bool
		restyled   bool
	}{
		{name: "ready video", kind: model.DramaJobSegmentVideo},
		{name: "stale video", kind: model.DramaJobSegmentVideo, stale: true},
		{name: "video restyled while queued", kind: model.DramaJobSegmentVideo, restyled: true},
		{name: "ready prompt", kind: model.DramaJobSegmentPrompt},
		{name: "conflicting prompt", kind: model.DramaJobSegmentPrompt, stale: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			projectID := createTestDramaWithMedia(t, service, DramaReviewEvery, DramaMediaManual).Project.ID
			runDramaTicks(t, service, projectID, 20)
			summary, err := service.DramaSummary(userID, projectID)
			if err != nil {
				t.Fatal(err)
			}
			episodeID := summary.Episodes[0].ID
			first := GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}
			if _, err := service.GenerateDramaSegments(userID, projectID, episodeID, first); err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, service, projectID, 10)
			detail, err := service.DramaEpisodeDetail(userID, projectID, episodeID)
			if err != nil || detail.Segments[0].VideoStatus != model.DramaMediaReady || detail.Segments[0].TailFrameResourceID == "" {
				t.Fatalf("expected a ready video with a tail: %+v, %v", detail.Segments, err)
			}
			if test.stale {
				if test.kind == model.DramaJobSegmentVideo {
					prompt := detail.Segments[0].VideoPrompt + "固定机位"
					if err := service.UpdateDramaSegment(userID, projectID, episodeID, 0, UpdateDramaSegmentRequest{VideoPromptOverride: &prompt}); err != nil {
						t.Fatal(err)
					}
				} else {
					camera := "缓慢推近"
					if _, err := service.UpdateDramaShot(userID, projectID, detail.Shots[0].ID, UpdateDramaShotRequest{Camera: &camera}); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, err := service.repo.DramaSegments(episodeID)
			if err != nil {
				t.Fatal(err)
			}
			if test.kind == model.DramaJobSegmentVideo {
				_, err = service.GenerateDramaSegments(userID, projectID, episodeID, first)
			} else {
				_, err = service.RequestDramaSegmentPrompts(userID, projectID, episodeID, first)
			}
			if err != nil {
				t.Fatal(err)
			}
			jobs, err := service.repo.ActiveDramaEpisodeJobs(projectID, episodeID, 10)
			if err != nil || len(jobs) != 1 || jobs[0].Kind != test.kind {
				t.Fatalf("expected one redo job: %+v, %v", jobs, err)
			}
			job := jobs[0]
			if test.restyled {
				changed, err := service.repo.MarkDramaSegmentVideoStale(episodeID, 0)
				if err != nil || !changed {
					t.Fatalf("restyling did not invalidate the previous video: %v", err)
				}
			}
			if !test.stale && !test.restyled {
				service.dramaTaskHook = func(userID string, req CreateTaskRequest, _ *renderProject) (*model.Task, error) {
					task := &model.Task{ID: newID(), UserID: userID, ProjectID: req.ProjectID, Type: req.Type, Status: model.TaskStatusQueued, Prompt: req.Prompt}
					return task, upstream.db.Create(task).Error
				}
				runDramaTicks(t, service, projectID, 2)
				active, err := service.repo.DramaJob(projectID, job.ID)
				if err != nil || active.Status != model.DramaJobRunning || active.TaskID == "" {
					t.Fatalf("redo did not reach the task queue: %+v, %v", active, err)
				}
				service.dramaTaskHook = upstream.submit
			}
			if _, err := service.CancelDramaJob(userID, projectID, job.ID); err != nil {
				t.Fatal(err)
			}
			restored, err := service.repo.DramaSegment(projectID, job.ShotID)
			original := before[0]
			videoStatus := original.VideoStatus
			if test.kind == model.DramaJobSegmentPrompt || test.restyled {
				videoStatus = model.DramaMediaStale
			}
			if err != nil || restored.PromptStatus != original.PromptStatus || restored.PromptError != original.PromptError || restored.VideoPrompt != original.VideoPrompt || restored.VideoPromptOverride != original.VideoPromptOverride || restored.VideoStatus != videoStatus || restored.VideoResourceID != original.VideoResourceID || restored.TailFrameResourceID != original.TailFrameResourceID {
				t.Fatalf("canceling redo changed existing work: %+v, original %+v, %v", restored, original, err)
			}
			if test.kind == model.DramaJobSegmentVideo && videoStatus == model.DramaMediaReady {
				if _, err := service.GenerateDramaSegments(userID, projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{1}, OnlySelected: true}); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, service, projectID, 10)
				detail, err := service.DramaEpisodeDetail(userID, projectID, episodeID)
				if err != nil || detail.Segments[1].VideoStatus != model.DramaMediaReady || detail.Segments[1].Request.FirstFrameResourceID != original.TailFrameResourceID || upstream.byKind["video"] != 2 {
					t.Fatalf("the next segment did not use the existing tail: %+v, videos=%d, %v", detail.Segments[1], upstream.byKind["video"], err)
				}
			}
		})
	}
}
