package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"

	"gorm.io/gorm"
)

// submitSegmentPrompt 让文本模型按镜头表把一个剧情段写成完整视频提示词。
func (r *dramaRun) submitSegmentPrompt(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	segment, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	var payload dramaRevisionPayload
	if job.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return nil, false, dramaReject(err)
		}
		if (job.Attempt > 0 || payload.Rewrite != nil || reading != nil) && payload.Revision != segment.Revision {
			return nil, true, nil
		}
		if payload.Revision != segment.Revision {
			payload.PreviousWork = nil
		}
	}
	payload.Revision = segment.Revision
	initial, _ := json.Marshal(payload)
	job.PayloadJSON = string(initial)
	if segment.PromptStatus != "" && !(payload.Rewrite != nil && segment.PromptStatus == model.DramaMediaQueued) && !(reading != nil && segment.PromptStatus == model.DramaMediaRunning) {
		return nil, true, nil
	}
	shots, err := r.s.repo.DramaShots(segment.EpisodeID)
	if err != nil {
		return nil, false, err
	}
	castByID := make(map[string]model.DramaCast, len(r.casts))
	for _, cast := range r.casts {
		castByID[cast.ID] = cast
	}
	rows, err := r.s.repo.DramaSegments(segment.EpisodeID)
	if err != nil {
		return nil, false, err
	}
	drafts := buildDramaSegmentDrafts(r.settings, r.meta, shots, castByID, rows)
	for position, draft := range drafts {
		if draft.view.Index != segment.SegmentIndex {
			continue
		}
		previous := ""
		if position > 0 && !draft.input.NewScene {
			priorShots := drafts[position-1].input.Shots
			previous = priorShots[len(priorShots)-1].ContinuityRecord()
		}
		profile, err := r.s.dramaVideoProfile(segmentVideoChoice(*segment, r.settings.Models.Video))
		if err != nil {
			return nil, false, dramaReject(err)
		}
		if draft.view.DurationMs > int64(profile.maxSeconds())*1000 {
			return nil, false, dramaReject(errors.New("剧情段时长超过所选模型上限"))
		}
		episode, err := r.s.repo.DramaEpisode(r.project.ID, segment.EpisodeID)
		if err != nil {
			return nil, false, err
		}
		draft.passthrough = episode.Passthrough
		seconds, err := draft.requestSeconds(r.settings, profile.Durations)
		if err != nil {
			return nil, false, dramaReject(err)
		}
		draft.input.TrailingHandleMs = int64(seconds)*1000 - draft.view.DurationMs
		payload.ContentDurationMs = 0
		if draft.input.TrailingHandleMs > 0 {
			payload.ContentDurationMs = draft.view.DurationMs
		}
		preview, err := r.segmentPromptPreview(draft, segment, rows, castByID)
		if err != nil {
			return nil, false, err
		}
		draft.input = segmentPromptInputWithAvailableReferences(draft.input, preview)
		draft.input.GenerateAudio = preview.GenerateAudio
		draft.input.FirstFrame = !preview.TailFrameAsReference && (preview.FirstFramePending || preview.FirstFrameResourceID != "")
		draft.input.TailFrameAsReference = preview.TailFrameAsReference
		maxChars, err := segmentPromptBudget(profile, preview)
		if err != nil {
			return nil, false, dramaReject(err)
		}
		// 文本模型数字数常常超出要求，写作目标比硬上限再留一成；硬上限在结果回写时校验。
		draft.input.MaxChars = maxChars * 9 / 10
		payload.Seconds, payload.MaxChars, payload.Condensed = seconds, maxChars, 0
		encoded, _ := json.Marshal(payload)
		job.PayloadJSON = string(encoded)
		modelChoice, skillRef := r.settings.Models.textFor(DramaStepPrompt), r.settings.PromptSkill
		if payload.Rewrite != nil {
			modelChoice, skillRef = payload.Rewrite.Prompt.Model, payload.Rewrite.Prompt.Skill
		}
		method, err := r.writingMethod(modelChoice, skillRef, DramaStepPrompt, "视频提示词", &profile, reading)
		if err != nil {
			return nil, false, dramaReject(err)
		}
		video := segmentVideoChoice(*segment, r.settings.Models.Video)
		method.focus = fmt.Sprintf("《%s》第 %d 段，%d 秒，共 %d 镜，视频模型 %s，运镜动感 %d/10。%s", draft.input.Title, draft.input.Index+1, seconds, len(draft.input.Shots), firstNonEmpty(video.Label, video.ModelKey, video.LogicalModelID), draft.input.CameraMotion, production.SegmentSoundDirection(draft.input.GenerateAudio, draft.input.SoundMode))
		prompt := production.SegmentWriterPrompt(draft.input, previous, method.promptSkill())
		if job.Attempt > 0 {
			prompt += "\n上次输出为空或正文过短。请根据本段镜头和对白，重新输出完整可用的视频提示词正文。"
		}
		task, err := r.createWritingTask(job, method, prompt, production.SegmentWriterSystemPrompt())
		return task, false, dramaReject(err)
	}
	return nil, true, nil
}

// dramaPromptCondenseAttempts 是段提示词超出视频模型上限时自动精简的次数上限。
const dramaPromptCondenseAttempts = 2

// dramaMinPromptBudget 是段提示词正文至少要有的字符数；参考图说明占掉太多时直接报错，不写一段注定被拒的提示词。
const dramaMinPromptBudget = 300

const dramaMaxSegmentPromptRunes = 12000

func (r *dramaRun) segmentPromptPreview(draft dramaSegmentDraft, segment *model.DramaSegment, rows []model.DramaSegment, casts map[string]model.DramaCast) (DramaSegmentRequest, error) {
	var previous *model.DramaSegment
	for i := range rows {
		if rows[i].ID == segment.ID && i > 0 && !r.settings.parallelVideo() {
			previous = &rows[i-1]
		}
	}
	var resourceErr error
	preparation := dramaSegmentPreparation{videoProfile: r.s.dramaVideoProfile, resource: func(id string) (*model.Resource, error) {
		resource, err := r.s.repo.Resource(id)
		if err != nil {
			resourceErr = err
		}
		return resource, err
	}, speakerIndex: dramaSpeakerIndex(casts)}
	request, _, _, err := preparation.prepare(r.settings, draft, *segment, previous, casts)
	if err == nil {
		return request, nil
	}
	// 资源查询等瞬时错误不会在提交视频时重现，不能据此清空参考图编号后继续撰写。
	if resourceErr != nil {
		return request, resourceErr
	}
	// 确定性预演失败（如画幅不符）不阻止撰写：提交视频时会报出同一原因，届时也会再核对一次字数。
	request.Warning = err.Error()
	return request, nil
}

// segmentPromptInputWithAvailableReferences keeps the logical labels that will
// actually be sent with the video request. Other assets remain available as
// text context without giving the text model a reference number it cannot use.
func segmentPromptInputWithAvailableReferences(input production.SegmentPromptInput, request DramaSegmentRequest) production.SegmentPromptInput {
	sent := make(map[string]bool, len(request.References))
	for _, reference := range request.References {
		sent[reference.Label] = reference.Sent
	}
	input.References = slices.Clone(input.References)
	for index := range input.References {
		label := input.References[index].Label
		input.References[index].AttachmentOnly = request.ReferenceAttachmentsOnly && label != "" && sent[label]
		if !sent[label] || request.ReferenceAttachmentsOnly {
			input.References[index].Label = ""
		}
	}
	return input
}

// segmentPromptBudget 取制作台正文上限与模型扣除参考图说明后的可用字数中的较小值。
func segmentPromptBudget(profile dramaVideoProfile, request DramaSegmentRequest) (int, error) {
	if profile.PromptMaxChars <= 0 {
		return dramaMaxSegmentPromptRunes, nil
	}
	header := utf8.RuneCountInString(request.Header)
	budget := profile.PromptMaxChars - header - 2
	if budget < dramaMinPromptBudget {
		return 0, fmt.Errorf("开头的参考图说明占用 %d 个字符，所选视频模型的提示词上限只有 %d 个字符，放不下本段正文；请减少本段参考图，或换用提示词上限更大的视频模型", header, profile.PromptMaxChars)
	}
	return min(budget, dramaMaxSegmentPromptRunes), nil
}

func (r *dramaRun) applySegmentPrompt(job *model.DramaJob, task *model.Task) error {
	current, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errDramaTargetRemoved
	}
	if err != nil {
		return err
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return &dramaResultIssue{message: "读取提示词任务版本失败：" + err.Error()}
	}
	if current.Revision != payload.Revision {
		return nil
	}
	text, err := dramaTaskText(task)
	if err != nil {
		return &dramaTextOutputIssue{message: err.Error()}
	}
	prompt := production.CleanWrittenPrompt(text)
	if prompt == "" {
		return &dramaTextOutputIssue{message: "模型没有返回可用的视频提示词"}
	}
	if payload.MaxChars <= 0 || payload.MaxChars > dramaMaxSegmentPromptRunes {
		payload.MaxChars = dramaMaxSegmentPromptRunes
	}
	fields := map[string]any{"video_prompt": prompt, "prompt_seconds": payload.Seconds, "prompt_content_duration_ms": production.ConfirmedSegmentEditPoint(prompt, payload.ContentDurationMs)}
	chars := utf8.RuneCountInString(prompt)
	if chars > payload.MaxChars {
		if payload.Condensed < dramaPromptCondenseAttempts {
			return r.condenseSegmentPrompt(job, payload, prompt)
		}
		// 自动精简后仍超长：保存这一版供手动精简，本段标记失败；不截断，也不提交注定被拒的视频。
		if _, err := r.s.repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, fields); err != nil {
			return err
		}
		return &dramaTextOutputIssue{message: fmt.Sprintf("视频提示词 %d 个字符，自动精简 %d 次后仍超过本段上限 %d 个字符，请手动精简或重新撰写", chars, payload.Condensed, payload.MaxChars), condenseExhausted: true}
	}
	fields["prompt_status"], fields["prompt_error"] = model.DramaMediaReady, ""
	if strings.TrimSpace(current.VideoPromptOverride) != "" {
		fields["prompt_status"] = model.DramaPromptReview
		fields["prompt_error"] = "AI 新稿已生成，原手写内容仍保留。可采用 AI 版本，或核对后确认使用当前提示词。"
	} else {
		shots, err := r.s.repo.DramaShots(current.EpisodeID)
		if err != nil {
			return err
		}
		var segmentShots []production.SegmentShot
		for _, shot := range shots {
			if shot.SegmentIndex == current.SegmentIndex {
				segmentShots = append(segmentShots, production.SegmentShot{Speaker: shot.Speaker, Dialogue: shot.Dialogue})
			}
		}
		if issue := production.SegmentDialogueIssue(segmentShots, prompt); issue != "" {
			fields["prompt_status"] = model.DramaPromptConflict
			fields["prompt_error"] = issue + "。新稿已保留，请核对后保存，或重新撰写本段。"
		} else if chars < 50 {
			fields["prompt_status"] = model.DramaPromptReview
			fields["prompt_error"] = "模型返回的视频提示词较短，请核对后采用或重新撰写本段"
		}
	}
	if payload.Rewrite == nil {
		_, err = r.s.repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, fields)
		return err
	}
	return r.s.repo.ApplyDramaRewritePrompt(job.ProjectID, job.EpisodeID, job.ShotID, payload.Revision, fields)
}

// condenseSegmentPrompt 让文本模型把超长的段提示词精简到上限内。同一作业换成精简任务继续运行，
// 撰写状态保持“撰写中”，精简结果回写时按同一上限再校验一次。
func (r *dramaRun) condenseSegmentPrompt(job *model.DramaJob, payload dramaRevisionPayload, prompt string) error {
	payload.Condensed++
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	next := *job
	next.PayloadJSON = string(encoded)
	modelChoice := r.settings.Models.textFor(DramaStepPrompt)
	if payload.Rewrite != nil {
		modelChoice = payload.Rewrite.Prompt.Model
	}
	_, err = r.submitTextContinuation(job, &next, modelChoice, production.SegmentCondensePrompt(prompt, payload.MaxChars), r.textInput(job, production.SegmentCondenseSystemPrompt(), DramaStepPrompt))
	return err
}
