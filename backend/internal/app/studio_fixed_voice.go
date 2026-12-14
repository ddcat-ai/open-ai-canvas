package app

import (
	"regexp"
	"strings"
)

// Older clients treated a fixed-on audio setting as silent. Rehydrate only
// the decoded story, preserving every asset ID and any existing recording.
func (s *Service) restoreFixedStudioVoice(userID string, p VideoReplicationParameters, v *ViralPlanAnalysis) {
	if !viralStudioFlow(p) || v == nil || v.StudioStory == nil || v.StudioStory.GenerateAudio || v.StudioStory.DisplayOnly {
		return
	}
	cfg, err := s.resolveVideoReplicationProvider(userID, EcommerceAgentModelRef{LogicalModelID: p.LogicalModelID, ChannelID: p.ChannelID, ModelKey: p.Model}, "video")
	if err != nil {
		return
	}
	profile := s.viralVideoProfile(cfg)
	if profile == nil || profile.GenerateAudio.Supported || !profile.GenerateAudio.Default {
		return
	}
	v.StudioStory.GenerateAudio = true
	restoreNamedStudioLines(v.StudioStory)
}

func restoreNamedStudioLines(story *viralStudioStory) {
	if story.DisplayOnly {
		return
	}
	text := story.Opening + "\n" + story.Plot
	for i := range story.Assets {
		a := &story.Assets[i]
		if a.Kind != "character" || a.Name == "" || a.VoiceText != "" {
			continue
		}
		pattern := regexp.MustCompile(`(?:^|[\s。！？；，】”」])` + regexp.QuoteMeta(a.Name) + `\s*[：:]\s*[“「"]([^”」"\n]+)[”」"]`)
		if m := pattern.FindStringSubmatch(text); len(m) > 0 {
			a.VoiceText = viralStudioStoryText(strings.TrimSpace(m[1]), 120)
		}
	}
}
