package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestViralStoryEdit(t *testing.T) {
	svc, _, params, _ := newViralBillingFixture(t, "fixed_request", []int{15})
	params.Viral = &ViralPlanOptions{Stage: "recognize"}
	project, err := svc.CreateVideoReplicationProject("user", VideoReplicationProjectInput{Parameters: &params})
	if err != nil {
		t.Fatal(err)
	}
	original := ViralStoryText{"原稿", "敲门", "0–3秒 敲门\n3–15秒 进门"}
	story := &viralStudioStory{ID: "story", TimingPlan: &viralStudioTimingPlan{ProductEntryWindow: "旧稿策略"}, Title: original.Title, Opening: original.Opening, Plot: original.Plot, Seconds: 15, Assets: []viralStudioStoryAsset{{ID: "role"}}}
	data, err := json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{StudioStory: story, Batches: []ViralScriptBatch{{ID: "batch", Scripts: []ViralScript{{ID: "saved"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	update := func(fields map[string]any) {
		t.Helper()
		if err := svc.repo.UpdateVideoReplicationProject("user", project.ID, fields); err != nil {
			t.Fatal(err)
		}
	}
	update(map[string]any{"analysis_json": string(data), "status": model.VideoReplicationStatusAnalyzing})
	edit := ViralStoryEdit{Original: original, Text: ViralStoryText{"新稿", "开窗", "0–3秒 开窗\n\n3–15秒 下雨了"}}
	reject := func(user, id string, input ViralStoryEdit) {
		t.Helper()
		if _, err := svc.SaveViralStory(user, project.ID, id, input); err == nil {
			t.Fatal("unexpectedly accepted invalid edit")
		}
	}
	reject("user", "story", edit)
	update(map[string]any{"status": model.VideoReplicationStatusAnalyzed})
	reject("other", "story", edit)
	reject("user", "old", edit)
	invalid := edit
	invalid.Text.Plot = "  "
	reject("user", "story", invalid)
	invalid.Text.Plot = strings.Repeat("雨", 10001)
	reject("user", "story", invalid)
	if _, err := svc.SaveViralStory("user", project.ID, "story", edit); err != nil {
		t.Fatal(err)
	}
	reject("user", "story", edit)
	saved, err := svc.VideoReplicationProject("user", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	v := saved.Analysis.Viral
	got := v.StudioStory
	if got.TimingPlan != nil || got.ID != "story" || got.Seconds != 15 || got.Assets[0].ID != "role" || v.Batches[0].Scripts[0].ID != "saved" || (ViralStoryText{got.Title, got.Opening, got.Plot}) != edit.Text {
		t.Fatal("text or project context did not survive reload")
	}
}
