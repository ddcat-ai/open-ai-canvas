package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestDramaRecommendedSettingsAcrossAccountsAndCreation(t *testing.T) {
	db, svc, call := dramaPresetTestAPI(t)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	const endpoint = "/settings-presets/recommended"
	call(http.MethodGet, endpoint, "", nil, http.StatusUnauthorized)
	preset := call(http.MethodGet, endpoint, "owner", nil, http.StatusOK)
	if other := call(http.MethodGet, endpoint, "reader", nil, http.StatusOK); !bytes.Equal(other, preset) {
		t.Fatalf("accounts received different platform recommendations: %s vs %s", preset, other)
	}
	var recommended struct {
		ID       string                     `json:"id"`
		Name     string                     `json:"name"`
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(preset, &recommended); err != nil || recommended.ID != "dialogue-driven" || recommended.Name != "自然叙事 · 智能分段" {
		t.Fatalf("invalid catalogue entry: %s, %v", preset, err)
	}
	for _, key := range []string{"models", "textThinking", "budgetMicrocredits", "videoResolution", "stylePrompt", "styleName", "assets", "worldNotes", "planSkill"} {
		if mentioned := recommended.Settings[key]; mentioned != nil {
			t.Fatalf("platform preset configures %s: %s", key, mentioned)
		}
	}
	var personalCount int64
	if err := db.Model(&model.DramaSettingsPreset{}).Count(&personalCount).Error; err != nil || personalCount != 0 {
		t.Fatalf("platform read wrote personal presets: %d, %v", personalCount, err)
	}
	call(http.MethodPatch, "/settings-presets/"+recommended.ID, "owner", gin.H{"name": "换名"}, http.StatusNotFound)
	call(http.MethodDelete, "/settings-presets/"+recommended.ID, "reader", nil, http.StatusNotFound)

	type work struct {
		Project    model.Project
		Production service.CreateDramaRequest
	}
	readWork := func(body json.RawMessage) work {
		t.Helper()
		var view work
		if err := json.Unmarshal(body, &view); err != nil || view.Project.ID == "" {
			t.Fatalf("invalid work: %s, %v", body, err)
		}
		return view
	}
	request := gin.H{"name": "雨天", "chapters": []gin.H{{"title": "车站", "text": "阿秋在雨棚下收伞。"}}}
	original := readWork(call(http.MethodPost, "", "owner", request, http.StatusOK))
	actual, expected := original.Production.Settings, service.CreateDramaRequest{}
	if err := json.Unmarshal(preset, &expected); err != nil {
		t.Fatal(err)
	}
	if actual.Storyboard != expected.Settings.Storyboard || actual.Storyboard.SegmentMode != "auto" || actual.Storyboard.Pacing != "standard" || actual.Storyboard.CameraMotion != 3 || actual.Storyboard.SpeechRate != 4 || actual.Storyboard.LineSeconds != 4.5 || actual.EpisodeSeconds != 85 || actual.NovelDialogueMode != "adapted" || actual.EpisodeMode != "chapter" || actual.ChaptersPerEpisode != 1 || actual.MediaMode != "manual" || actual.ReviewMode != "every" || actual.VideoContinuity != "scene_tail" || actual.SoundMode != "on_set" {
		t.Fatalf("new work did not inherit the displayed preset: %+v", actual)
	}
	const workflow = "yingce-short-drama-workflow"
	if actual.BibleSkill == nil || actual.BibleSkill.SkillID != "zen-drama-assets" || actual.ScriptSkill == nil || actual.ScriptSkill.SkillID != workflow || actual.ScriptSkill.Path != "references/studio-storyboard.md" || actual.PromptSkill == nil || actual.PromptSkill.SkillID != workflow || actual.PromptSkill.Path != "references/studio-segment-prompt.md" || actual.PlanSkill != nil {
		t.Fatalf("shared skills were not supplied to an account with no personal skills: %+v", actual)
	}
	request["name"], request["budgetMicrocredits"], request["episodeMode"] = "车站", 27000, "auto"
	request["settings"] = gin.H{
		"models": gin.H{"text": gin.H{"logicalModelId": "text-choice"}}, "episodeSeconds": 64,
		"promptSkill": nil, "scriptSkill": gin.H{"skillId": "zen-drama-assets"}, "bibleSkill": gin.H{}, "storyboard": gin.H{"cameraMotion": 8, "pacing": "relaxed"},
	}
	custom := readWork(call(http.MethodPost, "", "reader", request, http.StatusOK))
	actual = custom.Production.Settings
	if actual.EpisodeMode != "auto" || actual.EpisodeSeconds != 64 || custom.Production.BudgetMicrocredits != 27000 || actual.Storyboard.Pacing != "relaxed" || actual.Storyboard.CameraMotion != 8 || actual.Storyboard.SpeechRate != 4 || actual.BibleSkill != nil || actual.PromptSkill != nil || actual.ScriptSkill == nil || actual.ScriptSkill.SkillID != "zen-drama-assets" || actual.ScriptSkill.SkillName != "" || actual.ScriptSkill.Path != "SKILL.md" {
		t.Fatalf("request overrides were lost or combined with another skill: %+v", custom.Production)
	}
	if actual.Models.Text.LogicalModelID != "text-choice" {
		t.Fatalf("user model choice lost: %+v", actual.Models)
	}
	request["settings"] = gin.H{"episodeMode": "chapter", "chaptersPerEpisode": 2}
	replaced := readWork(call(http.MethodPut, "/"+custom.Project.ID+"/draft", "reader", request, http.StatusOK))
	if saved := replaced.Production.Settings; saved.ScriptSkill != nil || saved.NovelDialogueMode != "verbatim" || saved.EpisodeSeconds != 90 || saved.EpisodeMode != "chapter" || saved.ChaptersPerEpisode != 2 {
		t.Fatalf("replace draft unexpectedly reapplied the platform selection: %+v", saved)
	}
	for skillID, status := range map[string]int{"zen-drama-assets": model.SkillStatusRetired, workflow: model.SkillStatusDisabled} {
		if err := db.Model(&model.Skill{}).Where("id = ?", skillID).Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
	}
	visible := call(http.MethodGet, endpoint, "owner", nil, http.StatusOK)
	if bytes.Contains(visible, []byte(`"bibleSkill"`)) || bytes.Contains(visible, []byte(`"scriptSkill"`)) || bytes.Contains(visible, []byte(`"promptSkill"`)) {
		t.Fatalf("disabled or retired skills appeared in the recommendation: %s", visible)
	}
	request["name"], request["settings"] = "小路", gin.H{"models": gin.H{}, "episodeMode": "chapter"}
	limited := readWork(call(http.MethodPost, "", "reader", request, http.StatusOK)).Production.Settings
	if limited.BibleSkill != nil || limited.ScriptSkill != nil || limited.PromptSkill != nil || limited.EpisodeMode != "chapter" || limited.EpisodeSeconds != 85 {
		t.Fatalf("unavailable skills or top-level grouping displaced explicit settings: %+v", limited)
	}
	existing := readWork(call(http.MethodGet, "/"+original.Project.ID, "owner", nil, http.StatusOK)).Production.Settings
	if existing.ScriptSkill == nil || existing.ScriptSkill.SkillID != workflow || existing.ScriptSkill.Path != "references/studio-storyboard.md" {
		t.Fatalf("reading an existing project replaced its saved skill choice: %+v", existing)
	}
}
