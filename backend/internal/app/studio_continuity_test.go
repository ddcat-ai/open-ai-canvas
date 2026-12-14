package app

import (
	"strings"
	"testing"
)

func TestStudioContinuityAcrossCutaways(t *testing.T) {
	shots := []ViralScriptShot{
		{Visual: "甲问谁能把蛋完整盛出", Start: 0, End: 3},
		{Visual: "锅内有一枚煎蛋", Transition: "煎蛋留在锅中", Start: 3, End: 6},
		{Visual: "乙看向盘子", Start: 6, End: 8},
		{Visual: "甲拿起锅铲", Start: 8, End: 10},
		{Visual: "甲把蛋盛入盘中", Transition: "乙看见完整的蛋，主动洗锅", Start: 10, End: 14},
	}
	history := studioActionHistory(shots)
	shots[1].Visual = "已编辑"
	if len(history) != 5 || history[1].Shot != 2 || history[1].Visual != "锅内有一枚煎蛋" || history[1].Transition != "煎蛋留在锅中" || history[4].Shot != 5 {
		t.Fatal(history)
	}
	script := ViralScript{SceneLighting: []string{studioRenderContinuity}, Shots: shots}
	prompt := viralFittedScriptPrompt(script, &ViralScriptInputs{Mode: "studio"}, 10, 14)
	for _, s := range []string{studioRenderContinuity, shots[4].Visual, shots[4].Transition} {
		if !strings.Contains(prompt, s) {
			t.Fatal(prompt)
		}
	}
}

func TestStudioClarityKeepsEveryChoice(t *testing.T) {
	c := viralStudioChoices{Template: "t", Hook: "h", Creative: "c", Style: "s", Skill: "k"}
	catalog := StudioCatalog{
		Creatives: []StudioEntry{{ID: "t", Label: "模板一", Guidance: "先有目标"}, {ID: "c", Label: "荒诞", Guidance: "遵守规则"}},
		Hooks:     []StudioEntry{{ID: "h", Label: "结果前置", Guidance: "先看变化"}},
		Styles:    []StudioEntry{{ID: "s", Label: "复古", Guidance: "暖色"}},
		Skills:    []StudioEntry{{ID: "k", Label: "证据", Guidance: strings.Repeat("证据", 500)}},
	}
	context, err := catalog.analysisContext(c)
	if err != nil {
		t.Fatal(err)
	}
	got := compactStudioChoices(c, context)
	for _, want := range []string{"模板一", "结果前置", "荒诞", "复古", "证据"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	if len([]rune(got)) > 400 {
		t.Fatal("review included full manual")
	}
}
