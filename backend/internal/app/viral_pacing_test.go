package app

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestViralHalfSecondTimelineRoundTrip(t *testing.T) {
	var shots []ViralScriptShot
	if err := json.Unmarshal([]byte(`[{"start":0,"end":0.5,"visual":"拉环弹开"},{"start":0.5,"end":2,"visual":"气泡升起"},{"start":2,"end":6,"visual":"完整操作演示"}]`), &shots); err != nil {
		t.Fatal(err)
	}
	normalized, err := normalizeViralShots(shots, 6)
	if err != nil || !reflect.DeepEqual(shots, normalized) || !viralTimelineMatches(normalized, 6) {
		t.Fatalf("timing changed: %+v %v", normalized, err)
	}
	if !viralTimelineMatchesSegmentCuts(normalized, []int{2, 6}) || viralTimelineMatchesSegmentCuts(normalized, []int{1, 6}) {
		t.Fatal("generation boundaries must remain shot boundaries")
	}
	for _, end := range []float64{0.25, math.NaN(), math.Inf(1), -1} {
		if viralTimelineMatches([]ViralScriptShot{{Start: 0, End: end, Visual: "invalid"}, {Start: end, End: 6, Visual: "tail"}}, 6) {
			t.Fatalf("accepted invalid endpoint %v", end)
		}
	}
	for _, input := range [][]ViralScriptShot{
		{{Start: 0, End: 0.5, Visual: "a"}, {Start: 1, End: 6, Visual: "gap"}},
		{{Start: 0, End: 1.5, Visual: "a"}, {Start: 1, End: 6, Visual: "overlap"}},
	} {
		if viralTimelineMatches(input, 6) {
			t.Fatal("accepted discontinuity")
		}
	}
}

func TestViralNormalizationPreservesFortyNineSecondSegmentCuts(t *testing.T) {
	durations := []float64{14.5, 0.5, 15, 9.5, 5.5, 4}
	shots := make([]ViralScriptShot, 0, len(durations))
	cursor := 0.0
	for i, duration := range durations {
		end := cursor + duration
		shots = append(shots, ViralScriptShot{Start: cursor, End: end, Visual: strings.Repeat("镜", i+1)})
		cursor = end
	}
	cuts := []int{15, 30, 45, 49}
	if !viralTimelineMatches(shots, 49) || !viralTimelineMatchesSegmentCuts(shots, cuts) {
		t.Fatal("fixture must contain the valid model segment cuts")
	}
	got, err := normalizeViralShots(shots, 49)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, shots) || !viralTimelineMatchesSegmentCuts(got, cuts) {
		t.Fatalf("normalization moved a valid segment boundary: %+v", got)
	}
}

func TestViralHalfSecondDownstreamTiming(t *testing.T) {
	shots := []ViralScriptShot{{Start: 0.5, End: 1, Visual: "拉环弹开", Performance: "指尖松开", Voiceover: "看", Overlay: "细节"}}
	script := ViralScript{Shots: shots}
	plan := buildViralCaptionPlan(script, &ViralScriptInputs{Subtitles: true, GenerateAudio: true, TextOverlays: true})
	if plan == nil || len(plan.Cues) != 1 || plan.Cues[0].StartMs < 500 || plan.Cues[0].StartMs >= 1000 || plan.Cues[0].EndMs != 1000 {
		t.Fatalf("lost fractional subtitle timing: %+v", plan)
	}
	if len(plan.Overlays) != 0 {
		t.Fatal("half-second insert should not flash unreadable overlay text")
	}
	overlays := viralOverlayCues([]ViralScriptShot{{Start: 0.5, End: 1.5, Overlay: "细节"}})
	if len(overlays) != 1 || overlays[0].StartMs != 620 || overlays[0].EndMs != 1420 {
		t.Fatalf("lost fractional overlay timing: %+v", overlays)
	}
	if !strings.Contains(viralDirectorExecution(script, 0, 2), "0.5-1秒") {
		t.Fatal("prompt lost half second")
	}
	if !viralDialogueFits("看", 0.5) || viralDialogueFits("看这里", 0.5) {
		t.Fatal("dialogue must use fractional budget")
	}
	refs := []viralVideoReference{{need: ViralReferenceNeed{Name: "手部", ShotStarts: []float64{0.5}}, index: 1}}
	if !strings.Contains(viralReferenceBindingText(refs, shots, 0, 2), "@图片1") {
		t.Fatal("fractional reference binding lost")
	}
}

func TestViralSlowTimelineKeepsIntentionalHold(t *testing.T) {
	shots := []ViralScriptShot{{Start: 0, End: 10.5, Visual: "人物在连续表演中逐步作出决定"}, {Start: 10.5, End: 30, Visual: "沿人物行动展开并收束"}}
	got, err := normalizeViralShots(shots, 30)
	if err != nil || !reflect.DeepEqual(shots, got) {
		t.Fatalf("slow rhythm changed: %+v %v", got, err)
	}
}

func TestViralThirtySecondDenseTimelineAndDirectSegments(t *testing.T) {
	shots := make([]ViralScriptShot, 60)
	for i := range shots {
		shots[i] = ViralScriptShot{Start: float64(i) / 2, End: float64(i+1) / 2, Visual: "可见细节"}
	}
	got, err := normalizeViralShots(shots, 30)
	if err != nil || !reflect.DeepEqual(got, shots) || !viralTimelineMatches(got, 30) {
		t.Fatalf("dense timeline was merged or rounded: %v", err)
	}
	batch := ViralScriptBatch{ID: "half-second", Scripts: []ViralScript{{ID: "script", Shots: shots}}, Inputs: &ViralScriptInputs{SegmentSeconds: []int{15, 15}}}
	input := viralDirectInput(VideoReplicationParameters{Viral: &ViralPlanOptions{}}, batch)
	if len(input.Segments) != 2 || !strings.Contains(input.Segments[1].Prompt, "0–0.5 秒") || strings.Contains(input.Segments[1].Prompt, "15–15.5 秒") {
		t.Fatalf("direct generation lost relative fractional timing: %+v", input.Segments)
	}
}
