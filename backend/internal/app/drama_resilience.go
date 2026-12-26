package app

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// ===== 渠道/模型滚动健康熔断器 =====

type dramaHealthSample struct {
	at      time.Time
	success bool
}

type dramaHealthTracker struct {
	mu      sync.Mutex
	samples map[string][]dramaHealthSample
}

var globalDramaModelHealth = &dramaHealthTracker{samples: map[string][]dramaHealthSample{}}

const (
	dramaHealthWindow      = 5 * time.Minute
	dramaHealthMinFailures = 3
	dramaHealthFailRatio   = 0.6
)

func dramaHealthKey(capability string, choice DramaModelChoice) string {
	return capability + "|" + dramaChoiceCacheKey(choice)
}

func (h *dramaHealthTracker) record(capability string, choice DramaModelChoice, success bool) {
	if choice.Empty() {
		return
	}
	key := dramaHealthKey(capability, choice)
	now := time.Now()
	cutoff := now.Add(-dramaHealthWindow)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.samples == nil {
		h.samples = map[string][]dramaHealthSample{}
	}
	list := h.samples[key]
	pruned := list[:0]
	for _, sample := range list {
		if sample.at.After(cutoff) {
			pruned = append(pruned, sample)
		}
	}
	pruned = append(pruned, dramaHealthSample{at: now, success: success})
	if len(pruned) > 50 {
		pruned = pruned[len(pruned)-50:]
	}
	h.samples[key] = pruned
}

// isUnhealthy 判断某模型近 5 分钟内是否连续抽风（至少 3 次失败且失败率 >= 60%）。
func (h *dramaHealthTracker) isUnhealthy(capability string, choice DramaModelChoice) bool {
	if choice.Empty() {
		return false
	}
	key := dramaHealthKey(capability, choice)
	cutoff := time.Now().Add(-dramaHealthWindow)
	h.mu.Lock()
	defer h.mu.Unlock()
	list := h.samples[key]
	total, failures := 0, 0
	for _, sample := range list {
		if sample.at.After(cutoff) {
			total++
			if !sample.success {
				failures++
			}
		}
	}
	return failures >= dramaHealthMinFailures && total > 0 && float64(failures)/float64(total) >= dramaHealthFailRatio
}

// ===== 备用模型自动挑选 =====

// resolveDramaFallbackModel 在启用自动容灾或重试切流时，挑选一个健康的同能力备用模型。
// 优先使用作品显式配置的 FallbackModels，否则从当前用户可用目录挑选（默认跳过当前故障模型与已熔断模型）。
func (r *dramaRun) resolveDramaFallbackModel(capability string, primary DramaModelChoice, force bool) (DramaModelChoice, bool) {
	if !r.settings.AutoFallbackModel && r.settings.FallbackModels.forCapability(capability).Empty() {
		return primary, false
	}
	if !force && !globalDramaModelHealth.isUnhealthy(capability, primary) {
		return primary, false
	}
	primaryKey := dramaChoiceCacheKey(primary)

	// 1. 优先显式备用模型。
	if explicit := r.settings.FallbackModels.forCapability(capability); !explicit.Empty() && dramaChoiceCacheKey(explicit) != primaryKey {
		if !globalDramaModelHealth.isUnhealthy(capability, explicit) {
			return explicit, true
		}
	}

	// 2. 自动从用户可用目录里挑选同能力健康备选。
	if !r.settings.AutoFallbackModel {
		return primary, false
	}
	options, _, err := r.s.dramaModelOptions(r.project.UserID, capability)
	if err != nil || len(options) == 0 {
		return primary, false
	}
	for _, option := range options {
		if option.Choice.Empty() || dramaChoiceCacheKey(option.Choice) == primaryKey {
			continue
		}
		if globalDramaModelHealth.isUnhealthy(capability, option.Choice) {
			continue
		}
		if capability == "video" {
			if !dramaFallbackVideoOptionFits(option, r.settings.AspectRatio, r.settings.VideoContinuity) {
				continue
			}
		}
		return option.Choice, true
	}
	return primary, false
}

func dramaFallbackVideoOptionFits(option DramaModelOption, aspectRatio, continuity string) bool {
	if continuity != DramaContinuityParallel && !option.TailFrameChain {
		return false
	}
	if len(option.VideoRatios) > 0 {
		found := false
		for _, ratio := range option.VideoRatios {
			if ratio == aspectRatio {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// ===== 通用 JSON 自愈负载与 AI 修复 =====

type dramaTextHealPayload struct {
	CastIDs          []string `json:"castIds,omitempty"`
	InvalidOutput    string   `json:"invalidOutput,omitempty"`
	JSONRepaired     int      `json:"jsonRepaired,omitempty"`
	ForceThinkingOff bool     `json:"forceThinkingOff,omitempty"`
	UseFallbackModel bool     `json:"useFallbackModel,omitempty"`
}

func dramaSchemaHintForJob(kind string) (label string, example string) {
	switch kind {
	case model.DramaJobBible:
		return "作品圣经", `{"logline":"","tone":"","visualRules":"","eraAnchor":"","forbiddenElements":[],"allowedExceptions":[],"characters":[{"name":"","aliases":[],"role":"","gender":"","age":"","description":"","appearance":"","voice":"","looks":[]}],"props":[{"name":"","description":"","appearance":""}],"scenes":[{"name":"","description":"","appearance":""}]}`
	case model.DramaJobCastExtract:
		return "新设定补全", `{"characters":[{"name":"","aliases":[],"role":"","gender":"","age":"","description":"","appearance":"","voice":"","looks":[]}],"props":[{"name":"","description":"","appearance":""}],"scenes":[{"name":"","description":"","appearance":""}]}`
	case model.DramaJobPlan:
		return "分集规划", `{"episodes":[{"title":"","chapters":[1],"synopsis":"","hook":"","cliffhanger":""}]}`
	case model.DramaJobScript:
		return "剧本与分镜", `{"shots":[{"scene":"","characters":[],"looks":{},"props":[],"speaker":"","dialogue":"","action":"","shotSize":"","camera":"","durationSeconds":4,"transition":"cut","imagePrompt":"","videoPrompt":"","sourceQuote":""}],"cast":[]}`
	}
	return "结构化文本", `{}`
}

func dramaTextJobStep(kind string) string {
	switch kind {
	case model.DramaJobBible, model.DramaJobCastExtract:
		return DramaStepBible
	case model.DramaJobPlan:
		return DramaStepPlan
	case model.DramaJobScript:
		return DramaStepScript
	default:
		return DramaStepPrompt
	}
}

func isDramaTextJob(kind string) bool {
	switch kind {
	case model.DramaJobBible, model.DramaJobPlan, model.DramaJobScript, model.DramaJobCastExtract, model.DramaJobSegmentPrompt:
		return true
	}
	return false
}

// repairInvalidJSONOutput 在原任务已产出有效文字但 JSON 格式损坏时，发一次轻量级格式整理调用，
// 忠实保留原创作内容而不丢弃已付费的文本。
func (r *dramaRun) repairInvalidJSONOutput(job *model.DramaJob, issue *dramaTextOutputIssue) (*dramaJobContinued, error) {
	if !issue.jsonMalformed || len([]rune(strings.TrimSpace(issue.rawText))) < 60 {
		return nil, nil
	}
	if r.production.Status != model.DramaStatusRunning && !job.RunWhilePaused {
		return nil, nil
	}
	// 读取并检查是否已执行过 JSON 修复，防止死循环。
	payloadMap := map[string]any{}
	if strings.TrimSpace(job.PayloadJSON) != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payloadMap); err != nil {
			return nil, nil
		}
	}
	if repaired, _ := payloadMap["jsonRepaired"].(float64); int(repaired) >= 1 {
		return nil, nil
	}
	previousPayload := job.PayloadJSON
	payloadMap["jsonRepaired"] = 1
	encoded, err := json.Marshal(payloadMap)
	if err != nil {
		return nil, nil
	}
	job.PayloadJSON = string(encoded)

	step := dramaTextJobStep(job.Kind)
	choice := r.settings.Models.textFor(step)
	if fallback, switched := r.resolveDramaFallbackModel("text", choice, false); switched {
		choice = fallback
	}
	label, schema := dramaSchemaHintForJob(job.Kind)
	prompt := production.JSONRepairPrompt(label, schema, issue.message, issue.rawText)
	input := r.textInputJSON(job, production.JSONRepairSystemPrompt(), step, 16384, true)
	task, submitErr := r.createTaskWith(job, choice, "text", "text", prompt, input)
	if submitErr != nil {
		job.PayloadJSON = previousPayload
		return nil, nil
	}
	recordDramaAttempt(job, "", "auto_json_repair", "检测到格式异常，已自动整理输出结构", 0)
	return &dramaJobContinued{taskID: task.ID}, nil
}

// scheduleSafeRewrite 当图片/视频模型触发内容安全规范且项目开启了自动合规润色时，
// 先派发一次轻量文本润色任务，完成后自动用润色后的安全描述重提原媒体任务。
func (r *dramaRun) scheduleSafeRewrite(job *model.DramaJob, task *model.Task, call model.ApiCallLog) (bool, error) {
	if !r.settings.AutoSafeRewrite || (job.Kind != model.DramaJobCastImage && job.Kind != model.DramaJobSegmentVideo) {
		return false, nil
	}
	if !isDramaContentPolicyFailure(task, call) || strings.TrimSpace(task.Prompt) == "" {
		return false, nil
	}
	var payload dramaRevisionPayload
	if strings.TrimSpace(job.PayloadJSON) != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return false, nil
		}
	}
	if payload.SafeRewritten >= 1 || payload.SafeRewriting {
		return false, nil
	}
	choice := r.settings.Models.textFor(DramaStepPrompt)
	if choice.Empty() {
		return false, nil
	}
	mediaKind := "video"
	if job.Kind == model.DramaJobCastImage {
		mediaKind = "image"
	}
	previousPayload := job.PayloadJSON
	payload.SafeRewritten = 1
	payload.SafeRewriting = true
	encoded, err := json.Marshal(payload)
	if err != nil {
		return false, nil
	}
	job.PayloadJSON = string(encoded)
	rewritePrompt := production.SafeRewritePrompt(mediaKind, task.Prompt, firstNonEmpty(call.ErrorCode, task.Error))
	input := r.textInputWithOptions(job, production.SafeRewriteSystemPrompt(), DramaStepPrompt, "", 4096, true)
	rewriteTask, submitErr := r.createTaskWith(job, choice, "text", "text", rewritePrompt, input)
	if submitErr != nil {
		job.PayloadJSON = previousPayload
		return false, nil
	}
	recordDramaAttempt(job, "", "auto_safe_rewrite", "画面描述触发安全规范，已自动合规润色后重试", 0)
	previousTaskID := job.TaskID
	job.TaskID, job.CostMicrocredits = rewriteTask.ID, 0
	if err := r.s.repo.BindDramaJobTask(job, model.DramaJobRunning, previousTaskID); err != nil {
		return false, &dramaSyncDeferred{err: err}
	}
	return true, nil
}
