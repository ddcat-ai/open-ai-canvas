package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestRetryImageTaskRejectsWhenStorageFullBeforeBillingReserve(t *testing.T) {
	s, db := imageAdmissionTaskService(t)
	created, err := s.CreateTask("user", imageAdmissionTaskRequest())
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.repo.Task(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟首次执行尚未提交上游即失败，使重试进入预扣前的容量校验。
	task.Status = model.TaskStatusFailed
	task.Stage = "准备失败"
	task.Error = "队列等待超时"
	recordTaskDiagnostic(task, "preparation", "preparation_failed", "not_submitted", "correct_input", errors.New("queue timeout"))
	if err := db.Save(task).Error; err != nil {
		t.Fatal(err)
	}
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := db.Create(&model.Resource{ID: "full-storage", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "full-storage", Size: limit}).Error; err != nil {
		t.Fatal(err)
	}
	beforeAccount, err := s.repo.CreditAccount("user")
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.RetryTask("user", task.ID)
	var quota *AppError
	if !errors.As(err, &quota) || quota.Reason != ReasonStorageCapacity {
		t.Fatalf("retry error = %v, want storage capacity AppError", err)
	}
	stored, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.TaskStatusFailed || stored.BillingOrderID != task.BillingOrderID || stored.Error != task.Error {
		t.Fatalf("rejected retry changed task: %+v", stored)
	}
	var orders int64
	if err := db.Model(&model.BillingOrder{}).Where("task_id = ?", task.ID).Count(&orders).Error; err != nil || orders != 1 {
		t.Fatalf("billing orders=%d err=%v, want no new reservation", orders, err)
	}
	afterAccount, err := s.repo.CreditAccount("user")
	if err != nil {
		t.Fatal(err)
	}
	if afterAccount.AvailableMicrocredits != beforeAccount.AvailableMicrocredits || afterAccount.ReservedMicrocredits != beforeAccount.ReservedMicrocredits {
		t.Fatalf("account changed before capacity admission: before=%+v after=%+v", beforeAccount, afterAccount)
	}
}

func TestRetryTextTaskIgnoresFullFileStorage(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	created, err := s.CreateTask("user", creationTextRequest())
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.repo.Task(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	task.Status = model.TaskStatusFailed
	task.Error = "上游未提交失败"
	recordTaskDiagnostic(task, "preparation", "preparation_failed", "not_submitted", "correct_input", errors.New("not submitted"))
	if err := db.Save(task).Error; err != nil {
		t.Fatal(err)
	}
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := db.Create(&model.Resource{ID: "full-storage-text", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "full-storage-text", Size: limit}).Error; err != nil {
		t.Fatal(err)
	}
	retried, err := s.RetryTask("user", task.ID)
	if err != nil {
		t.Fatalf("text retry should not be blocked by file capacity: %v", err)
	}
	if retried.Status != model.TaskStatusQueued || retried.BillingOrderID == "" {
		t.Fatalf("text retry not queued: %+v", retried)
	}
}

type storageAdmissionExecutionProbe struct {
	*Service
	calls int
}

func (p *storageAdmissionExecutionProbe) processTask(context.Context, model.Task) (map[string]interface{}, []map[string]interface{}, error) {
	p.calls++
	return nil, nil, errors.New("execution probe reached")
}

func TestWorkerRejectsQueuedImageTaskWhenStorageFullBeforeDispatch(t *testing.T) {
	s, db := imageAdmissionTaskService(t)
	created, err := s.CreateTask("user", imageAdmissionTaskRequest())
	if err != nil {
		t.Fatal(err)
	}
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := db.Create(&model.Resource{ID: "full-storage-worker", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "full-storage-worker", Size: limit}).Error; err != nil {
		t.Fatal(err)
	}
	claimed, err := s.repo.ClaimNextTask("worker", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: task=%v err=%v", claimed, err)
	}
	probe := &storageAdmissionExecutionProbe{Service: s}
	s.taskRouteExecutor = &taskRouteExecutor{port: probe}
	err = s.taskWorker().processClaimedTask(claimed, nil)
	if err == nil || !strings.Contains(err.Error(), "账号文件容量已达到") {
		t.Fatalf("worker error = %v, want storage capacity rejection", err)
	}
	stored, readErr := s.repo.Task(created.ID)
	if readErr != nil || stored.Status != model.TaskStatusFailed || !strings.Contains(stored.Error, "账号文件容量已达到") {
		t.Fatalf("stored task: %+v err=%v", stored, readErr)
	}
	if probe.calls != 0 {
		t.Fatalf("upstream calls=%d, want 0", probe.calls)
	}
	order, err := s.repo.BillingOrder(created.BillingOrderID)
	if err != nil || order.Status != model.BillingStatusRefunded {
		t.Fatalf("billing order=%+v err=%v, want refunded", order, err)
	}
	account, err := s.repo.CreditAccount("user")
	if err != nil || account.AvailableMicrocredits != 10000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account=%+v err=%v, want full refund", account, err)
	}
	attempts, err := s.repo.RouteAttempts(created.ID, 1)
	if err != nil || len(attempts) != 0 {
		t.Fatalf("route attempts=%d err=%v, want none before dispatch", len(attempts), err)
	}
	var orders int64
	if err := db.Model(&model.BillingOrder{}).Where("task_id = ?", created.ID).Count(&orders).Error; err != nil || orders != 1 {
		t.Fatalf("billing orders=%d err=%v, want no new reservation", orders, err)
	}
}

func TestWorkerKeepsSubmittedOrPollingImageTaskDispatchWhenStorageFull(t *testing.T) {
	for _, tc := range []struct {
		name              string
		providerRequestID string
		pollStage         string
		attempt           string
	}{
		{name: "provider_request", providerRequestID: "upstream-request"},
		{name: "poll_stage", pollStage: "poll"},
		{name: "accepted_attempt", attempt: "accepted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := imageAdmissionTaskService(t)
			created, err := s.CreateTask("user", imageAdmissionTaskRequest())
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.repo.Task(created.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.providerRequestID != "" {
				if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Update("provider_request_id", tc.providerRequestID).Error; err != nil {
					t.Fatal(err)
				}
			}
			if tc.pollStage != "" {
				if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Update("poll_stage", tc.pollStage).Error; err != nil {
					t.Fatal(err)
				}
			}
			if tc.attempt != "" {
				attempt := &model.RouteAttempt{ID: newID(), TaskID: task.ID, RouteRun: task.RouteRun, DispatchState: tc.attempt, ProviderRequestID: "accepted-request", Status: "selected", AttemptNumber: 1}
				if err := db.Create(attempt).Error; err != nil {
					t.Fatal(err)
				}
			}
			limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
			if err := db.Create(&model.Resource{ID: "full-storage-submitted", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "full-storage-submitted", Size: limit}).Error; err != nil {
				t.Fatal(err)
			}
			claimed, err := s.repo.ClaimNextTask("worker", time.Minute)
			if err != nil || claimed == nil {
				t.Fatalf("claim: task=%v err=%v", claimed, err)
			}
			probe := &storageAdmissionExecutionProbe{Service: s}
			s.taskRouteExecutor = &taskRouteExecutor{port: probe}
			_ = s.taskWorker().processClaimedTask(claimed, nil)
			stored, err := s.repo.Task(task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if probe.calls != 1 || strings.Contains(stored.Error, "账号文件容量已达到") {
				t.Fatalf("submitted path blocked: calls=%d error=%q", probe.calls, stored.Error)
			}
		})
	}
}
