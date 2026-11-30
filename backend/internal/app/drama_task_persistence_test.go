package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 派发期间作业被取消：任务与作业绑定在同一事务里，绑定落空时任务一起回滚，不留下无人认领的任务。
func TestPersistDramaTaskRollsBackWhenJobChanged(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	job := model.DramaJob{ID: newID(), ProjectID: project, Status: model.DramaJobQueued, Kind: model.DramaJobBible, Label: "作品圣经"}
	if err := fake.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	stale := job
	if err := fake.db.Model(&model.DramaJob{}).Where("id = ?", job.ID).Update("status", model.DramaJobCanceled).Error; err != nil {
		t.Fatal(err)
	}
	orphan := &model.Task{ID: newID(), UserID: "usr-drama", ProjectID: project, Type: "canvas_text", Status: model.TaskStatusQueued, InputJSON: "{}"}
	if _, err := svc.persistDramaTask(&stale, orphan, nil); !errors.Is(err, repository.ErrDramaJobChanged) {
		t.Fatalf("persist on canceled job = %v", err)
	}
	var count int64
	if err := fake.db.Model(&model.Task{}).Where("id = ?", orphan.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("task must roll back with the failed binding: count=%d err=%v", count, err)
	}
	var stored model.DramaJob
	if err := fake.db.First(&stored, "id = ?", job.ID).Error; err != nil || stored.Status != model.DramaJobCanceled || stored.TaskID != "" {
		t.Fatalf("canceled job overwritten: %+v %v", stored, err)
	}

	if err := fake.db.Model(&model.DramaJob{}).Where("id = ?", job.ID).Update("status", model.DramaJobQueued).Error; err != nil {
		t.Fatal(err)
	}
	fresh := job
	task := &model.Task{ID: newID(), UserID: "usr-drama", ProjectID: project, Type: "canvas_text", Status: model.TaskStatusQueued, InputJSON: "{}"}
	if _, err := svc.persistDramaTask(&fresh, task, nil); err != nil {
		t.Fatal(err)
	}
	if err := fake.db.First(&stored, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.DramaJobRunning || stored.TaskID != task.ID || stored.StartedAt == nil || fresh.TaskID != task.ID {
		t.Fatalf("binding not stored: %+v", stored)
	}
	startedAt := *stored.StartedAt

	// 精简续任务：作业已在运行，换绑新任务时保留原开始时间。
	next := &model.Task{ID: newID(), UserID: "usr-drama", ProjectID: project, Type: "canvas_text", Status: model.TaskStatusQueued, InputJSON: "{}"}
	if _, err := svc.persistDramaTask(&fresh, next, nil); err != nil {
		t.Fatal(err)
	}
	if err := fake.db.First(&stored, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.TaskID != next.ID || stored.StartedAt == nil || !stored.StartedAt.Equal(startedAt) {
		t.Fatalf("continuation must keep start time: %+v want %v", stored, startedAt)
	}
}

func TestPersistDramaTaskHonorsPauseAfterQueueRead(t *testing.T) {
	svc, fake := newDramaTestService(t)
	projectID := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	ordinary := model.DramaJob{ID: newID(), ProjectID: projectID, Status: model.DramaJobQueued, Kind: model.DramaJobSegmentVideo, ShotID: newID()}
	if err := svc.repo.CreateDramaJobs([]model.DramaJob{ordinary}); err != nil {
		t.Fatal(err)
	}
	queued, err := svc.repo.DramaJobsByStatus(projectID, model.DramaJobQueued)
	if err != nil || len(queued) != 1 {
		t.Fatalf("read ordinary queue: %+v, %v", queued, err)
	}
	if _, err := svc.SetDramaRunning("usr-drama", projectID, false); err != nil {
		t.Fatal(err)
	}
	if err := fake.db.Create(&model.CreditAccount{UserID: "usr-drama", AvailableMicrocredits: 100}).Error; err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ID: newID(), UserID: "usr-drama", ProjectID: projectID, Type: "canvas_video", Status: model.TaskStatusQueued, InputJSON: "{}"}
	order := &model.BillingOrder{ID: newID(), UserID: task.UserID, TaskID: task.ID, IdempotencyKey: task.ID, AmountMicrocredits: 100, Status: model.BillingStatusReserved}
	if _, err := svc.persistDramaTask(&queued[0], task, order); !errors.Is(err, repository.ErrDramaJobChanged) {
		t.Fatalf("stale dispatch after pause: %v", err)
	}
	if _, err := svc.repo.Task(task.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("ordinary task lookup: %v", err)
	}
	if _, err := svc.repo.BillingOrder(order.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("ordinary order lookup: %v", err)
	}
	stored, err := svc.repo.DramaJob(projectID, ordinary.ID)
	if err != nil || stored.Status != model.DramaJobQueued || stored.TaskID != "" {
		t.Fatalf("ordinary job after pause: %+v, %v", stored, err)
	}
	selected := model.DramaJob{ID: newID(), ProjectID: projectID, Status: model.DramaJobQueued, Kind: model.DramaJobSegmentVideo, ShotID: newID(), RunWhilePaused: true}
	if err := svc.repo.CreateDramaJobs([]model.DramaJob{selected}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.persistDramaTask(&selected, task, order); err != nil {
		t.Fatalf("persist selected task while paused: %v", err)
	}
	persisted, err := svc.repo.Task(task.ID)
	if err != nil || persisted.Status != model.TaskStatusQueued || persisted.BillingOrderID != order.ID {
		t.Fatalf("selected task: %+v, %v", persisted, err)
	}
	bill, err := svc.repo.BillingOrder(order.ID)
	if err != nil || bill.TaskID != task.ID || bill.ReservedAmountMicrocredits != order.AmountMicrocredits {
		t.Fatalf("selected reservation: %+v, %v", bill, err)
	}
}

// 结算记录按 attempts_json 乐观锁写入：旧行的 NULL 也能匹配；已被改动的作业返回冲突，不改作品花费缓存。
func TestRecordDramaJobCostUsesOptimisticAttempts(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	job := model.DramaJob{ID: newID(), ProjectID: project, Status: model.DramaJobRunning, Kind: model.DramaJobBible, TaskID: "task-a", Label: "作品圣经"}
	if err := fake.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	if err := fake.db.Exec("UPDATE drama_jobs SET attempts_json = NULL WHERE id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	before := mustDramaProduction(t, svc, project).SpentMicrocredits
	recordDramaAttempt(&job, "task-a", string(model.TaskStatusSucceeded), "", 40)
	job.CostMicrocredits = 40
	if err := svc.repo.RecordDramaJobCost(&job, ""); err != nil {
		t.Fatalf("legacy NULL attempts must match: %v", err)
	}
	var stored model.DramaJob
	if err := fake.db.First(&stored, "id = ?", job.ID).Error; err != nil || stored.CostMicrocredits != 40 || !dramaAttemptRecorded(&stored, "task-a") {
		t.Fatalf("attempt not stored: %+v %v", stored, err)
	}
	if err := svc.repo.RecordDramaJobCost(&job, ""); !errors.Is(err, repository.ErrDramaJobChanged) {
		t.Fatalf("stale attempts must conflict: %v", err)
	}
	if after := mustDramaProduction(t, svc, project).SpentMicrocredits; after != before {
		t.Fatalf("job cost must not touch the production spend cache: %d -> %d", before, after)
	}
}

func TestDramaOrdinaryPromptCondensationWaitsForResume(t *testing.T) {
	service, upstream := newDramaTestService(t)
	const owner = "usr-drama"
	projectID := createTestDramaWithMedia(t, service, DramaReviewAuto, DramaMediaManual).Project.ID
	var promptJob model.DramaJob
	for range 20 {
		runDramaTicks(t, service, projectID, 1)
		jobs, err := service.repo.DramaJobsByStatus(projectID, model.DramaJobRunning)
		if err != nil {
			t.Fatal(err)
		}
		for _, job := range jobs {
			if job.Kind == model.DramaJobSegmentPrompt {
				promptJob = job
				break
			}
		}
		if promptJob.ID != "" {
			break
		}
	}
	if promptJob.ID == "" {
		t.Fatal("expected a submitted automatic prompt job")
	}
	result, err := json.Marshal(map[string]string{"text": strings.Repeat("字", dramaMaxSegmentPromptRunes+1)})
	if err != nil {
		t.Fatal(err)
	}
	if err := upstream.db.Model(&model.Task{}).Where("id = ?", promptJob.TaskID).Update("result_json", string(result)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetDramaRunning(owner, projectID, false); err != nil {
		t.Fatal(err)
	}
	before := len(upstream.requests)
	runDramaTicks(t, service, projectID, 2)
	held, err := service.repo.DramaJob(projectID, promptJob.ID)
	if err != nil || held.TaskID != promptJob.TaskID || held.Status != model.DramaJobRunning || len(upstream.requests) != before {
		t.Fatalf("automatic condensation spent a task or lost the result during pause: %+v, %v", held, err)
	}
	if _, err := service.SetDramaRunning(owner, projectID, true); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 1)
	continued, err := service.repo.DramaJob(projectID, promptJob.ID)
	if err != nil || continued.TaskID == promptJob.TaskID || continued.Status != model.DramaJobRunning {
		t.Fatalf("automatic condensation did not continue from the saved result: %+v, %v", continued, err)
	}
}
