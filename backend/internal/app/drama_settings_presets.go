package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"

	"gorm.io/gorm"
)

type CreateDramaSettingsPresetRequest struct {
	Name               string         `json:"name"`
	Settings           *DramaSettings `json:"settings"`
	BudgetMicrocredits *int64         `json:"budgetMicrocredits"`
}

type DramaSettingsPreset struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Settings           DramaSettings `json:"settings"`
	BudgetMicrocredits int64         `json:"budgetMicrocredits"`
	CreatedAt          time.Time     `json:"createdAt"`
	UpdatedAt          time.Time     `json:"updatedAt"`
}

func dramaSettingsPresetView(row model.DramaSettingsPreset) (DramaSettingsPreset, error) {
	view := DramaSettingsPreset{ID: row.ID, Name: row.Name, BudgetMicrocredits: row.BudgetMicrocredits, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	err := json.Unmarshal([]byte(row.SettingsJSON), &view.Settings)
	return view, err
}

func dramaSettingsPresetName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", BadAuthRequest("设置方案名称须为 1 至 80 个字")
	}
	return name, nil
}

func (s *Service) ListDramaSettingsPresets(userID string) ([]DramaSettingsPreset, error) {
	rows, err := s.repo.ListDramaSettingsPresets(userID)
	if err != nil {
		return nil, err
	}
	presets := make([]DramaSettingsPreset, 0, len(rows))
	for _, row := range rows {
		preset, err := dramaSettingsPresetView(row)
		if err != nil {
			return nil, err
		}
		presets = append(presets, preset)
	}
	return presets, nil
}

func (s *Service) CreateDramaSettingsPreset(userID string, req CreateDramaSettingsPresetRequest) (DramaSettingsPreset, error) {
	if strings.TrimSpace(userID) == "" {
		return DramaSettingsPreset{}, Unauthorized("请先登录")
	}
	name, err := dramaSettingsPresetName(req.Name)
	if err != nil {
		return DramaSettingsPreset{}, err
	}
	if req.BudgetMicrocredits == nil || *req.BudgetMicrocredits < 0 || *req.BudgetMicrocredits > 1<<53-1 {
		return DramaSettingsPreset{}, BadAuthRequest("设置方案预算须为有效的非负整数")
	}
	if req.Settings == nil {
		return DramaSettingsPreset{}, BadAuthRequest("设置方案缺少制作设置")
	}
	settings := *req.Settings
	if err := validateDramaSettingsSnapshot(settings); err != nil {
		return DramaSettingsPreset{}, err
	}
	if settings.NovelDialogueMode == "" {
		settings.NovelDialogueMode = production.NovelDialogueVerbatim
	}
	if settings.VideoContinuity == "" {
		settings.VideoContinuity = DramaContinuityTailFrame
	}
	if settings.EpisodeMode == DramaEpisodeModeChapter && settings.ChaptersPerEpisode == 0 {
		settings.ChaptersPerEpisode = 1
	}
	settings.BibleSkill = normalizedDramaSkillRef(settings.BibleSkill)
	settings.PlanSkill = normalizedDramaSkillRef(settings.PlanSkill)
	settings.ScriptSkill = normalizedDramaSkillRef(settings.ScriptSkill)
	settings.PromptSkill = normalizedDramaSkillRef(settings.PromptSkill)
	encoded, err := json.Marshal(settings)
	if err != nil {
		return DramaSettingsPreset{}, err
	}
	row := model.DramaSettingsPreset{ID: newID(), UserID: userID, Name: name, SettingsJSON: string(encoded), BudgetMicrocredits: *req.BudgetMicrocredits}
	if err := s.repo.CreateDramaSettingsPreset(&row); err != nil {
		return DramaSettingsPreset{}, dramaSettingsPresetWriteError(err)
	}
	return dramaSettingsPresetView(row)
}

func (s *Service) RenameDramaSettingsPreset(userID, id, name string) (DramaSettingsPreset, error) {
	name, err := dramaSettingsPresetName(name)
	if err != nil {
		return DramaSettingsPreset{}, err
	}
	row, err := s.repo.RenameDramaSettingsPreset(userID, id, name)
	if err != nil {
		return DramaSettingsPreset{}, dramaSettingsPresetWriteError(err)
	}
	return dramaSettingsPresetView(row)
}

func (s *Service) DeleteDramaSettingsPreset(userID, id string) error {
	return dramaSettingsPresetWriteError(s.repo.DeleteDramaSettingsPreset(userID, id))
}

func dramaSettingsPresetWriteError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NotFound("设置方案不存在")
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return &AppError{Status: 409, Code: 409, Reason: "drama_settings_preset_name_conflict", Message: "已有同名设置方案，请换个名称"}
	}
	return err
}

func validateDramaSettingsSnapshot(settings DramaSettings) error {
	if err := settings.validateBatchOptions(); err != nil {
		return err
	}
	normalized := settings.normalized()
	switch {
	case !production.ValidAspectRatio(settings.AspectRatio):
		return BadAuthRequest("设置方案画幅无效")
	case settings.EpisodeSeconds < 30 || settings.EpisodeSeconds > production.MaxEpisodeSeconds:
		return BadAuthRequest("单集时长须为 30 至 1200 秒")
	case settings.ReviewMode != normalized.ReviewMode || settings.MediaMode != normalized.MediaMode:
		return BadAuthRequest("设置方案的审阅方式或生成节奏无效")
	case settings.Concurrency != normalized.Concurrency || settings.ReferenceLimit != normalized.ReferenceLimit:
		return BadAuthRequest("设置方案的并发数或参考图数量无效")
	case settings.EpisodeMode != normalized.EpisodeMode || settings.ChaptersPerEpisode < 0 || settings.ChaptersPerEpisode > dramaMaxChaptersPerEpisode:
		return BadAuthRequest("设置方案的分集设置无效")
	case settings.NovelDialogueMode != "" && settings.NovelDialogueMode != production.NovelDialogueVerbatim && settings.NovelDialogueMode != production.NovelDialogueAdapted:
		return BadAuthRequest("设置方案的小说对白模式无效")
	case settings.VideoContinuity != "" && settings.VideoContinuity != normalized.VideoContinuity:
		return BadAuthRequest("设置方案的视频衔接方式无效")
	case utf8.RuneCountInString(settings.VideoResolution) > 32:
		return BadAuthRequest("设置方案的视频分辨率名称过长")
	case settings.SoundMode != "" && settings.SoundMode != production.SoundOnSet && settings.SoundMode != production.SoundSilent && settings.SoundMode != production.SoundAsWritten:
		return BadAuthRequest("设置方案的声音模式无效")
	case utf8.RuneCountInString(settings.WorldNotes) > 1500:
		return BadAuthRequest("世界锚卡不能超过 1500 字")
	case utf8.RuneCountInString(settings.StylePrompt) > 1200 || utf8.RuneCountInString(settings.StyleName) > 60 || utf8.RuneCountInString(settings.Language) > 30:
		return BadAuthRequest("设置方案的画风或语言过长")
	}
	if err := settings.TextThinking.validate(); err != nil {
		return err
	}
	if err := validatePresetStoryboard(settings.Storyboard); err != nil {
		return err
	}
	if err := validatePresetAssets(settings.Assets, normalized.Assets); err != nil {
		return err
	}
	for _, ref := range []*DramaSkillRef{settings.BibleSkill, settings.PlanSkill, settings.ScriptSkill, settings.PromptSkill} {
		if ref == nil {
			continue
		}
		if strings.TrimSpace(ref.SkillID) == "" || utf8.RuneCountInString(ref.SkillID) > 64 || utf8.RuneCountInString(ref.SkillName) > 120 {
			return BadAuthRequest("设置方案的技能标识或名称无效")
		}
		file := strings.TrimSpace(ref.Path)
		if utf8.RuneCountInString(ref.Path) > 300 || (file != "" && (!fs.ValidPath(file) || file == "." || strings.Contains(file, `\`))) {
			return BadAuthRequest("技能引用须为包内的相对文件路径")
		}
	}
	models := settings.Models
	for _, choice := range []DramaModelChoice{models.Text, models.Image, models.Video, models.BibleText, models.ScriptText, models.PromptText, models.CharacterImage, models.PropImage, models.SceneImage} {
		logical, channel, key := strings.TrimSpace(choice.LogicalModelID) != "", strings.TrimSpace(choice.ChannelID) != "", strings.TrimSpace(choice.ModelKey) != ""
		if channel != key || logical && channel {
			return BadAuthRequest("模型引用须使用逻辑模型或完整的渠道型号")
		}
	}
	return nil
}

func validatePresetStoryboard(board production.StoryboardSettings) error {
	normalized := board.Normalized()
	if board.SpeechRate != 0 && (board.SpeechRate < production.MinCharsPerSecond || board.SpeechRate > production.MaxCharsPerSecond) {
		return BadAuthRequest("设置方案的对白语速超出范围")
	}
	if board.LineSeconds != 0 && (board.LineSeconds < production.MinLineSeconds || board.LineSeconds > production.MaxLineSeconds) {
		return BadAuthRequest("设置方案的对白间隔超出范围")
	}
	normalized.SpeechRate, normalized.LineSeconds = board.SpeechRate, board.LineSeconds
	if board.LineMaxRunes == 0 {
		normalized.LineMaxRunes = 0
	}
	if board.LinePauseMs == 0 {
		normalized.LinePauseMs = 0
	}
	if board != normalized {
		return BadAuthRequest("设置方案的分镜节奏、时长或对白参数无效")
	}
	return nil
}

func validatePresetAssets(assets, normalized production.AssetSettings) error {
	if (assets.Mode != production.AssetModeCustom && assets.Mode != normalized.Mode) || !production.ValidAspectRatio(assets.CharacterRatio) {
		return BadAuthRequest("设置方案的参考图方案或画幅无效")
	}
	if assets.Resolution != normalized.Resolution || assets.PropResolution != normalized.PropResolution || assets.SceneResolution != normalized.SceneResolution {
		return BadAuthRequest("设置方案的参考图分辨率无效")
	}
	if utf8.RuneCountInString(assets.CharacterPrompt) > 4000 || utf8.RuneCountInString(assets.ScenePrompt) > 4000 || utf8.RuneCountInString(assets.PropPrompt) > 4000 {
		return BadAuthRequest("单份参考图提示词不能超过 4000 字")
	}
	if utf8.RuneCountInString(assets.SourceSkillID) > 64 || utf8.RuneCountInString(assets.SourceSkillName) > 120 || utf8.RuneCountInString(assets.SourcePath) > 240 {
		return BadAuthRequest("参考图提示词的来源信息过长")
	}
	if problem := production.ValidateAssetPrompts(assets); problem != "" {
		return BadAuthRequest(problem)
	}
	return nil
}
