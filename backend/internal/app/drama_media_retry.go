package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var (
	dramaMediaBackoff = [...]time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}
	dramaTextBackoff  = [...]time.Duration{3 * time.Second, 10 * time.Second, 25 * time.Second}
)

func dramaMediaRetryDelay(attempt int) time.Duration {
	if attempt < len(dramaMediaBackoff) {
		return dramaMediaBackoff[attempt]
	}
	// 当用户将自动重试调高至 4-5 次时，拉长退避窗口扛住高峰期通道抖动。
	if attempt == len(dramaMediaBackoff) {
		return 90 * time.Second
	}
	return 180 * time.Second
}

// 优先重放已生成的媒体或恢复原单保存。只有没产生结果的失败才交给后续的重新生成。
func (s *Service) retryDramaMediaResults(tx *repository.Repository, project *model.Project, kind string) (int, int, error) {
	jobs, err := tx.LatestFailedDramaMediaJobs(project.ID, kind)
	if err != nil {
		return 0, 0, err
	}
	var segments, casts int
	for i := range jobs {
		job := &jobs[i]
		task, err := tx.TaskForUser(project.UserID, job.TaskID)
		if err != nil {
			return 0, 0, err
		}
		if !dramaMediaTaskMatchesJob(task, job) {
			return 0, 0, BadAuthRequest("原媒体任务与当前作业不匹配，请核对任务记录")
		}
		if task.Status == model.TaskStatusCancelled {
			continue
		}
		if task.Status == model.TaskStatusFailed && task.MediaRecoveryJSON == "" {
			resourceID, resourceErr := dramaTaskResource(task)
			if resourceErr != nil {
				return 0, 0, resourceErr
			}
			if resourceID == "" {
				continue
			}
			if err := resumeDramaMediaJob(tx, job, kind == ""); err != nil {
				return 0, 0, err
			}
			if job.Kind == model.DramaJobCastImage {
				casts++
			} else {
				segments++
			}
			continue
		}
		if task.Status == model.TaskStatusFailed {
			if s.IsDraining() || project.Status == model.ProjectStatusArchived {
				return 0, 0, BadAuthRequest("当前无法恢复作品保存，请检查项目和服务状态")
			}
			if err := s.requeueManualTaskMedia(tx, task); err != nil {
				return 0, 0, err
			}
		}
		if err := resumeDramaMediaJob(tx, job, kind == ""); err != nil {
			return 0, 0, err
		}
		if job.Kind == model.DramaJobCastImage {
			casts++
		} else {
			segments++
		}
	}
	return segments, casts, nil
}

func dramaMediaTaskMatchesJob(task *model.Task, job *model.DramaJob) bool {
	matches := job.Kind == model.DramaJobCastImage && task.Type == "canvas_image" ||
		job.Kind == model.DramaJobSegmentVideo && task.Type == "canvas_video"
	return matches && dramaTaskMatchesJob(task, job)
}

func resumeDramaMediaJob(tx *repository.Repository, job *model.DramaJob, includePrompts bool) error {
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	job.Status, job.Error, job.FinishedAt = model.DramaJobRunning, "", nil
	if err := tx.BindDramaJobTask(job, model.DramaJobFailed, job.TaskID); err != nil {
		return err
	}
	var updated bool
	var err error
	if job.Kind == model.DramaJobCastImage {
		updated, err = tx.UpdateDramaCastImage(job.ProjectID, job.CastID, payload.Revision, []string{model.DramaMediaFailed}, map[string]any{"image_status": model.DramaMediaRunning})
	} else {
		updated, err = tx.ResumeFailedDramaVideo(job.ProjectID, job.ShotID, payload.Revision, includePrompts)
	}
	if err != nil {
		return err
	}
	if !updated {
		return repository.ErrDramaJobChanged
	}
	return nil
}

// scheduleJobRetry 统一处理文本、图片和视频作业的上游瞬时故障自动重试（429/5xx/超时/断连），
// 避免一次模型抽风就暂停整剧或直接把失败抛给创作者。
func (r *dramaRun) scheduleJobRetry(job *model.DramaJob, task *model.Task) (bool, error) {
	if isDramaTextJob(job.Kind) {
		return r.scheduleTextRetry(job, task)
	}
	return r.scheduleMediaRetry(job, task)
}

func (r *dramaRun) scheduleTextRetry(job *model.DramaJob, task *model.Task) (bool, error) {
	if task.Status != model.TaskStatusFailed {
		return false, nil
	}
	limit := job.RetryLimit
	if limit == 0 {
		limit = len(dramaTextBackoff)
	}
	if job.AutoRetry >= limit {
		return false, nil
	}
	call, err := r.s.repo.LatestAPICallForTask(task.ID)
	if err != nil {
		return false, &dramaSyncDeferred{err: err}
	}
	if !retryableDramaTextFailure(task, call) {
		return false, nil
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
	next := *job
	due := time.Now().Add(dramaTextBackoff[min(job.AutoRetry, len(dramaTextBackoff)-1)])
	next.AutoRetry, next.RetryLimit, next.NextRetryAt = job.AutoRetry+1, limit, &due
	next.Status, next.TaskID, next.Error = model.DramaJobQueued, "", task.Error
	next.Attempt++
	// 连续失败 2 次及以上时若开启自动容灾，标记使用备用模型。
	if next.AutoRetry >= 2 && (r.settings.AutoFallbackModel || !r.settings.FallbackModels.Text.Empty()) {
		next.PayloadJSON = setDramaPayloadBool(next.PayloadJSON, "useFallbackModel", true)
	}
	if err := r.s.repo.BindDramaJobTask(&next, model.DramaJobRunning, task.ID); err != nil {
		if errors.Is(err, repository.ErrDramaJobChanged) {
			return true, nil
		}
		return false, &dramaSyncDeferred{err: err}
	}
	*job = next
	return true, nil
}

func retryableDramaTextFailure(task *model.Task, call model.ApiCallLog) bool {
	if isDramaContentPolicyFailure(task, call) {
		return false
	}
	if call.Status == model.ApiCallStatusFailed {
		reason := agentModelUpstreamReason(call.StatusCode, call.ErrorCode)
		if call.ProviderStatus == "cancelled" || reason == agentModelFailurePermanent {
			return false
		}
		if reason == agentModelFailureTransient || reason == agentModelFailureTimeout ||
			call.StatusCode == 429 || call.StatusCode >= 500 ||
			call.ErrorCode == string(ReasonUpstreamDNSFailed) || call.ErrorCode == "task_failed" {
			return true
		}
	}
	lower := strings.ToLower(task.Error)
	return strings.Contains(lower, "429") || strings.Contains(lower, "502") || strings.Contains(lower, "503") ||
		strings.Contains(lower, "504") || strings.Contains(lower, "524") || strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "eof") || strings.Contains(task.Error, "流式文本接口没有返回内容")
}

func setDramaPayloadBool(raw, key string, value bool) string {
	payload := map[string]any{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			return raw
		}
	}
	payload[key] = value
	encoded, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return string(encoded)
}

// 回执不明或产物已生成时沿用原单核对和保存，只有已知失败的生成才开下一次尝试。
func (r *dramaRun) scheduleMediaRetry(job *model.DramaJob, task *model.Task) (bool, error) {
	if (job.Kind != model.DramaJobCastImage && job.Kind != model.DramaJobSegmentVideo) || task.Status != model.TaskStatusFailed || task.MediaRecoveryJSON != "" {
		return false, nil
	}
	if id, err := dramaTaskResource(task); err != nil {
		return true, r.failJob(job, firstNonEmpty(task.Error, "生成失败")+"，"+err.Error())
	} else if id != "" {
		return false, nil
	}
	call, err := r.s.repo.LatestAPICallForTask(task.ID)
	if err != nil {
		return false, &dramaSyncDeferred{err: err}
	}
	// 内容安全拦截：开启自动合规润色时先尝试安全改写，不直接判死。
	if handled, rwErr := r.scheduleSafeRewrite(job, task, call); rwErr != nil || handled {
		return handled, rwErr
	}
	limit := job.RetryLimit
	if limit == 0 {
		limit = r.settings.MediaRetries
	}
	if job.AutoRetry >= limit {
		return false, nil
	}
	if !retryableDramaMediaFailure(task, call) {
		return false, nil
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
	due := time.Now().Add(dramaMediaRetryDelay(job.AutoRetry))
	next.AutoRetry, next.RetryLimit, next.NextRetryAt = job.AutoRetry+1, limit, &due
	next.Status, next.TaskID, next.Error = model.DramaJobQueued, "", task.Error
	next.Attempt++
	if next.AutoRetry >= 2 && (r.settings.AutoFallbackModel || !r.settings.FallbackModels.forCapability(map[string]string{model.DramaJobCastImage: "image", model.DramaJobSegmentVideo: "video"}[job.Kind]).Empty()) {
		payload.UseFallbackModel = true
		if encoded, encErr := json.Marshal(payload); encErr == nil {
			next.PayloadJSON = string(encoded)
		}
	}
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
	// 供应商可能同时返回 failed 和明确的内容拒绝码。原样重提不能修正输入。
	switch strings.ToLower(strings.TrimSpace(call.ErrorCode)) {
	case "task_cancelled", "content_policy", "content_policy_violation", "sensitive_words_detected", "safety", "content_filter":
		return false
	}
	reason := agentModelUpstreamReason(call.StatusCode, call.ErrorCode)
	if call.ProviderStatus == "cancelled" || reason == agentModelFailurePermanent {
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
	return reason == agentModelFailureTransient || reason == agentModelFailureTimeout || call.StatusCode == 0 && call.ErrorCode == string(ReasonUpstreamDNSFailed)
}
