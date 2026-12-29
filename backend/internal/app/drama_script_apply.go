package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

func (r *dramaRun) applyScript(job *model.DramaJob, task *model.Task) error {
	episode, err := r.s.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errDramaTargetRemoved
	}
	if err != nil {
		return err
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return &dramaResultIssue{message: "读取分镜任务版本失败：" + err.Error()}
	}
	if episode.Stage != model.DramaEpisodeScript || episode.Revision != payload.Revision {
		return nil
	}
	// 重放时原集错误保留到分镜成功写入，期间原文仍可能被编辑。
	if payload.TimingFailed || episode.Error != "" {
		if payload.TimingFailed && production.NormalizeSourceFormat(episode.SourceFormat) != production.SourceNovel {
			return &dramaResultIssue{message: "本集素材类型已修改，无法沿用已有分镜，请确认后重新改编本集"}
		}
		unchanged, err := r.s.repo.DramaChaptersUnchangedSince(episode.ProjectID, decodeStringList(episode.ChapterIDsJSON), task.CreatedAt)
		if err != nil {
			return &dramaSyncDeferred{err: err}
		}
		if !unchanged {
			return &dramaResultIssue{message: "原文已修改，无法沿用已有分镜，请确认后重新改编本集"}
		}
	}
	text, err := dramaTaskText(task)
	if err != nil {
		return &dramaTextOutputIssue{message: err.Error(), rawText: text}
	}
	parsed, err := production.ParseScriptWithDiagnostics(text)
	if err != nil {
		return &dramaTextOutputIssue{message: "分镜脚本解析失败：" + err.Error(), rawText: text, jsonMalformed: true}
	}
	episode.NovelDialogueMode = payload.NovelDialogueMode
	if episode.NovelDialogueMode == production.NovelDialogueAdapted {
		chapters, err := r.loadEpisodeSources(episode)
		if err != nil {
			return err
		}
		texts := make([]string, len(chapters))
		for index, chapter := range chapters {
			texts[index] = chapter.Text
		}
		if _, missing := production.CheckAdaptedDialogueSources(texts, parsed.Shots); len(missing) > 0 {
			parsed.Warnings = append(parsed.Warnings, "改编台词出处待复核："+strings.Join(missing[:min(3, len(missing))], "、"))
		}
	}
	if payload.Rewrite != nil {
		payload.Rewrite.runWhilePaused = job.RunWhilePaused
	}
	return r.applyScriptShots(episode, parsed, false, payload.Rewrite)
}

// applyDirectStoryboard 用户上传的分镜能直接解析时跳过文本模型，镜头与台词原样入库。返回是否已处理。
func (r *dramaRun) applyDirectStoryboard(e *model.DramaEpisode) (bool, error) {
	if production.NormalizeSourceFormat(e.SourceFormat) != production.SourceStoryboard {
		return false, nil
	}
	chapters, err := r.loadEpisodeSources(e)
	if err != nil || len(chapters) == 0 {
		return false, err
	}
	texts := make([]string, 0, len(chapters))
	for _, chapter := range chapters {
		texts = append(texts, chapter.Text)
	}
	parse := production.ParseStoryboardSource
	if e.Passthrough {
		parse = production.ParsePassthroughStoryboard
	}
	scripted, err := parse(strings.Join(texts, "\n"))
	if err == nil {
		if scripted == nil {
			return false, nil
		}
		e.NovelDialogueMode = ""
		err = r.applyScriptShots(e, production.ScriptParseResult{Shots: scripted}, true, nil)
	} else {
		// 用户上传的分镜内容不合格是确定性错误，和模型输出的不合格结果一样展示在本集。
		err = &dramaResultIssue{message: err.Error()}
	}
	if err != nil {
		var issue *dramaResultIssue
		var textIssue *dramaTextOutputIssue
		if !errors.As(err, &issue) && !errors.As(err, &textIssue) {
			// 读库、模型配置等未分类错误不是分镜内容的问题：写进 episode.error 会让
			// advanceEpisode 的 Script 分支永久跳过本集；返回给调度器下一轮重试导入。
			return true, err
		}
		_, saveErr := r.s.repo.UpdateDramaEpisodeIfRevision(e.ID, e.Revision, map[string]any{"error": "分镜导入失败：" + err.Error()})
		return true, saveErr
	}
	return true, nil
}

// applyScriptShots 把镜头表写入本集：解析角色、道具与场景引用，按分镜规则计时并切分剧情段。
// imported 表示镜头来自用户分镜：写明的时长照写执行，只有模型写的剧本才按镜头节奏夹紧。
func (r *dramaRun) applyScriptShots(episode *model.DramaEpisode, parsed production.ScriptParseResult, imported bool, rewrite *dramaRewriteSteps) error {
	scripted, info, warnings := parsed.Shots, parsed.Episode, parsed.Warnings
	// 初次拆镜保留规划阶段的提示。重写已有镜头时用本次诊断替换旧稿提示。
	if episode.ShotCount == 0 && episode.Warning != "" {
		warnings = append([]string{episode.Warning}, warnings...)
	}
	resolver, err := r.newScriptShotResolver(episode, parsed, imported)
	if err != nil {
		return err
	}
	shots, warnings := resolver.buildShotRows(scripted, warnings)
	durations, segments, locked, err := r.scriptShotTiming(episode, scripted, imported)
	if err != nil {
		return err
	}
	total := applyScriptTiming(shots, segments, durations, locked)
	fields := dramaScriptShotFields(episode, info, warnings, len(shots), total)
	return r.saveScriptShots(episode, fields, shots, segments, resolver.created, locked, rewrite)
}

type dramaScriptShotResolver struct {
	run              *dramaRun
	episode          *model.DramaEpisode
	imported         bool
	casts            []model.DramaCast
	characters       *production.CastIndex
	props            *production.CastIndex
	scenes           *production.CastIndex
	hintByKey        map[string]production.ScriptCast
	lookHints        map[string]production.ScriptCast
	looksByCharacter map[string][]model.DramaCast
	chapterNumbers   []int
	now              time.Time
	created          []model.DramaCast
	position         int
}

func (r *dramaRun) newScriptShotResolver(episode *model.DramaEpisode, parsed production.ScriptParseResult, imported bool) (*dramaScriptShotResolver, error) {
	casts, err := r.s.repo.DramaCasts(r.project.ID)
	if err != nil {
		return nil, fmt.Errorf("load drama casts: %w", err)
	}
	// 本集对应的原著章节序号（从 1 起），用于按章节选默认造型。
	chapterNumbers, err := r.dramaEpisodeChapterNumbers(episode)
	if err != nil {
		return nil, fmt.Errorf("load episode chapter numbers: %w", err)
	}
	resolver := &dramaScriptShotResolver{
		run: r, episode: episode, imported: imported, casts: casts,
		characters: dramaKindIndex(casts, "character"), props: dramaKindIndex(casts, "prop"), scenes: dramaKindIndex(casts, "scene"),
		hintByKey: map[string]production.ScriptCast{}, lookHints: map[string]production.ScriptCast{},
		looksByCharacter: map[string][]model.DramaCast{}, chapterNumbers: chapterNumbers, now: time.Now(), position: len(casts),
	}
	for _, hint := range parsed.Cast {
		if hint.Kind == "look" {
			resolver.lookHints[production.NormalizeName(hint.Name)+"|"+production.NormalizeName(hint.Look)] = hint
			continue
		}
		resolver.hintByKey[hint.Kind+"|"+production.NormalizeName(hint.Name)] = hint
	}
	// looksByCharacter 既含作品圣经建的造型，也含本集剧本即时建的造型；按名称找本镜要用的造型行。
	for _, cast := range casts {
		if cast.Kind == "character" && cast.ParentID != "" {
			resolver.looksByCharacter[cast.ParentID] = append(resolver.looksByCharacter[cast.ParentID], cast)
		}
	}
	return resolver, nil
}

func (resolver *dramaScriptShotResolver) resolveCast(index *production.CastIndex, kind string, name string) string {
	name = strings.TrimSpace(name)
	if name == "" || production.IsNarrator(name) {
		return ""
	}
	if id, ok := index.Lookup(name); ok {
		return id
	}
	// 剧本里首次出现的人物或地点即时建档，后续集通过别名归并复用；剧本给了外观就一并写入，参考图才有依据。
	cast := model.DramaCast{ID: newID(), ProjectID: resolver.run.project.ID, Kind: kind, Name: truncateRunes(name, 60), AliasesJSON: "[]", Position: resolver.position, CreatedAt: resolver.now, UpdatedAt: resolver.now}
	if hint, ok := resolver.hintByKey[kind+"|"+production.NormalizeName(name)]; ok {
		cast.Appearance = truncateRunes(hint.Appearance, 1000)
		if kind == "character" {
			cast.VoiceInstructions = truncateRunes(hint.Voice, 500)
		}
	}
	resolver.position++
	resolver.created = append(resolver.created, cast)
	index.Add(cast.ID, cast.Name)
	return cast.ID
}

// resolveLook 为出镜角色挑出本镜造型行 ID：先看镜头指定的造型名，再看本集默认造型；
// 剧本给了新造型名（looks 里有、设定表没有）时即时建一行造型。
func (resolver *dramaScriptShotResolver) resolveLook(characterID, chosen string) string {
	if characterID == "" {
		return ""
	}
	existing := resolver.looksByCharacter[characterID]
	if id := dramaResolveShotLook(model.DramaCast{ID: characterID}, existing, chosen, resolver.chapterNumbers); id != "" {
		return id
	}
	name := strings.TrimSpace(chosen)
	if name == "" || production.IsBaseLookName(name) || len(existing) >= production.MaxCharacterLooks {
		return ""
	}
	hint, ok := resolver.lookHints[dramaLookHintKey(resolver.casts, characterID)+"|"+production.NormalizeName(name)]
	if !ok || strings.TrimSpace(hint.Appearance) == "" {
		return ""
	}
	appearanceKey := production.NormalizeName(hint.Appearance)
	for _, cast := range append(append([]model.DramaCast{}, resolver.casts...), resolver.created...) {
		if cast.ID == characterID && production.NormalizeName(cast.Appearance) == appearanceKey {
			return ""
		}
		if cast.ParentID == characterID && production.NormalizeName(cast.Appearance) == appearanceKey {
			return cast.ID
		}
	}
	look := model.DramaCast{ID: newID(), ProjectID: resolver.run.project.ID, Kind: "character", ParentID: characterID, Name: dramaCastName(resolver.casts, resolver.created, characterID), LookName: truncateRunes(name, 60), Appearance: truncateRunes(hint.Appearance, 1000), Position: resolver.position, CreatedAt: resolver.now, UpdatedAt: resolver.now}
	resolver.position++
	resolver.created = append(resolver.created, look)
	resolver.looksByCharacter[characterID] = append(resolver.looksByCharacter[characterID], look)
	return look.ID
}

func (resolver *dramaScriptShotResolver) resolveCharacters(item production.ScriptShot) (castIDs, lookIDs []string) {
	castIDs, lookIDs = []string{}, []string{}
	names := append(append([]string{}, item.Characters...), item.Speaker)
	for _, name := range names {
		id := resolver.resolveCast(resolver.characters, "character", name)
		if id == "" || containsString(castIDs, id) {
			continue
		}
		castIDs = append(castIDs, id)
		if lookID := resolver.resolveLook(id, item.Looks[strings.TrimSpace(name)]); lookID != "" && !containsString(lookIDs, lookID) {
			lookIDs = append(lookIDs, lookID)
		}
	}
	return castIDs, lookIDs
}

func (resolver *dramaScriptShotResolver) resolveProps(item production.ScriptShot) []string {
	propIDs := []string{}
	for _, name := range item.Props {
		if id := resolver.resolveCast(resolver.props, "prop", name); id != "" && !containsString(propIDs, id) {
			propIDs = append(propIDs, id)
		}
	}
	return propIDs
}

func (resolver *dramaScriptShotResolver) buildShotRows(scripted []production.ScriptShot, warnings []string) ([]model.DramaShot, []string) {
	episode := resolver.episode
	shots := make([]model.DramaShot, 0, len(scripted))
	for index, item := range scripted {
		if !resolver.imported || !episode.Passthrough {
			warnings = append(warnings, dramaScriptShotWarnings(index, item)...)
		}
		// 剧本列出的人物与道具全部挂到镜头上；每段实际发几张参考图由“每段最多参考图”和模型上限决定，人物优先。
		castIDs, lookIDs := resolver.resolveCharacters(item)
		propIDs := resolver.resolveProps(item)
		scripted[index].SceneCastID = resolver.resolveCast(resolver.scenes, "scene", item.Scene)
		shot := model.DramaShot{ID: newID(), ProjectID: resolver.run.project.ID, EpisodeID: episode.ID, Position: index, Scene: truncateRunes(item.Scene, 120), SceneCastID: scripted[index].SceneCastID, CastIDsJSON: encodeStringList(castIDs), LookCastIDsJSON: encodeStringList(lookIDs), PropIDsJSON: encodeStringList(propIDs), Speaker: truncateRunes(item.Speaker, 60), Dialogue: truncateRunes(item.Dialogue, dramaMaxDialogueRunes), Action: truncateRunes(item.Action, 1000), ShotSize: truncateRunes(item.ShotSize, 30), Camera: truncateRunes(item.Camera, 60), ImagePrompt: truncateRunes(item.ImagePrompt, 2000), VideoPrompt: truncateRunes(item.VideoPrompt, 2000), SourceQuote: truncateRunes(item.SourceQuote, 300), Transition: production.NormalizeTransition(item.Transition), CreatedAt: resolver.now, UpdatedAt: resolver.now}
		if resolver.imported && episode.Passthrough {
			shot.SourceNumber, shot.Dialogue, shot.Action = item.SourceNumber, item.Dialogue, item.Action
			shot.ImagePrompt, shot.VideoPrompt = item.ImagePrompt, item.VideoPrompt
			shot.Scene, shot.Speaker, shot.ShotSize, shot.Camera, shot.SourceQuote = item.Scene, item.Speaker, item.ShotSize, item.Camera, item.SourceQuote
		}
		shots = append(shots, shot)
	}
	return shots, warnings
}

func dramaScriptShotWarnings(index int, item production.ScriptShot) []string {
	var warnings []string
	if utf8.RuneCountInString(item.Dialogue) > dramaMaxDialogueRunes {
		warnings = append(warnings, fmt.Sprintf("第 %d 镜台词超过 %d 字，已截断", index+1, dramaMaxDialogueRunes))
	}
	if utf8.RuneCountInString(item.Action) > 1000 {
		warnings = append(warnings, fmt.Sprintf("第 %d 镜动作超过 1000 字，已截断", index+1))
	}
	if utf8.RuneCountInString(item.ImagePrompt) > 2000 {
		warnings = append(warnings, fmt.Sprintf("第 %d 镜画面提示词超过 2000 字，已截断", index+1))
	}
	if utf8.RuneCountInString(item.VideoPrompt) > 2000 {
		warnings = append(warnings, fmt.Sprintf("第 %d 镜视频提示词超过 2000 字，已截断", index+1))
	}
	return warnings
}

func (r *dramaRun) scriptShotTiming(episode *model.DramaEpisode, scripted []production.ScriptShot, imported bool) ([]int64, []production.Segment, bool, error) {
	locked := imported && episode.Passthrough
	if locked {
		durations, segments := production.PassthroughTiming(scripted)
		return durations, segments, true, nil
	}
	profile, err := r.s.dramaVideoProfile(r.settings.Models.Video)
	if err != nil {
		return nil, nil, false, fmt.Errorf("resolve drama video profile: %w", err)
	}
	durations, segments, timingErr := dramaScriptTiming(r.settings, scripted, episode.SourceFormat, imported, profile)
	if timingErr != nil {
		var modelTiming *production.EpisodeModelTimingError
		return nil, nil, false, &dramaTextOutputIssue{message: timingErr.Error(), timingConflict: errors.As(timingErr, &modelTiming)}
	}
	return durations, segments, false, nil
}

func applyScriptTiming(shots []model.DramaShot, segments []production.Segment, durations []int64, locked bool) int64 {
	var total int64
	for index, segment := range segments {
		for position := segment.Start; position < segment.End; position++ {
			shots[position].SegmentIndex = index
			if locked {
				shots[position].SegmentTitle = segment.Title
			} else {
				shots[position].SegmentTitle = truncateRunes(segment.Title, 120)
			}
			shots[position].DurationMs = durations[position]
			total += durations[position]
		}
	}
	return total
}

func dramaScriptShotFields(episode *model.DramaEpisode, info production.ScriptEpisode, warnings []string, shotCount int, total int64) map[string]any {
	fields := map[string]any{"shot_count": shotCount, "duration_ms": total, "stage": model.DramaEpisodePrompts, "error": "", "warning": strings.Join(warnings, "；"), "approved": false, "novel_dialogue_mode": episode.NovelDialogueMode}
	if strings.TrimSpace(episode.Synopsis) == "" && info.Synopsis != "" {
		fields["synopsis"] = truncateRunes(info.Synopsis, 1000)
	}
	if strings.TrimSpace(episode.Hook) == "" && info.Hook != "" {
		fields["hook"] = truncateRunes(info.Hook, 300)
	}
	if strings.TrimSpace(episode.Cliffhanger) == "" && info.Cliffhanger != "" {
		fields["cliffhanger"] = truncateRunes(info.Cliffhanger, 300)
	}
	return fields
}

func (r *dramaRun) saveScriptShots(episode *model.DramaEpisode, fields map[string]any, shots []model.DramaShot, segments []production.Segment, created []model.DramaCast, locked bool, rewrite *dramaRewriteSteps) error {
	revision := episode.Revision
	if rewrite != nil {
		fields["final_stale"] = episode.FinalResourceID != ""
		for index := range created {
			if r.assetsReleased() {
				created[index].ImageStatus = model.DramaMediaQueued
			} else {
				created[index].ImageStatus = model.DramaMediaDraft
			}
		}
	}
	var applied bool
	extract := lateAssetExtractJob(episode, created)
	err := r.s.repo.Transaction(func(repo *repository.Repository) error {
		var saveErr error
		applied, saveErr = repo.ApplyDramaScript(episode.ID, &revision, fields, shots)
		if saveErr != nil || !applied {
			return saveErr
		}
		if err := repo.CreateDramaCasts(created); err != nil {
			return fmt.Errorf("create drama casts: %w", err)
		}
		if locked {
			if err := syncPassthroughSegments(repo, episode.ID, shots, segments); err != nil {
				return err
			}
		}
		if extract != nil {
			if err := repo.CreateDramaJobs([]model.DramaJob{*extract}); err != nil {
				return fmt.Errorf("create late asset extract job: %w", err)
			}
		}
		if rewrite == nil {
			return nil
		}
		rows, err := repo.DramaSegments(episode.ID)
		if err != nil {
			return fmt.Errorf("load drama segments for rewrite: %w", err)
		}
		return queueEpisodeRewritePrompts(repo, episode, rows, rewrite)
	})
	if err == nil && applied && extract != nil {
		if r.active == nil {
			r.active = map[string]bool{}
		}
		r.active[dramaJobKey(extract.Kind, episode.ID, "", extract.CastID)] = true
	}
	return err
}

func syncPassthroughSegments(repo *repository.Repository, episodeID string, shots []model.DramaShot, segments []production.Segment) error {
	rows, err := repo.DramaSegments(episodeID)
	if err != nil {
		return fmt.Errorf("load passthrough segments: %w", err)
	}
	for _, row := range rows {
		group := segments[row.SegmentIndex]
		var parts []string
		var span int64
		for _, shot := range shots[group.Start:group.End] {
			body := shot.VideoPrompt
			if body == "" {
				body = strings.Join(nonEmpty(shot.Scene, shot.ShotSize, shot.Camera, shot.ImagePrompt, shot.Action), "\n")
			}
			if shot.Dialogue != "" && !strings.Contains(body, shot.Dialogue) {
				body = strings.Join(nonEmpty(body, strings.Join(nonEmpty(shot.Speaker, shot.Dialogue), "：")), "\n")
			}
			parts = append(parts, body)
			span += shot.DurationMs
		}
		if err := repo.UpdateDramaSegmentFields(row.ID, map[string]any{"video_prompt_override": strings.Join(parts, "\n"), "prompt_status": model.DramaMediaReady, "prompt_content_duration_ms": span}); err != nil {
			return fmt.Errorf("update passthrough segment %s: %w", row.ID, err)
		}
	}
	return nil
}

// dramaMaxDialogueRunes 是单镜台词的存储上限；远高于分镜规则的单镜字数，只防异常输入，不用于裁剪正常台词。
const dramaMaxDialogueRunes = 500

// dramaEpisodeChapterNumbers 返回本集引用的原著章节序号（从 1 起，即 position+1），按序号升序去重。
func (r *dramaRun) dramaEpisodeChapterNumbers(episode *model.DramaEpisode) ([]int, error) {
	ids := decodeStringList(episode.ChapterIDsJSON)
	if len(ids) == 0 {
		return nil, nil
	}
	units, err := r.s.repo.DramaChaptersByIDs(r.project.ID, ids)
	if err != nil {
		return nil, err
	}
	numbers := make([]int, 0, len(units))
	for _, unit := range units {
		numbers = append(numbers, unit.Position+1)
	}
	return numbers, nil
}

// dramaLookHintKey 返回角色的标准名归一后作为造型提示键的前缀；造型提示按角色名 + 造型名归并。
func dramaLookHintKey(casts []model.DramaCast, characterID string) string {
	for _, cast := range casts {
		if cast.ID == characterID {
			return production.NormalizeName(cast.Name)
		}
	}
	return ""
}

// dramaCastName 在已入库与本轮新建的设定里找角色名，供造型行沿用。
func dramaCastName(casts, created []model.DramaCast, characterID string) string {
	for _, cast := range append(append([]model.DramaCast{}, casts...), created...) {
		if cast.ID == characterID {
			return cast.Name
		}
	}
	return ""
}

func dramaKindIndex(casts []model.DramaCast, kind string) *production.CastIndex {
	index := production.NewCastIndex()
	for _, cast := range casts {
		if cast.Kind == kind {
			index.Add(cast.ID, append([]string{cast.Name}, decodeStringList(cast.AliasesJSON)...)...)
		}
	}
	return index
}

func dramaScriptTiming(settings DramaSettings, shots []production.ScriptShot, sourceFormat string, imported bool, profile dramaVideoProfile) ([]int64, []production.Segment, error) {
	format := production.NormalizeSourceFormat(sourceFormat)
	if !imported && format == production.SourceNovel {
		return settings.Storyboard.PlanEpisodeTiming(shots, settings.EpisodeSeconds, profile.Durations)
	}
	return settings.Storyboard.PlanWrittenTiming(shots, imported || format == production.SourceStoryboard, profile.Durations)
}
