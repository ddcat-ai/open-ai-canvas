package app

import (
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
	if err := s.skillDomain().RequireSkillAccess(userID); err != nil {
		return DramaRecommendedSettingsPreset{}, err
	}
	const assets, storyboard, videoPrompt = "zen-drama-assets", "zen-drama-storyboard", "zen-drama-video-prompts"
	rows, err := s.repo.AgentSkillCatalogRowsByIDs(userID, []string{assets, storyboard, videoPrompt})
	if err != nil {
		return DramaRecommendedSettingsPreset{}, err
	}
	skills := make(map[string]*DramaSkillRef, len(rows))
	for _, row := range rows {
		if row.Status == model.SkillStatusEnabled {
			skills[row.ID] = &DramaSkillRef{SkillID: row.ID, SkillName: row.Name, Path: "SKILL.md"}
		}
	}
	return DramaRecommendedSettingsPreset{
		ID:          "dialogue-driven",
		Name:        "对白驱动 · 稳定叙事",
		Description: "用人物问答和必要旁白安排镜长。同场对话先交代站位，再以固定正反打或过肩接话，按剧情少量横移。",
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
				SegmentMode:       production.SegmentAuto,
				SegmentSeconds:    10,
				SegmentMinSeconds: 8,
				SegmentMaxSeconds: 15,
				Pacing:            production.PacingStandard,
				Dialogue:          production.DialogueCustom,
				SpeechRate:        4,
				LineSeconds:       4.5,
				LineMaxRunes:      16,
				LinePauseMs:       500,
				Performance:       5,
				CameraMotion:      3,
				Transition:        production.TransitionAuto,
				TransitionMs:      production.DefaultTransitionMs,
			},
			BibleSkill:  skills[assets],
			ScriptSkill: skills[storyboard],
			PromptSkill: skills[videoPrompt],
		},
	}, nil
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
