package app

import (
	"strings"
	"testing"
)

func TestViralExecutionKeepsConfirmedDirectionsAndRejectsUndecidedActions(t *testing.T) {
	makeScript := func() ViralScript {
		return ViralScript{Shots: []ViralScriptShot{{Visual: "捏住白色旋盖，逆时针旋转打开。"}}, Narrative: []ViralNarrativeBeat{{Action: "顺时针拧紧杯盖完成操作"}}}
	}
	opts := &ViralPlanOptions{Scene: "电商带货", Format: "demo"}
	script := makeScript()
	normalizeViralExecution(&script, "透明杯身和白色旋盖", opts)
	if strings.Contains(script.Shots[0].Visual, "逆时针") || strings.Contains(script.Narrative[0].Action, "顺时针") {
		t.Fatal("unconfirmed direction survived")
	}
	script = makeScript()
	normalizeViralExecution(&script, "厂家确认：逆时针旋转打开", opts)
	if !strings.Contains(script.Shots[0].Visual, "逆时针") {
		t.Fatal("confirmed user fact removed")
	}
	script = makeScript()
	normalizeViralExecution(&script, "幻想世界", &ViralPlanOptions{Scene: "创意策划"})
	if !strings.Contains(script.Shots[0].Visual, "逆时针") {
		t.Fatal("fantasy choreography changed")
	}
	if validateViralExecution(ViralScript{Shots: []ViralScriptShot{{Visual: "手持空杯（或半杯水）"}}}) == nil {
		t.Fatal("undecided physical state accepted")
	}
	if validateViralExecution(ViralScript{Shots: []ViralScriptShot{{Visual: "手持半杯清水，放在桌上"}}}) != nil {
		t.Fatal("definite shot rejected")
	}
}

func TestValidateViralImageMentionsRejectsMissingReferences(t *testing.T) {
	if err := validateViralImageMentions([]string{"使用 @图片1 展示商品"}, 1); err != nil {
		t.Fatalf("existing reference rejected: %v", err)
	}
	if err := validateViralImageMentions([]string{"场景引用 @图片2"}, 1); err == nil || !strings.Contains(err.Error(), "@图片2") {
		t.Fatalf("missing reference was accepted: %v", err)
	}
	if err := validateViralImageMentions([]string{"不含图片编号的提示词"}, 0); err != nil {
		t.Fatalf("prompt without references rejected: %v", err)
	}
}
