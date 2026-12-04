package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

const dramaLookupPrefix = "drama_lookup_"
const dramaLookupWindow = 20 * time.Minute

// PollStage stores the start of this window, charged reads, and manual retries.
// Increment before each upstream read so a crashed worker cannot reset the budget.
type dramaLookupBudget struct {
	requestID     string
	start         int64
	reads, manual int
}

func (b dramaLookupBudget) stage() string {
	return fmt.Sprintf("%s%d_%d_%d", dramaLookupPrefix, b.start, b.reads, b.manual)
}
func lookupBudget(task *model.Task) (b dramaLookupBudget, ok bool) {
	if !strings.HasPrefix(task.PollStage, dramaLookupPrefix) {
		since := task.CompletedAt
		if since == nil {
			since = &task.UpdatedAt
		}
		b.start = since.Unix()
		return b, true
	}
	_, err := fmt.Sscanf(strings.TrimPrefix(task.PollStage, dramaLookupPrefix), "%d_%d_%d", &b.start, &b.reads, &b.manual)
	return b, err == nil && b.stage() == task.PollStage && b.start > 0 && b.reads >= 0 && b.manual >= 0
}

func (s *Service) originalVideoQueryInput(ctx context.Context, task *model.Task) (canvasGenerationInput, protocol.Adapter, error) {
	var input canvasGenerationInput
	raw, err := s.decryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return input, nil, err
	}
	if err = json.Unmarshal([]byte(raw), &input); err != nil {
		return input, nil, err
	}
	config, err := s.resolveProviderConfig(input.Config, task)
	if err != nil {
		return input, nil, err
	}
	adapter, ok := declarativeProtocolAdapterForContext(withProtocolRegistry(ctx, config.registry), config.InterfaceType)
	if !ok {
		return input, nil, BadAuthRequest("该任务的请求协议不支持安全查询上游状态")
	}
	input.Config = config
	task.InputJSON = raw
	return input, adapter, nil
}

func (s *Service) canRecoverDramaSegmentTask(task *model.Task, manual bool) bool {
	_, _, ok, err := s.dramaSegmentRecoveryRecord(s.repo, task, manual)
	return err == nil && ok
}

type originalVideoFacts struct {
	id                string
	blocked, terminal bool
}

func dramaOriginalVideoFacts(repo *repository.Repository, task *model.Task) (f originalVideoFacts, err error) {
	f.id = strings.TrimSpace(task.ProviderRequestID)
	if task.BillingOrderID != "" {
		order, err := repo.BillingOrder(task.BillingOrderID)
		if err != nil {
			return f, err
		}
		if order.UserID != task.UserID || order.TaskID != task.ID {
			f.blocked = true
			return f, nil
		}
		f.blocked = order.Status == model.BillingStatusRefunded
		id := strings.TrimSpace(order.ProviderRequestID)
		if f.id != "" && id != "" && f.id != id {
			f.blocked = true
		}
		if f.id == "" {
			f.id = id
		}
	}
	if task.MediaRecoveryJSON != "" {
		return f, nil
	}
	diag := taskExecutionDiagnostic(task)
	f.terminal = task.PollStage == "failed" || task.PollStage == "cancelled" || (diag != nil && (diag.Code == "provider_task_failed" || diag.Code == "provider_task_cancelled"))
	if f.terminal {
		return f, nil
	}
	root, err := repo.VideoAPICallRoot(model.ApiCallLog{TaskID: task.ID})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if root.UserID == task.UserID && (root.BillingOrderID == "" || root.BillingOrderID == task.BillingOrderID) && (f.id == "" || f.id == root.ProviderRequestID) {
		f.terminal = root.ErrorCode == "task_failed" || root.ErrorCode == "task_cancelled" || root.ProviderStatus == "failed" || root.ProviderStatus == "cancelled"
		if f.id == "" && root.Status == model.ApiCallStatusSucceeded {
			f.id = strings.TrimSpace(root.ProviderRequestID)
		}
	}
	return f, nil
}

func (s *Service) dramaSegmentHasOriginalRecord(repo *repository.Repository, task *model.Task) (bool, error) {
	if task == nil || !isVideoTaskType(task.Type) {
		return false, nil
	}
	f, err := dramaOriginalVideoFacts(repo, task)
	return !f.terminal && (f.id != "" || task.MediaRecoveryJSON != "" || strings.HasPrefix(task.PollStage, dramaLookupPrefix)), err
}

func (s *Service) dramaSegmentRecoveryRecord(repo *repository.Repository, task *model.Task, manual bool) (*mediaCheckpoint, dramaLookupBudget, bool, error) {
	var b dramaLookupBudget
	if task == nil || task.Status != model.TaskStatusFailed || !isVideoTaskType(task.Type) {
		return nil, b, false, nil
	}
	facts, err := dramaOriginalVideoFacts(repo, task)
	if err != nil || facts.blocked || facts.terminal {
		return nil, b, false, err
	}
	if task.MediaRecoveryJSON != "" {
		c, err := s.decodeMediaCheckpoint(task)
		if err != nil || c.Mode != "video" {
			return nil, b, false, nil
		}
		for _, item := range c.Items {
			if item.Reference.URL == "" && item.ResourceID == "" && item.TempName == "" {
				return nil, b, false, nil
			}
		}
		if manual {
			return c, b, c.ManualAttempts < 3 && time.Since(c.LastManualAt) >= time.Minute, nil
		}
		return c, b, c.Attempts < len(mediaRecoveryDelays) && time.Since(c.StartedAt) < dramaLookupWindow, nil
	}
	if facts.id == "" {
		return nil, b, false, nil
	}
	b, ok := lookupBudget(task)
	if !ok {
		return nil, b, false, nil
	}
	if manual {
		ok = b.manual < 3 && (b.manual == 0 || time.Since(time.Unix(b.start, 0)) >= time.Minute)
	} else {
		ok = !strings.HasPrefix(task.PollStage, dramaLookupPrefix) && time.Since(time.Unix(b.start, 0)) < dramaLookupWindow
	}
	if ok {
		// Resolve using the transaction's connection. Decryption and adapter setup only touch a local copy.
		reader := &Service{repo: repo, dataDir: s.dataDir, pluginRuntime: s.pluginRuntime, pluginRuntimeErr: s.pluginRuntimeErr}
		original := *task
		ctx := context.Background()
		input, adapter, err := reader.originalVideoQueryInput(ctx, &original)
		if err != nil || input.Mode != "video" {
			return nil, b, false, nil
		}
		request := protocolRequestFromInput(input)
		if _, err := adapter.BuildPoll(ctx, protocol.PollContext{BaseURL: input.Config.BaseURL, Model: request.Model, Request: request, TaskID: facts.id}); err != nil {
			return nil, b, false, nil
		}
	}
	b.requestID = facts.id
	return nil, b, ok, nil
}

func (s *Service) requeueDramaSegmentRecovery(repo *repository.Repository, task *model.Task, manual bool) (bool, error) {
	c, b, ok, err := s.dramaSegmentRecoveryRecord(repo, task, manual)
	if err != nil || !ok {
		return false, err
	}
	if c != nil {
		if manual {
			c.ManualAttempts++
			c.LastManualAt = time.Now()
			c.Attempts = len(mediaRecoveryDelays)
		} else {
			c.Attempts++
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return false, err
		}
		encrypted, err := s.encryptSettingSecret(string(raw))
		if err != nil {
			return false, err
		}
		err = repo.RequeueTaskMediaRecovery(task, encrypted)
		return err == nil, err
	}
	if manual {
		b.manual++
		b.start = time.Now().Unix()
		b.reads = len(mediaRecoveryDelays) - 1
	}
	err = repo.QueueDramaTaskLookup(task, b.stage(), b.requestID)
	return err == nil, err
}

func (s *Service) failDramaLookup(task *model.Task, cause error) error {
	terminal := s.terminalCoordinator()
	task.Status, task.Stage = model.TaskStatusFailed, "原视频任务待核对"
	task.Error = terminal.userFacingMessage(cause)
	recordTaskDiagnostic(task, "provider_lookup", "original_video_unconfirmed", "accepted", "reconcile_submission", cause)
	if err := terminal.markTerminalState(task); err != nil {
		return errors.Join(cause, err)
	}
	_ = s.log(task.UserID, task.ID, "warn", task.Stage, task.Error)
	return errors.Join(cause, terminal.billing.MarkBillingUncertain(task.BillingOrderID, task.Error))
}

func (s *Service) runDramaTaskLookup(ctx context.Context, task *model.Task) error {
	b, ok := lookupBudget(task)
	if !ok || b.reads >= len(mediaRecoveryDelays) || time.Since(time.Unix(b.start, 0)) >= dramaLookupWindow || strings.TrimSpace(task.ProviderRequestID) == "" {
		return s.failDramaLookup(task, errors.New("原视频任务查询已结束，请核对渠道结果"))
	}
	b.reads++
	if err := s.repo.AdvanceDramaTaskLookup(task, b.stage()); err != nil {
		return err
	}
	executing := *task
	input, adapter, err := s.originalVideoQueryInput(ctx, &executing)
	if err != nil {
		return s.failDramaLookup(task, err)
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(b.start, 0).Add(dramaLookupWindow))
	defer cancel()
	ctx = withProviderAnalytics(ctx, s, executing)
	ctx = context.WithValue(ctx, mediaExecutionTaskKey{}, *task)
	result, status, err := queryProtocolAdapterVideoTask(ctx, input, adapter, task.ProviderRequestID)
	var terminal providerTaskTerminalError
	if errors.As(err, &terminal) {
		return s.terminalCoordinator().handleExecutionFailure(task, err, false, false)
	}
	if status == string(protocol.StatusSucceeded) {
		latest, readErr := s.repo.Task(task.ID)
		if readErr != nil {
			return readErr
		}
		task.MediaRecoveryJSON, task.MediaStage = latest.MediaRecoveryJSON, latest.MediaStage
		if task.MediaRecoveryJSON != "" {
			return s.finishTaskMediaRecovery(task, result, err)
		}
	}
	if b.reads < len(mediaRecoveryDelays) && time.Until(time.Unix(b.start, 0).Add(dramaLookupWindow)) > mediaRecoveryDelays[b.reads-1] {
		return s.repo.DeferRunningTaskForProviderPoll(task.ID, task.LeaseOwner, "正在查询原视频任务", mediaRecoveryDelays[b.reads-1])
	}
	if err == nil {
		err = errors.New("原视频任务尚未返回可保存的作品，已达到查询上限")
	}
	return s.failDramaLookup(task, err)
}
