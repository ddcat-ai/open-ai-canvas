package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var dramaMediaBackoff = [...]time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}

// 回执不明或产物已生成时沿用原单核对和保存，只有已知失败的生成才开下一次尝试。
func (r *dramaRun) scheduleMediaRetry(job *model.DramaJob, task *model.Task) (bool, error) {
	if (job.Kind != model.DramaJobCastImage && job.Kind != model.DramaJobSegmentVideo) || task.Status != model.TaskStatusFailed || task.MediaRecoveryJSON != "" || dramaTaskResource(task) != "" {
		return false, nil
	}
	limit := job.RetryLimit
	if limit == 0 {
		limit = r.settings.MediaRetries
	}
	if job.AutoRetry >= limit {
		return false, nil
	}
	call, err := r.s.repo.LatestAPICallForTask(task.ID)
	if err != nil {
		return false, &dramaSyncDeferred{err: err}
	}
	if !retryableDramaMediaFailure(task, call) {
		return false, nil
	}
	if job.Kind == model.DramaJobSegmentVideo && call.ProviderStatus != "failed" && call.ErrorCode != "task_failed" {
		// A poll failure can follow a confirmed create whose ID only reached the billing or request log.
		known, err := r.s.dramaSegmentHasOriginalRecord(r.s.repo, task)
		if err != nil {
			return false, &dramaSyncDeferred{err: err}
		}
		if known {
			return false, nil
		}
	}
	if task.BillingOrderID != "" {
		order, err := r.s.repo.BillingOrder(task.BillingOrderID)
		if err != nil {
			return false, &dramaSyncDeferred{err: err}
		}
		if order.Status == model.BillingStatusReserved || order.Status == model.BillingStatusRunning {
			return false, &dramaSyncDeferred{err: errors.New("等待本次生成费用结算")}
		}
		if order.Status != model.BillingStatusRefunded {
			return false, nil
		}
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return false, err
	}
	next := *job
	due := time.Now().Add(dramaMediaBackoff[min(job.AutoRetry, len(dramaMediaBackoff)-1)])
	next.AutoRetry, next.RetryLimit, next.NextRetryAt = job.AutoRetry+1, limit, &due
	next.Status, next.TaskID, next.Error = model.DramaJobQueued, "", task.Error
	next.Attempt++
	err = r.s.repo.Transaction(func(tx *repository.Repository) error {
		var updated bool
		var err error
		if job.Kind == model.DramaJobSegmentVideo {
			updated, err = tx.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaQueued})
		} else {
			updated, err = tx.UpdateDramaCastRevision(job.CastID, payload.Revision, map[string]any{"image_status": model.DramaMediaQueued})
		}
		if err != nil {
			return err
		}
		if !updated {
			next.Status, next.NextRetryAt = model.DramaJobCanceled, nil
		}
		return tx.BindDramaJobTask(&next, model.DramaJobRunning, task.ID)
	})
	if errors.Is(err, repository.ErrDramaJobChanged) {
		return true, nil
	}
	if err != nil {
		return false, &dramaSyncDeferred{err: err}
	}
	*job = next
	return true, nil
}

func retryableDramaMediaFailure(task *model.Task, call model.ApiCallLog) bool {
	diagnostic := taskExecutionDiagnostic(task)
	if diagnostic != nil && (diagnostic.Phase != "execution" || diagnostic.Code == string(agentModelFailureSubmission) || diagnostic.RetryClass == "recover_result") {
		return false
	}
	if call.Status != model.ApiCallStatusFailed {
		return false
	}
	if call.ProviderStatus == "cancelled" || call.ErrorCode == "task_cancelled" {
		return false
	}
	if call.ProviderStatus == "failed" || call.ErrorCode == "task_failed" {
		return true
	}
	if task.ProviderRequestID != "" {
		return false
	}
	// 连接断开不等于提交失败。有明确 HTTP 回执，或执行器确认从未提交，才允许重新生成。
	if call.StatusCode == 0 && (diagnostic == nil || diagnostic.SubmissionOutcome != "not_submitted") {
		return false
	}
	// HTTP 拒绝和供应商明确的内容拦截都有终态回执。其他 4xx 需要修正配置或输入。
	switch strings.ToLower(call.ErrorCode) {
	case "content_policy", "content_policy_violation", "sensitive_words_detected", "safety", "content_filter":
		return true
	}
	reason := agentModelUpstreamReason(call.StatusCode, call.ErrorCode)
	return reason == agentModelFailureTransient || reason == agentModelFailureTimeout || call.StatusCode == 0 && call.ErrorCode == string(ReasonUpstreamDNSFailed)
}
