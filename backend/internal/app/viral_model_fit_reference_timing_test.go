package app

import (
	"strings"
	"testing"
)

func TestViralFitDenseShiftedReferencesStayWithinProviderBudget(t *testing.T) {
	inputs := &ViralScriptInputs{Language: "中文"}
	script := ViralScript{Shots: []ViralScriptShot{
		{Start: 0, End: 2, Visual: strings.Repeat("前半段事实。", 100)},
		{Start: 2, End: 4, Visual: strings.Repeat("后半段事实。", 100)},
	}, ReferenceNeeds: []ViralReferenceNeed{{ID: "person", Name: "人物", ShotStarts: []float64{2}}}}
	bindings := []viralVideoReference{{need: script.ReferenceNeeds[0], index: 2, description: strings.Repeat("蓝色服装。", 80)}}
	profile := &VideoCapabilityConfig{}
	profile.References.PromptMaxChars = 1600
	params := VideoReplicationParameters{Model: "seedance-2"}
	plan, segments, err := viralAutoFitScript(script, inputs, []int{15}, 300)
	if err != nil {
		t.Fatal(err)
	}
	plan, segments, err = viralFitExecutionPrompts(plan, inputs, segments, params, profile, "lec-video", []int{15}, 300, bindings, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) < 2 {
		t.Fatal("dense shots were not separated")
	}
	var prompts string
	for _, segment := range segments {
		full := viralExecutionPrompt(plan, inputs, segment, params, bindings, "")
		if !viralPromptFits(full, false, 0, params, profile, "lec-video") {
			t.Fatal("reference remapping exceeded final provider budget")
		}
		prompts += full
	}
	if !strings.Contains(prompts, bindings[0].description) {
		t.Fatal("reference description was lost")
	}
	if script.ReferenceNeeds[0].ShotStarts[0] != 2 {
		t.Fatal("saved reference timing changed")
	}
}

func TestViralFitDenseOpeningAndReferenceInstructionsAreBudgeted(t *testing.T) {
	inputs := &ViralScriptInputs{Language: "中文"}
	visual := strings.Repeat("保持商品原有结构和蓝色瓶身。", 600)
	opening := strings.Repeat("开场从真实商品开始。", 70)
	script := ViralScript{Director: &ViralDirectorPlan{HookFirstFrame: opening}, Shots: []ViralScriptShot{{Start: 0, End: 15, Visual: visual}}, ReferenceNeeds: []ViralReferenceNeed{{ID: "person", Name: "人物", ShotStarts: []float64{0}}}}
	bindings := []viralVideoReference{{need: script.ReferenceNeeds[0], index: 2, description: strings.Repeat("保留蓝色服装和人物外观。", 70)}}
	profile := &VideoCapabilityConfig{}
	profile.References.PromptMaxChars = 8000
	params := VideoReplicationParameters{Model: "seedance-2"}
	plan, segments, err := viralAutoFitScript(script, inputs, []int{15}, 300)
	if err != nil {
		t.Fatal(err)
	}
	plan, segments, err = viralFitExecutionPrompts(plan, inputs, segments, params, profile, "lec-video", []int{15}, 300, bindings, "", true, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) < 2 || len(segments) > 5 {
		t.Fatalf("unexpected repeated splitting: %d", len(segments))
	}
	var preserved string
	for _, shot := range plan.Shots {
		preserved += shot.Visual
	}
	if !strings.Contains(preserved, visual) {
		t.Fatal("dense visual facts lost")
	}
	for i, segment := range segments {
		full := viralExecutionPrompt(plan, inputs, segment, params, bindings, "")
		if !viralPromptFits(full, i > 0, 3, params, profile, "lec-video") {
			t.Fatal("opening or reference instructions exceeded provider budget")
		}
		if !strings.Contains(full, bindings[0].description) {
			t.Fatal("reference disappeared on continuation")
		}
		if i == 0 && !strings.Contains(full, opening) {
			t.Fatal("opening direction lost")
		}
	}
}
