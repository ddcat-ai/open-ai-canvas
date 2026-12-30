package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestNormalizeDramaCreateSettingsDefaultsAndValidation(t *testing.T) {
	req := CreateDramaRequest{
		Name:         "  片名  ",
		SourceFormat: production.SourceNovel,
		Chapters:     []DramaChapterInput{{Title: "第一章", Text: "周大明在修收音机。"}},
	}
	req.Settings.EpisodeSeconds = 60
	name, settings, format, passthrough, err := normalizeDramaCreateSettings(&req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if name != "片名" || format != production.SourceNovel || passthrough {
		t.Fatalf("unexpected normalized identity: name=%q format=%q passthrough=%v", name, format, passthrough)
	}
	if settings.MediaMode != DramaMediaManual || settings.SoundMode != production.SoundOnSet || settings.VideoContinuity != DramaContinuityScene || settings.EpisodeMode != DramaEpisodeModeAuto {
		t.Fatalf("unexpected defaults: %+v", settings)
	}

	storyboard := CreateDramaRequest{
		Name:         "分镜",
		SourceFormat: production.SourceStoryboard,
		Chapters:     []DramaChapterInput{{Title: "第一集", Text: "第一镜"}},
		Settings:     DramaSettings{EpisodeMode: DramaEpisodeModeAuto, ChaptersPerEpisode: 4, Passthrough: true},
	}
	storyboard.Settings.EpisodeSeconds = 60
	_, settings, format, passthrough, err = normalizeDramaCreateSettings(&storyboard)
	if err != nil {
		t.Fatalf("unexpected storyboard error: %v", err)
	}
	if format != production.SourceStoryboard || !passthrough || settings.EpisodeMode != DramaEpisodeModeChapter || settings.ChaptersPerEpisode != 1 {
		t.Fatalf("storyboard must force chapter mode and passthrough: format=%q passthrough=%v settings=%+v", format, passthrough, settings)
	}

	for _, invalid := range []CreateDramaRequest{
		{Name: " ", Chapters: []DramaChapterInput{{Text: "a"}}},
		{Name: strings.Repeat("字", 81), Chapters: []DramaChapterInput{{Text: "a"}}},
		{Name: "空章", Chapters: nil},
		{Name: "负预算", BudgetMicrocredits: -1, Chapters: []DramaChapterInput{{Text: "a"}}},
	} {
		if _, _, _, _, err := normalizeDramaCreateSettings(&invalid); err == nil {
			t.Fatalf("expected validation error for %+v", invalid)
		}
	}
}

func TestBuildDramaChaptersSelectionAndLimits(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	settings := DramaSettings{EpisodeMode: DramaEpisodeModeChapter, ChaptersPerEpisode: 1}
	chapters, produced, err := buildDramaChapters("project", []DramaChapterInput{{Title: "第一章", Text: "第一段"}, {Text: "第二段"}}, map[int]bool{1: true}, settings, false, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(chapters) != 2 || len(produced) != 1 {
		t.Fatalf("unexpected chapter counts: chapters=%d produced=%d", len(chapters), len(produced))
	}
	if chapters[0].Status != model.ProjectUnitStatusReserved || chapters[1].Status != model.ProjectUnitStatusReady || chapters[1].Title != "第 2 章" {
		t.Fatalf("unexpected chapter rows: %+v", chapters)
	}

	if _, _, err := buildDramaChapters("project", []DramaChapterInput{{Title: "空", Text: "  "}}, map[int]bool{0: true}, settings, false, now); err == nil {
		t.Fatal("empty source text must be rejected")
	}
	oversized := []DramaChapterInput{{Text: strings.Repeat("字", dramaMaxChapterRunes+1)}}
	if _, _, err := buildDramaChapters("project", oversized, map[int]bool{0: true}, settings, false, now); err == nil {
		t.Fatal("oversized chapter must be rejected")
	}
}

func TestSegmentPromptStatusAfterUpdate(t *testing.T) {
	ready := model.DramaSegment{PromptStatus: model.DramaMediaReady}
	review := model.DramaSegment{PromptStatus: model.DramaPromptReview}

	if got := segmentPromptStatusAfterUpdate(ready, "新提示词", false); got["prompt_status"] != model.DramaMediaReady || got["prompt_error"] != "" {
		t.Fatalf("ready prompt with same references should stay ready: %+v", got)
	}
	if got := segmentPromptStatusAfterUpdate(ready, "新提示词", true); got["prompt_status"] != model.DramaMediaStale {
		t.Fatalf("changed references should stale prompt: %+v", got)
	}
	if got := segmentPromptStatusAfterUpdate(review, "  ", false); got["prompt_status"] != model.DramaMediaReady {
		t.Fatalf("clearing review prompt without reference change should ready it: %+v", got)
	}
	if got := segmentPromptStatusAfterUpdate(review, "  ", true); len(got) != 0 {
		t.Fatalf("changed references must keep review prompt unchanged: %+v", got)
	}
}

func TestSegmentReferencesChanged(t *testing.T) {
	current := model.DramaSegment{ReferenceCastIDsJSON: `["a"]`, ReferenceImagesJSON: "[]", AudioCastIDsJSON: "[]"}
	if segmentReferencesChanged(current, map[string]any{"reference_cast_ids_json": `["a"]`, "reference_images_json": "[]"}) {
		t.Fatal("identical reference fields must not count as changed")
	}
	if !segmentReferencesChanged(current, map[string]any{"audio_cast_ids_json": `["b"]`}) {
		t.Fatal("changed audio references must be detected")
	}
}

func TestEncodeDramaDraft(t *testing.T) {
	if got, err := encodeDramaDraft(CreateDramaRequest{Start: true, Draft: &DramaDraftForm{SourceText: "原文"}}); err != nil || got != "" {
		t.Fatalf("start must not encode draft: %q %v", got, err)
	}
	encoded, err := encodeDramaDraft(CreateDramaRequest{Draft: &DramaDraftForm{SourceText: "  原文  ", StyleID: " "}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var form DramaDraftForm
	if err := json.Unmarshal([]byte(encoded), &form); err != nil {
		t.Fatalf("invalid draft json: %v", err)
	}
	if form.SourceText != "原文" || form.StyleID != "" {
		t.Fatalf("draft fields must be trimmed: %+v", form)
	}
}

func TestNormalizeDramaCastImportRequest(t *testing.T) {
	ids, selected, err := normalizeDramaCastImportRequest("target", ImportDramaCastRequest{SourceProjectID: "source", CastIDs: []string{" a ", "a", "b"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 2 || ids[0] != "a" || ids[1] != "b" || !selected["a"] || !selected["b"] {
		t.Fatalf("unexpected normalized ids: ids=%v selected=%v", ids, selected)
	}
	for _, invalid := range []ImportDramaCastRequest{
		{SourceProjectID: "target", CastIDs: []string{"a"}},
		{SourceProjectID: "", CastIDs: []string{"a"}},
		{SourceProjectID: "source", CastIDs: nil},
		{SourceProjectID: "source", CastIDs: []string{" "}},
	} {
		if _, _, err := normalizeDramaCastImportRequest("target", invalid); err == nil {
			t.Fatalf("expected validation error for %+v", invalid)
		}
	}
}

func TestApplyScriptTimingAssignsSegmentsAndTruncatesTitles(t *testing.T) {
	shots := make([]model.DramaShot, 3)
	segments := []production.Segment{{Start: 0, End: 1, Title: "第一段"}, {Start: 1, End: 3, Title: strings.Repeat("标", 140)}}
	durations := []int64{1000, 2000, 3000}
	total := applyScriptTiming(shots, segments, durations, false)
	if total != 6000 {
		t.Fatalf("total duration = %d, want 6000", total)
	}
	if shots[0].SegmentIndex != 0 || shots[1].SegmentIndex != 1 || shots[2].SegmentIndex != 1 {
		t.Fatalf("unexpected segment indexes: %+v", shots)
	}
	if shots[0].DurationMs != 1000 || shots[2].DurationMs != 3000 {
		t.Fatalf("unexpected shot durations: %+v", shots)
	}
	if got := len([]rune(shots[1].SegmentTitle)); got != 123 {
		t.Fatalf("segment title runes = %d, want 123 (120 + ellipsis)", got)
	}
}
