package app

import (
	"slices"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

type DramaRecommendedSettingsPreset struct {
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Description string                   `json:"description"`
	Settings    DramaRecommendedSettings `json:"settings"`
}

type DramaRecommendedSettings struct {
	EpisodeSeconds     int                           `json:"episodeSeconds"`
	NovelDialogueMode  string                        `json:"novelDialogueMode"`
	EpisodeMode        string                        `json:"episodeMode"`
	ChaptersPerEpisode int                           `json:"chaptersPerEpisode"`
	MediaMode          string                        `json:"mediaMode"`
	ReviewMode         string                        `json:"reviewMode"`
	SoundMode          string                        `json:"soundMode"`
	VideoContinuity    string                        `json:"videoContinuity"`
	Storyboard         production.StoryboardSettings `json:"storyboard"`
	BibleSkill         *DramaSkillRef                `json:"bibleSkill,omitempty"`
	ScriptSkill        *DramaSkillRef                `json:"scriptSkill,omitempty"`
	PromptSkill        *DramaSkillRef                `json:"promptSkill,omitempty"`
}

func (s *Service) RecommendedDramaSettingsPreset(userID string) (DramaRecommendedSettingsPreset, error) {
	catalog := s.skillDomain()
	if err := catalog.RequireSkillAccess(userID); err != nil {
		return DramaRecommendedSettingsPreset{}, err
	}
	const assets, workflow = "zen-drama-assets", "yingce-short-drama-workflow"
	rows, err := s.repo.AgentSkillCatalogRowsByIDs(userID, []string{assets, workflow})
	if err != nil {
		return DramaRecommendedSettingsPreset{}, err
	}
	preset := defaultDramaSettingsPreset()
	for _, row := range rows {
		if row.Status != model.SkillStatusEnabled {
			continue
		}
		switch row.ID {
		case assets:
			preset.Settings.BibleSkill = &DramaSkillRef{SkillID: row.ID, SkillName: row.Name, Path: "SKILL.md"}
		case workflow:
			reader, err := catalog.OpenWritingSkill(userID, row.ID, row.CurrentVersionID)
			if err != nil {
				return DramaRecommendedSettingsPreset{}, err
			}
			method := func(path string) *DramaSkillRef {
				if !slices.Contains(reader.Paths, path) {
					return nil
				}
				return &DramaSkillRef{SkillID: row.ID, SkillName: row.Name, Path: path}
			}
			preset.Settings.ScriptSkill = method("references/studio-storyboard.md")
			preset.Settings.PromptSkill = method("references/studio-segment-prompt.md")
		}
	}
	return preset, nil
}

func defaultDramaSettingsPreset() DramaRecommendedSettingsPreset {
	return DramaRecommendedSettingsPreset{
		ID:          "dialogue-driven",
		Name:        "自然叙事 · 智能分段",
		Description: "按行动和结果推进剧情，给关键反应留出时间。换场另起一段，同场按完整镜头和模型可用时长分段。",
		Settings: DramaRecommendedSettings{
			EpisodeSeconds:     85,
			NovelDialogueMode:  production.NovelDialogueAdapted,
			EpisodeMode:        DramaEpisodeModeChapter,
			ChaptersPerEpisode: 1,
			MediaMode:          DramaMediaManual,
			ReviewMode:         DramaReviewEvery,
			SoundMode:          production.SoundOnSet,
			VideoContinuity:    DramaContinuityScene,
			Storyboard: production.StoryboardSettings{
				SegmentMode:  production.SegmentAuto,
				Pacing:       production.PacingStandard,
				Dialogue:     production.DialogueCustom,
				SpeechRate:   4,
				LineSeconds:  4.5,
				LineMaxRunes: 16,
				LinePauseMs:  500,
				Performance:  5,
				CameraMotion: 3,
			}.Normalized(),
		},
	}
}

func (preset DramaRecommendedSettingsPreset) NewCreationRequest() CreateDramaRequest {
	settings := preset.Settings
	return CreateDramaRequest{
		EpisodeMode: settings.EpisodeMode,
		Settings: DramaSettings{
			Settings: production.Settings{
				EpisodeSeconds:    settings.EpisodeSeconds,
				NovelDialogueMode: settings.NovelDialogueMode,
				Storyboard:        settings.Storyboard,
			},
			ChaptersPerEpisode: settings.ChaptersPerEpisode,
			MediaMode:          settings.MediaMode,
			ReviewMode:         settings.ReviewMode,
			SoundMode:          settings.SoundMode,
			VideoContinuity:    settings.VideoContinuity,
			BibleSkill:         settings.BibleSkill,
			ScriptSkill:        settings.ScriptSkill,
			PromptSkill:        settings.PromptSkill,
		},
	}
}

func NewDramaEstimateRequest() DramaEstimateRequest {
	defaults := defaultDramaSettingsPreset().NewCreationRequest()
	return DramaEstimateRequest{EpisodeMode: defaults.EpisodeMode, Settings: defaults.Settings}
}
