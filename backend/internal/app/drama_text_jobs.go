package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// dramaTextOutputIssue 表示文本模型已经返回结果，但结构化解析、分镜或段提示词需要修复或重新生成。
type dramaTextOutputIssue struct {
	message           string
	rawText           string
	jsonMalformed     bool
	condenseExhausted bool
	timingConflict    bool
}

func (e *dramaTextOutputIssue) Error() string { return e.message }

func (r *dramaRun) resolveInvalidTextOutput(job *model.DramaJob, issue *dramaTextOutputIssue) error {
	// 第一阶段自愈：若原输出含有效文本但 JSON 格式受损，先在同作业内走一次轻量 AI JSON 格式化修复，不浪费已生成剧情。
	if continued, err := r.repairInvalidJSONOutput(job, issue); err != nil || continued {
		return err
	}

	switch job.Kind {
	case model.DramaJobBible, model.DramaJobCastExtract, model.DramaJobPlan:
		return r.resolveInvalidStructuredText(job, issue)
	}

	var payload dramaRevisionPayload
	if strings.TrimSpace(job.PayloadJSON) != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return r.failJob(job, "读取文本作业版本失败："+err.Error())
		}
	}
	next := *job
	retainScript := job.Kind == model.DramaJobScript && (payload.TimingFailed || issue.timingConflict)
	if retainScript {
		payload.TimingFailed = true
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		next.PayloadJSON = string(encoded)
	} else {
		next.TaskID = ""
	}
	rewriteLimit := dramaPromptAutoRewriteLimit
	if job.Kind == model.DramaJobScript && issue.jsonMalformed {
		rewriteLimit = dramaJSONAutoRewriteLimit
	}
	if !retainScript && job.Attempt < rewriteLimit && !issue.condenseExhausted {
		next.Status, next.Error, next.StartedAt, next.FinishedAt = model.DramaJobQueued, "", nil, nil
		next.Attempt++
		payload.JSONRepaired = 0
		payload.ForceThinkingOff = true
		payload.UseFallbackModel = payload.UseFallbackModel || r.settings.AutoFallbackModel || !r.settings.FallbackModels.Text.Empty()
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		next.PayloadJSON = string(encoded)
		recordDramaAttempt(&next, "", dramaAttemptAutoRewrite, issue.message, 0)
	} else {
		now := time.Now()
		next.Status, next.Error, next.FinishedAt = model.DramaJobFailed, issue.message, &now
		if job.Attempt > 0 && !retainScript {
			next.Error = "自动重写后仍未通过：" + issue.message
		}
	}
	var err error
	if job.Kind == model.DramaJobScript {
		err = r.s.repo.WithDramaEpisodeRevision(job.ProjectID, job.EpisodeID, payload.Revision, func(repo *repository.Repository) error {
			if err := repo.BindDramaJobTask(&next, job.Status, job.TaskID); err != nil {
				return err
			}
			if next.Status == model.DramaJobFailed {
				_, err := repo.UpdateDramaEpisodeIfRevision(job.EpisodeID, payload.Revision, map[string]any{"error": truncateRunes(next.Error, 300)})
				return err
			}
			return nil
		})
	} else {
		err = r.s.repo.ResolveInvalidDramaPrompt(&next, job.TaskID, payload.Revision)
	}
	if errors.Is(err, repository.ErrDramaSegmentChanged) || errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) {
		return r.cancelObsoleteJob(job)
	}
	if err != nil {
		return &dramaSyncDeferred{err: err}
	}
	*job = next
	return nil
}

func (r *dramaRun) resolveInvalidStructuredText(job *model.DramaJob, issue *dramaTextOutputIssue) error {
	var payload dramaTextJobPayload
	if job.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return r.failJob(job, "读取文本作业参数失败："+err.Error())
		}
	}
	next := *job
	if job.Attempt < dramaJSONAutoRewriteLimit {
		next.Status, next.TaskID, next.Error, next.StartedAt, next.FinishedAt = model.DramaJobQueued, "", "", nil, nil
		next.Attempt++
		payload.InvalidOutput = truncateRunes(issue.message, 400)
		payload.JSONRepaired = 0
		payload.ForceThinkingOff = true
		payload.UseFallbackModel = payload.UseFallbackModel || r.settings.AutoFallbackModel || !r.settings.FallbackModels.Text.Empty()
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		next.PayloadJSON = string(encoded)
		recordDramaAttempt(&next, "", dramaAttemptAutoRewrite, issue.message, 0)
	} else {
		switch job.Kind {
		case model.DramaJobCastExtract:
			// 补充外貌不影响已生成的剧本。保留未补全诊断，让其余段继续推进。
			now := time.Now()
			next.Status, next.FinishedAt, next.Error = model.DramaJobSucceeded, &now, ""
			recordDramaAttempt(&next, "", "degraded", "新设定外观自动补全未通过，已跳过并继续本集制作", 0)
		case model.DramaJobPlan:
			return r.failJob(job, "分集规划未通过，请核对原文后重试分集："+issue.message)
		default:
			return r.failJob(job, issue.message)
		}
	}
	if err := r.s.repo.BindDramaJobTask(&next, job.Status, job.TaskID); err != nil {
		return &dramaSyncDeferred{err: err}
	}
	*job = next
	return nil
}

func dramaTaskText(task *model.Task) (string, error) {
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil {
		return "", fmt.Errorf("模型任务结果格式错误：%w", err)
	}
	if strings.TrimSpace(result.Text) == "" {
		return "", errors.New("模型没有返回文本结果")
	}
	return result.Text, nil
}

func (r *dramaRun) applyBible(task *model.Task) error {
	text, err := dramaTaskText(task)
	if err != nil {
		return &dramaTextOutputIssue{message: err.Error(), rawText: text}
	}
	bible, err := production.ParseBible(text)
	if err != nil {
		return &dramaTextOutputIssue{message: "作品圣经解析失败：" + err.Error(), rawText: text, jsonMalformed: true}
	}
	existing, err := r.s.repo.DramaCasts(r.project.ID)
	if err != nil {
		return err
	}
	// 提前手动创建或跨季导入的设定不能阻止本季提取其余素材；同类型同名只补缺失项。
	// 重名角色存在歧义时保留现状，不把模型提取的造型挂到任意一条角色上。
	byName := map[string][]model.DramaCast{}
	lookNames, lookCounts := map[string]map[string]bool{}, map[string]int{}
	positions := map[string]int{}
	for _, cast := range existing {
		if cast.ParentID == "" {
			key := cast.Kind + "|" + production.NormalizeName(cast.Name)
			byName[key] = append(byName[key], cast)
			positions[cast.Kind] = max(positions[cast.Kind], cast.Position+1)
		} else {
			if lookNames[cast.ParentID] == nil {
				lookNames[cast.ParentID] = map[string]bool{}
			}
			lookNames[cast.ParentID][production.NormalizeName(cast.LookName)] = true
			lookCounts[cast.ParentID]++
		}
	}
	now := time.Now()
	casts := make([]model.DramaCast, 0, len(bible.Characters)+len(bible.Props)+len(bible.Scenes))
	addBase := func(cast model.DramaCast) model.DramaCast {
		cast.Position = positions[cast.Kind]
		positions[cast.Kind]++
		casts = append(casts, cast)
		key := cast.Kind + "|" + production.NormalizeName(cast.Name)
		byName[key] = append(byName[key], cast)
		return cast
	}
	for index, character := range bible.Characters {
		name := truncateRunes(character.Name, 60)
		matches := byName["character|"+production.NormalizeName(name)]
		if len(matches) > 1 {
			continue
		}
		var base model.DramaCast
		if len(matches) == 1 {
			base = matches[0]
		} else {
			base = addBase(model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "character", Name: name, AliasesJSON: encodeStringList(character.Aliases), Role: truncateRunes(character.Role, 60), Description: truncateRunes(character.Description, 1000), Appearance: truncateRunes(dramaCharacterAppearance(character), 1000), VoiceInstructions: truncateRunes(dramaCharacterVoice(character), 500), Importance: len(bible.Characters) - index, CreatedAt: now, UpdatedAt: now})
		}
		if lookNames[base.ID] == nil {
			lookNames[base.ID] = map[string]bool{}
		}
		for _, look := range character.Looks {
			key := production.NormalizeName(look.Name)
			if lookNames[base.ID][key] || lookCounts[base.ID] >= production.MaxCharacterLooks {
				continue
			}
			lookCounts[base.ID]++
			lookNames[base.ID][key] = true
			casts = append(casts, model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "character", ParentID: base.ID, Name: base.Name, LookName: truncateRunes(look.Name, 60), Appearance: truncateRunes(look.Appearance, 1000), LookFromChapter: int(look.FromChapter), LookToChapter: int(look.ToChapter), Position: base.Position*100 + lookCounts[base.ID], CreatedAt: now, UpdatedAt: now})
		}
	}
	for _, prop := range bible.Props {
		name := truncateRunes(prop.Name, 60)
		if len(byName["prop|"+production.NormalizeName(name)]) == 0 {
			addBase(model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "prop", Name: name, AliasesJSON: "[]", Description: truncateRunes(prop.Description, 1000), Appearance: truncateRunes(prop.Appearance, 1000), CreatedAt: now, UpdatedAt: now})
		}
	}
	for _, scene := range bible.Scenes {
		name := truncateRunes(scene.Name, 60)
		if len(byName["scene|"+production.NormalizeName(name)]) == 0 {
			addBase(model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "scene", Name: name, AliasesJSON: "[]", Description: truncateRunes(scene.Description, 1000), Appearance: truncateRunes(scene.Appearance, 1000), CreatedAt: now, UpdatedAt: now})
		}
	}
	if err := r.s.repo.CreateDramaCasts(casts); err != nil {
		return err
	}
	meta, _ := json.Marshal(dramaBibleMeta{WorldAnchor: bible.WorldAnchor, Logline: bible.Logline, Tone: bible.Tone, VisualRules: bible.VisualRules})
	r.production.BibleJSON = string(meta)
	r.meta = parseDramaBibleMeta(string(meta))
	r.production.Stage = model.DramaStageProduce
	return nil
}

func nonEmpty(values ...string) []string {
	result := []string{}
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}

func (r *dramaRun) applyPlan(job *model.DramaJob, task *model.Task) error {
	var payload dramaTextJobPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return &dramaResultIssue{message: "读取分集作业参数失败：" + err.Error()}
	}
	if payload.Start != r.production.PlanCursor {
		// 游标已被其他回写推进，本次结果作废。
		return nil
	}
	chapters, err := r.s.repo.DramaChapterSummaries(r.project.ID)
	if err != nil {
		return err
	}
	if payload.End > len(chapters) {
		payload.End = len(chapters)
	}
	if payload.Start < 0 || payload.End <= payload.Start {
		return &dramaResultIssue{message: "分集批次已无对应章节，请核对原文"}
	}
	batchIDs := make([]string, 0, payload.End-payload.Start)
	for _, chapter := range chapters[payload.Start:payload.End] {
		batchIDs = append(batchIDs, chapter.ID)
	}
	batch, err := r.loadChapters(batchIDs)
	if err != nil {
		return err
	}
	chapterIDs := make(map[int]string, len(batch))
	for _, chapter := range batch {
		chapterIDs[chapter.Index] = chapter.ID
	}
	var planned []production.PlannedEpisode
	text, err := dramaTaskText(task)
	if err == nil {
		planned, err = production.ParsePlan(text, batch)
	}
	if err != nil {
		payload.InvalidOutput = truncateRunes(err.Error(), 400)
		encoded, encodeErr := json.Marshal(payload)
		if encodeErr != nil {
			return encodeErr
		}
		job.PayloadJSON = string(encoded)
		// 语义级的跨集取材窗口冲突（sourceWindows）保留原行为供核对原文后显式重试；
		// 模型返回非 JSON 或空文本等格式抽风则进入自动修复/重写，不直接暂停整剧。
		if strings.Contains(err.Error(), "sourceWindows") {
			return &dramaResultIssue{message: "分集规划未通过，请核对原文后重试分集：" + payload.InvalidOutput}
		}
		return &dramaTextOutputIssue{message: err.Error(), rawText: text, jsonMalformed: errors.Is(err, production.ErrNoJSON)}
	}
	next, err := r.s.repo.MaxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return err
	}
	now := time.Now()
	episodes := make([]model.DramaEpisode, 0, len(planned))
	for _, item := range planned {
		next++
		ids := make([]string, 0, len(item.Chapters))
		for _, index := range item.Chapters {
			ids = append(ids, chapterIDs[index])
		}
		episode := model.DramaEpisode{ID: newID(), ProjectID: r.project.ID, Number: next, Title: truncateRunes(item.Title, 60), Synopsis: truncateRunes(item.Synopsis, 1000), Hook: truncateRunes(item.Hook, 300), Cliffhanger: truncateRunes(item.Cliffhanger, 300), ChapterIDsJSON: encodeStringList(ids), SourceFormat: model.DramaSourceNovel, Stage: model.DramaEpisodeQueued, Revision: 1, CreatedAt: now, UpdatedAt: now}
		episode.Warning = strings.Join(item.Warnings, "；")
		if len(item.SourceWindows) > 0 {
			byID := make(map[string]production.SourceWindow, len(item.SourceWindows))
			for number, window := range item.SourceWindows {
				byID[chapterIDs[number]] = window
			}
			encoded, err := json.Marshal(byID)
			if err != nil {
				return err
			}
			episode.SourceWindowsJSON = string(encoded)
		}
		episodes = append(episodes, episode)
	}
	return r.appendEpisodes(episodes, payload.End, len(chapters))
}

// groupRemainingChapters 把尚未分集的章节按“每 N 章一集”直接建集，写入与模型规划同一游标 CAS。
func (r *dramaRun) groupRemainingChapters(chapters []model.ProjectUnit) error {
	next, err := r.s.repo.MaxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return err
	}
	episodes, err := groupDramaChapterEpisodes(r.project.ID, next+1, chapters[r.production.PlanCursor:], r.settings.ChaptersPerEpisode, model.DramaSourceNovel, time.Now())
	if err != nil {
		r.production.Status, r.production.PauseReason = model.DramaStatusPaused, "分集失败："+err.Error()
		return nil
	}
	return r.appendEpisodes(episodes, len(chapters), len(chapters))
}

func (r *dramaRun) appendEpisodes(episodes []model.DramaEpisode, end, total int) error {
	next := *r.production
	next.PlanCursor, next.PlanDone = end, end >= total
	if err := r.s.repo.AppendDramaEpisodes(&next, episodes, r.production.PlanCursor); err != nil {
		return err
	}
	r.production.PlanCursor, r.production.PlanDone = next.PlanCursor, next.PlanDone
	return nil
}

// textInput 让上游以流式返回：剧本与分镜这类长输出在非流式下要等全部写完才回第一个字节，
// 中转站前的网关（如 Cloudflare 约 100 秒无响应）会先断开并报 524；流式边写边回，连接一直有数据。
// 结果仍在流结束后整段写入任务结果，模型声明不支持流式时由执行层改走非流式。
func (r *dramaRun) textInput(job *model.DramaJob, systemPrompt string, step string) map[string]any {
	return r.textInputWithOptions(job, systemPrompt, step, "", 0, false)
}

func (r *dramaRun) textInputJSON(job *model.DramaJob, systemPrompt string, step string, maxOutputTokens int, forceThinkingOff bool) map[string]any {
	return r.textInputWithOptions(job, systemPrompt, step, "json_object", maxOutputTokens, forceThinkingOff)
}

func (r *dramaRun) textInputWithOptions(job *model.DramaJob, systemPrompt string, step string, responseFormat string, maxOutputTokens int, forceThinkingOff bool) map[string]any {
	level := r.settings.TextThinking.levelFor(step)
	if forceThinkingOff {
		level = "off"
	}
	textOptions := map[string]any{"stream": true, "thinkingLevel": level}
	if responseFormat != "" {
		textOptions["responseFormat"] = responseFormat
	}
	if maxOutputTokens > 0 {
		textOptions["maxOutputTokens"] = maxOutputTokens
	}
	return map[string]any{
		"config":      map[string]any{"systemPrompt": systemPrompt},
		"textOptions": textOptions,
		"metadata":    r.metadata(job),
	}
}

func (r *dramaRun) loadChapters(ids []string) ([]production.Chapter, error) {
	var units []model.ProjectUnit
	var err error
	if ids == nil {
		units, err = r.s.repo.DramaChapters(r.project.ID)
	} else {
		units, err = r.s.repo.DramaChaptersByIDs(r.project.ID, ids)
	}
	if err != nil {
		return nil, err
	}
	return dramaSourceChapters(units), nil
}

func dramaSourceChapters(units []model.ProjectUnit) []production.Chapter {
	chapters := make([]production.Chapter, 0, len(units))
	for _, unit := range units {
		chapters = append(chapters, production.Chapter{ID: unit.ID, Index: unit.Position + 1, Title: unit.Title, Text: unit.SourceText})
	}
	return chapters
}

func (r *dramaRun) submitBible(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	chapters, err := r.loadChapters(nil)
	if err != nil {
		return nil, false, err
	}
	var payload dramaTextJobPayload
	if strings.TrimSpace(job.PayloadJSON) != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return nil, false, dramaReject(err)
		}
	}
	choice := r.settings.Models.textFor(DramaStepBible)
	if fallback, switched := r.resolveDramaFallbackModel("text", choice, payload.UseFallbackModel); switched {
		choice = fallback
	}
	method, err := r.writingMethod(choice, r.settings.BibleSkill, DramaStepBible, "资产提取", nil, reading)
	if err != nil {
		return nil, false, dramaReject(err)
	}
	method.jsonOutput = true
	method.maxOutputTokens = 16384
	method.forceThinkingOff = payload.ForceThinkingOff
	if len(chapters) > 0 {
		method.focus = fmt.Sprintf("从《%s》到《%s》共 %d 章提取角色、造型、道具与场景。作品画风《%s》。", chapters[0].Title, chapters[len(chapters)-1].Title, len(chapters), r.settings.StyleName)
	}
	prompt := production.BiblePrompt(r.project.Name, r.settings.Settings, chapters, dramaBibleSampleRunes, method.promptSkill())
	if payload.InvalidOutput != "" {
		prompt += "\n【上次输出未通过校验，请纠正】\n" + payload.InvalidOutput + "\n请严格输出一个合法、完整的 JSON 对象，不附带额外说明。"
	}
	if notes := strings.TrimSpace(r.settings.WorldNotes); notes != "" {
		prompt = "【作者指定的作品世界锚卡】\n" + notes + "\n本卡优先于画风和推测。\n" + prompt
	}
	task, err := r.createWritingTask(job, method, prompt, production.BibleSystemPrompt())
	return task, false, dramaReject(err)
}

func (r *dramaRun) bibleSummary() string {
	var b strings.Builder
	if direction := r.settings.worldDirection(r.meta); direction != "" {
		b.WriteString("世界锚卡：" + direction + "\n")
	}
	if r.meta.Logline != "" {
		b.WriteString("卖点：" + r.meta.Logline + "\n")
	}
	if r.meta.Tone != "" {
		b.WriteString("基调：" + r.meta.Tone + "\n")
	}
	b.WriteString(r.castSummary("character", 24, nil))
	return b.String()
}

func (r *dramaRun) castSummary(kind string, limit int, chapters []int) string {
	var b strings.Builder
	count := 0
	for _, cast := range r.casts {
		if cast.Kind != kind || cast.ParentID != "" || count >= limit {
			continue
		}
		count++
		aliases := decodeStringList(cast.AliasesJSON)
		line := "- " + cast.Name
		if len(aliases) > 0 {
			line += "（又称 " + strings.Join(aliases, "、") + "）"
		}
		if detail := firstNonEmpty(cast.Role, cast.Description); detail != "" {
			line += "：" + truncateRunes(detail, 60)
		}
		if cast.Appearance != "" && (kind != "character" || len(chapters) > 0) {
			line += " · 外观：" + truncateRunes(cast.Appearance, 100)
		}
		if kind == "character" && len(chapters) > 0 {
			if cast.VoiceInstructions != "" {
				line += " · 说话方式：" + truncateRunes(cast.VoiceInstructions, 100)
			}
			looks := dramaLooksForCharacter(r.casts, cast.ID)
			defaultLook := production.DefaultLook(dramaLookRanges(looks), chapters)
			for _, look := range looks {
				line += " · 造型：" + look.LookName
				if look.ID == defaultLook {
					line += "（本集默认）"
				}
			}
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func (r *dramaRun) submitPlan(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	var payload dramaTextJobPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return nil, false, dramaReject(err)
	}
	if payload.Start != r.production.PlanCursor {
		return nil, true, nil
	}
	chapters, err := r.loadChapters(nil)
	if err != nil {
		return nil, false, err
	}
	if payload.End > len(chapters) {
		payload.End = len(chapters)
	}
	if payload.Start < 0 || payload.End <= payload.Start {
		return nil, false, dramaReject(errors.New("分集批次已无对应章节，请核对原文"))
	}
	next, err := r.s.repo.MaxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return nil, false, err
	}
	previous := ""
	if last, err := r.s.repo.LastDramaEpisode(r.project.ID); err == nil && last != nil {
		previous = last.Cliffhanger
	}
	planChoice := r.settings.Models.textFor(DramaStepPlan)
	if fallback, switched := r.resolveDramaFallbackModel("text", planChoice, payload.UseFallbackModel); switched {
		planChoice = fallback
	}
	method, err := r.writingMethod(planChoice, r.settings.PlanSkill, DramaStepPlan, "分集规划", nil, reading)
	if err != nil {
		return nil, false, dramaReject(err)
	}
	method.jsonOutput = true
	method.maxOutputTokens = 8192
	method.forceThinkingOff = payload.ForceThinkingOff
	prompt := production.PlanPrompt(r.project.Name, r.settings.Settings, r.bibleSummary(), chapters[payload.Start:payload.End], next+1, previous, method.promptSkill())
	method.focus = fmt.Sprintf("为第 %d 至 %d 章规划分集，下一集编号 %d，目标单集 %d 秒。上集悬念：%s", payload.Start+1, payload.End, next+1, r.settings.EpisodeSeconds, dramaSkillExcerpt(previous))
	if payload.InvalidOutput != "" {
		prompt += "\n【上一版分集需要纠正】\n" + payload.InvalidOutput + "\n请按本批原文纠正取材范围，并为有意回看的内容交代用途。"
		payload.InvalidOutput = ""
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, false, err
		}
		method.writerPayload = string(encoded)
	}
	task, err := r.createWritingTask(job, method, prompt, production.PlanSystemPrompt())
	return task, false, dramaReject(err)
}

func (r *dramaRun) submitScript(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	episode, err := r.s.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, true, nil
		}
		return nil, false, err
	}
	if episode.Stage != model.DramaEpisodeScript {
		return nil, true, nil
	}
	var payload dramaRevisionPayload
	if job.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return nil, false, dramaReject(err)
		}
	}
	modelChoice, skillRef := r.settings.Models.textFor(DramaStepScript), r.settings.ScriptSkill
	if payload.Rewrite != nil {
		if payload.Revision != episode.Revision || !episode.RewriteReviewRequired {
			return nil, true, nil
		}
		modelChoice, skillRef = payload.Rewrite.Script.Model, payload.Rewrite.Script.Skill
	} else {
		if episode.RewriteReviewRequired || (reading != nil && payload.Revision != episode.Revision) {
			return nil, true, nil
		}
		payload.Revision = episode.Revision
	}
	if production.NormalizeSourceFormat(episode.SourceFormat) == production.SourceNovel {
		payload.NovelDialogueMode = r.settings.NovelDialogueMode
	} else {
		payload.NovelDialogueMode = ""
	}
	encodedPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, false, err
	}
	job.PayloadJSON = string(encodedPayload)
	chapters, err := r.loadEpisodeSources(episode)
	if err != nil {
		return nil, false, err
	}
	profile, err := r.s.dramaVideoProfile(r.settings.Models.Video)
	if err != nil {
		return nil, false, dramaReject(err)
	}
	if payload.Rewrite == nil {
		if fallback, switched := r.resolveDramaFallbackModel("text", modelChoice, payload.UseFallbackModel); switched {
			modelChoice = fallback
		}
	}
	method, err := r.writingMethod(modelChoice, skillRef, DramaStepScript, "分镜拆分", &profile, reading)
	if err != nil {
		return nil, false, dramaReject(err)
	}
	method.jsonOutput = true
	method.maxOutputTokens = 16384
	method.forceThinkingOff = payload.ForceThinkingOff
	method.focus = fmt.Sprintf("第 %d 集《%s》，目标 %d 秒，素材 %s，小说对白模式 %s，镜头节奏 %s、运镜动感 %d/10。%s", episode.Number, episode.Title, r.settings.EpisodeSeconds, episode.SourceFormat, payload.NovelDialogueMode, r.settings.Storyboard.Pacing, r.settings.Storyboard.CameraMotion, dramaSkillExcerpt(episode.Synopsis))
	chapterNumbers := make([]int, 0, len(chapters))
	for _, chapter := range chapters {
		chapterNumbers = append(chapterNumbers, chapter.Index)
	}
	prompt := production.ScriptPrompt(production.ScriptContext{
		Segment: r.settings.Storyboard.SegmentLimits(profile.Durations), VideoDurations: profile.Durations,
		Title: r.project.Name, Settings: r.settings.Settings, VisualRules: r.meta.VisualRules, WorldDirection: r.settings.worldDirection(r.meta),
		EpisodeNumber: episode.Number, EpisodeTitle: episode.Title, Synopsis: episode.Synopsis, Hook: episode.Hook, Cliffhanger: episode.Cliffhanger,
		CastSummary: r.castSummary("character", 30, chapterNumbers), PropSummary: r.castSummary("prop", 20, nil), SceneSummary: r.castSummary("scene", 20, nil), SourceChapters: chapters,
		SourceFormat: episode.SourceFormat, Skill: method.promptSkill(),
	})
	if job.Attempt > 0 {
		var attempts []DramaJobAttempt
		if err := json.Unmarshal([]byte(job.AttemptsJSON), &attempts); err != nil {
			return nil, false, dramaReject(err)
		}
		for _, attempt := range slices.Backward(attempts) {
			if attempt.Status == dramaAttemptAutoRewrite {
				prompt += "\n【上一版分镜需要纠正】\n" + attempt.Error + "\n请重新依据原文和本集大纲编排，遵守本次素材与对白规则，同时满足整集预算和视频模型的段时长。"
				break
			}
		}
	}
	task, err := r.createWritingTask(job, method, prompt, production.ScriptSystemPrompt(episode.SourceFormat, payload.NovelDialogueMode))
	return task, false, dramaReject(err)
}
