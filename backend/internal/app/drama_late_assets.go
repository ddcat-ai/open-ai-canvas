package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

type dramaCastExtractPayload struct {
	CastIDs          []string `json:"castIds"`
	InvalidOutput    string   `json:"invalidOutput,omitempty"`
	JSONRepaired     int      `json:"jsonRepaired,omitempty"`
	ForceThinkingOff bool     `json:"forceThinkingOff,omitempty"`
	UseFallbackModel bool     `json:"useFallbackModel,omitempty"`
}

// dramaCastHasImageBrief 表示参考图已有可依据的外貌或外形描述；角色身份（role）本身不能用来编造形象。
func dramaCastHasImageBrief(cast model.DramaCast) bool {
	return firstNonEmpty(cast.Appearance, cast.Description, cast.ImagePrompt) != ""
}

func lateAssetExtractJob(episode *model.DramaEpisode, created []model.DramaCast) *model.DramaJob {
	ids := make([]string, 0, len(created))
	names := make([]string, 0, len(created))
	for _, cast := range created {
		if strings.TrimSpace(cast.ParentID) != "" || dramaCastHasImageBrief(cast) {
			continue
		}
		ids = append(ids, cast.ID)
		names = append(names, cast.Name)
	}
	if len(ids) == 0 {
		return nil
	}
	label := "补全新设定：" + truncateRunes(strings.Join(names, "、"), 80)
	payload, _ := json.Marshal(dramaCastExtractPayload{CastIDs: ids})
	now := time.Now()
	return &model.DramaJob{ID: newID(), ProjectID: episode.ProjectID, EpisodeID: episode.ID, CastID: ids[0], Kind: model.DramaJobCastExtract, Priority: dramaPriorityCastExtract, Status: model.DramaJobQueued, Label: label, PayloadJSON: string(payload), CreatedAt: now, UpdatedAt: now}
}

func (r *dramaRun) submitCastExtract(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	episode, err := r.s.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, true, nil
		}
		return nil, false, err
	}
	var payload dramaCastExtractPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return nil, false, err
	}
	assets := make([]production.LateAsset, 0, len(payload.CastIDs))
	for _, id := range payload.CastIDs {
		cast, err := r.s.repo.DramaCast(r.project.ID, id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, false, err
		}
		if dramaCastHasImageBrief(*cast) {
			continue
		}
		assets = append(assets, production.LateAsset{Kind: cast.Kind, Name: cast.Name})
	}
	if len(assets) == 0 {
		return nil, true, nil
	}
	chapters, err := r.loadEpisodeSources(episode)
	if err != nil {
		return nil, false, err
	}
	choice := r.settings.Models.textFor(DramaStepBible)
	if fallback, switched := r.resolveDramaFallbackModel("text", choice, payload.UseFallbackModel); switched {
		choice = fallback
	}
	method, err := r.writingMethod(choice, r.settings.BibleSkill, DramaStepBible, "资产提取", nil, reading)
	if err != nil {
		return nil, false, err
	}
	method.jsonOutput = true
	method.maxOutputTokens = 8192
	method.forceThinkingOff = payload.ForceThinkingOff
	method.focus = fmt.Sprintf("补全第 %d 集《%s》中 %d 项新增资产的外观。%s", episode.Number, episode.Title, len(assets), dramaSkillExcerpt(episode.Synopsis))
	prompt := production.LateAssetPrompt(r.project.Name, r.settings.Settings, assets, chapters, dramaShotExtractSummary(r, episode.ID), method.promptSkill())
	if payload.InvalidOutput != "" {
		prompt += "\n【上次输出格式异常，请纠正】\n" + payload.InvalidOutput + "\n请严格输出一个合法 JSON 对象。"
	}
	if direction := r.settings.worldDirection(r.meta); direction != "" {
		prompt = "【作品世界锚卡】\n" + direction + "\n" + prompt
	}
	task, err := r.createWritingTask(job, method, prompt, production.LateAssetSystemPrompt())
	return task, false, err
}

func dramaShotExtractSummary(r *dramaRun, episodeID string) string {
	shots, err := r.s.repo.DramaShots(episodeID)
	if err != nil || len(shots) == 0 {
		return ""
	}
	names := map[string]string{}
	for _, cast := range r.casts {
		names[cast.ID] = cast.Name
	}
	resolve := func(ids []string) string {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			if name := strings.TrimSpace(names[id]); name != "" {
				out = append(out, name)
			}
		}
		return strings.Join(out, "、")
	}
	var b strings.Builder
	limit := 40
	if len(shots) < limit {
		limit = len(shots)
	}
	for i, shot := range shots[:limit] {
		fmt.Fprintf(&b, "镜%d 场景=%s 人物=%s 道具=%s 说话人=%s 台词=%s 动作=%s 原文=%s\n", i+1, shot.Scene, resolve(decodeStringList(shot.CastIDsJSON)), resolve(decodeStringList(shot.PropIDsJSON)), shot.Speaker, truncateRunes(shot.Dialogue, 80), truncateRunes(shot.Action, 80), truncateRunes(shot.SourceQuote, 80))
	}
	return b.String()
}

func (r *dramaRun) applyCastExtract(job *model.DramaJob, task *model.Task) error {
	text, err := dramaTaskText(task)
	if err != nil {
		return &dramaTextOutputIssue{message: err.Error(), rawText: text}
	}
	bible, err := production.ParseAssetBible(text)
	if err != nil {
		return &dramaTextOutputIssue{message: "新设定解析失败：" + err.Error(), rawText: text, jsonMalformed: true}
	}
	var payload dramaCastExtractPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	characters := map[string]production.BibleCharacter{}
	for _, item := range bible.Characters {
		characters[production.NormalizeName(item.Name)] = item
	}
	props := map[string]production.BibleProp{}
	for _, item := range bible.Props {
		props[production.NormalizeName(item.Name)] = item
	}
	scenes := map[string]production.BibleScene{}
	for _, item := range bible.Scenes {
		scenes[production.NormalizeName(item.Name)] = item
	}

	now := time.Now()
	for _, id := range payload.CastIDs {
		cast, err := r.s.repo.DramaCast(r.project.ID, id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		switch cast.Kind {
		case "character":
			item, ok := characters[production.NormalizeName(cast.Name)]
			if !ok {
				continue
			}
			if err := r.fillLateCharacter(cast, item, now); err != nil {
				return err
			}
		case "prop":
			item, ok := props[production.NormalizeName(cast.Name)]
			if !ok {
				continue
			}
			if err := r.fillLateAssetFields(cast, item.Description, item.Appearance, ""); err != nil {
				return err
			}
		case "scene":
			item, ok := scenes[production.NormalizeName(cast.Name)]
			if !ok {
				continue
			}
			if err := r.fillLateAssetFields(cast, item.Description, item.Appearance, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// fillLateCharacter 只填写空着的外貌、简介、声线与身份，不覆盖已有内容，也不改已生成的参考图。
func (r *dramaRun) fillLateCharacter(cast *model.DramaCast, item production.BibleCharacter, now time.Time) error {
	if err := r.fillLateAssetFields(cast, item.Description, dramaCharacterAppearance(item), dramaCharacterVoice(item)); err != nil {
		return err
	}
	if strings.TrimSpace(cast.Role) == "" && strings.TrimSpace(item.Role) != "" {
		if err := r.s.repo.UpdateDramaCastFields(cast.ID, map[string]any{"role": truncateRunes(item.Role, 60)}); err != nil {
			return err
		}
		cast.Role = truncateRunes(item.Role, 60)
	}
	if aliases := encodeStringList(item.Aliases); len(item.Aliases) > 0 && (strings.TrimSpace(cast.AliasesJSON) == "" || cast.AliasesJSON == "[]") {
		if err := r.s.repo.UpdateDramaCastFields(cast.ID, map[string]any{"aliases_json": aliases}); err != nil {
			return err
		}
	}
	return r.createLateLooks(cast, item.Looks, now)
}

func dramaCharacterAppearance(item production.BibleCharacter) string {
	if strings.TrimSpace(item.Appearance) == "" {
		return ""
	}
	return strings.Join(nonEmpty(item.Gender, item.Age, item.Appearance), "，")
}

func dramaCharacterVoice(item production.BibleCharacter) string {
	if strings.TrimSpace(item.Voice) == "" {
		return ""
	}
	return strings.Join(nonEmpty(item.Gender, item.Age, item.Voice), "，")
}

func (r *dramaRun) fillLateAssetFields(cast *model.DramaCast, description, appearance, voice string) error {
	fields := map[string]any{}
	if strings.TrimSpace(cast.Description) == "" && strings.TrimSpace(description) != "" {
		fields["description"] = truncateRunes(description, 1000)
	}
	if strings.TrimSpace(cast.Appearance) == "" && strings.TrimSpace(appearance) != "" && production.NormalizeName(appearance) != production.NormalizeName(cast.Name) {
		fields["appearance"] = truncateRunes(appearance, 1000)
	}
	if cast.Kind == "character" && strings.TrimSpace(cast.VoiceInstructions) == "" && strings.TrimSpace(voice) != "" {
		fields["voice_instructions"] = truncateRunes(voice, 500)
	}
	if len(fields) == 0 {
		return nil
	}
	return r.s.repo.UpdateDramaCastFields(cast.ID, fields)
}

func (r *dramaRun) createLateLooks(character *model.DramaCast, looks production.BibleLooks, now time.Time) error {
	if character == nil || len(looks) == 0 {
		return nil
	}
	casts, err := r.s.repo.DramaCasts(r.project.ID)
	if err != nil {
		return err
	}
	existing := dramaLooksForCharacter(casts, character.ID)
	position := len(casts)
	created := make([]model.DramaCast, 0, len(looks))
	for _, look := range looks {
		name := strings.TrimSpace(look.Name)
		appearance := strings.TrimSpace(look.Appearance)
		if name == "" || appearance == "" || production.IsBaseLookName(name) {
			continue
		}
		appearanceKey := production.NormalizeName(appearance)
		if production.NormalizeName(character.Appearance) == appearanceKey {
			continue
		}
		duplicate := false
		for _, item := range append(existing, created...) {
			if production.NormalizeName(item.LookName) == production.NormalizeName(name) || production.NormalizeName(item.Appearance) == appearanceKey {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		row := model.DramaCast{
			ID: newID(), ProjectID: r.project.ID, Kind: "character", ParentID: character.ID,
			Name: character.Name, LookName: truncateRunes(name, 60), Appearance: truncateRunes(appearance, 1000),
			LookFromChapter: int(look.FromChapter), LookToChapter: int(look.ToChapter),
			Position: position, CreatedAt: now, UpdatedAt: now,
		}
		position++
		created = append(created, row)
	}
	if len(created) == 0 {
		return nil
	}
	return r.s.repo.CreateDramaCasts(created)
}

func (r *dramaRun) episodeCastExtractPending(episodeID string) bool {
	if r.active == nil || strings.TrimSpace(episodeID) == "" {
		return false
	}
	prefix := model.DramaJobCastExtract + "|" + episodeID + "|"
	for key := range r.active {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func dramaJobListExtractPending(jobs []DramaJobView, episodeID string) bool {
	for _, job := range jobs {
		if job.Kind == model.DramaJobCastExtract && job.EpisodeID == episodeID && (job.Status == model.DramaJobQueued || job.Status == model.DramaJobRunning) {
			return true
		}
	}
	return false
}
