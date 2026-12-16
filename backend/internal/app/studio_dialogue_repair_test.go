package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestStudioSpeechOverflowToGeneration(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{
		{Start: 0, End: 3, Visual: "夜色"},
		{Start: 3, End: 6, Visual: "掌灯", Voiceover: "【@音频1】大胆奴婢！在此鬼鬼祟祟，意欲何为？"},
		{Start: 6, End: 9, Visual: "露出耳机", Voiceover: "【@音频2】娘娘饶命……我只是想听听外面的曲子……"},
		{Start: 9, End: 11, Visual: "查看耳罩", Voiceover: "这是何物？"},
		{Start: 11, End: 14, Visual: "指向头梁", Voiceover: "【@音频2】此乃听歌的耳机，戴上它，便能听见想听的曲子。"},
		{Start: 14, End: 15, Visual: "接过"},
		{Start: 15, End: 30, Visual: "戴上耳机", Voiceover: "借我听听。"},
	}}
	fit := func(s *ViralScript) error { return fitStudioTimeline(s, 30, []int{15, 15}) }
	if err := fit(&script); err == nil || !strings.Contains(err.Error(), "第 1 至 6 镜") {
		t.Fatal(err)
	}
	original := slices.Clone(script.Shots)
	lines := map[string]string{"2": "【@音频1】你藏了什么？", "3": "【@音频2】我只想听曲。", "5": "【@音频2】戴上就能听曲。"}
	rewrite := func(raw string, out *studioShortLines) error {
		if strings.Contains(raw, "借我听听") || !strings.Contains(raw, "大胆奴婢") {
			t.Fatal(raw)
		}
		out.Lines = lines
		return nil
	}
	lines["2"] = "【@音频2】何事？"
	if repairStudioSpeech(&script, fit, rewrite) == nil || !reflect.DeepEqual(original, script.Shots) {
		t.Fatal("wrong voice accepted or partial write")
	}
	lines["2"] = "【@音频1】你藏了什么？"
	if err := repairStudioSpeech(&script, fit, rewrite); err != nil {
		t.Fatal(err)
	}
	if script.Shots[5].End != 15 || script.Shots[6] != original[6] || !viralTimelineMatches(script.Shots, 30) {
		t.Fatal(script.Shots)
	}
	for i, s := range script.Shots {
		if s.Visual != original[i].Visual || !viralDialogueFits(s.Voiceover, s.End-s.Start) {
			t.Fatal(i)
		}
	}
	if err := repairStudioSpeech(&script, fit, func(string, *studioShortLines) error { t.Fatal("unnecessary call"); return nil }); err != nil {
		t.Fatal(err)
	}
	segs := []ViralGenerateSegment{{Seconds: 15, Prompt: strings.Join([]string{lines["2"], lines["3"], "这是何物？", lines["5"]}, "\n")}, {Seconds: 15, Prompt: "借我听听。"}}
	if err := validateViralExecutionDialogue(script, segs); err != nil {
		t.Fatal(err)
	}
}

func TestStudioSpeechRepairNamedSpeakersClosingBudgetAndOutputCap(t *testing.T) {
	// Named speaker prefix with quote must not inflate syllable count or trigger false overflow.
	script := ViralScript{Shots: []ViralScriptShot{
		{Start: 0, End: 3, Visual: "开场", Voiceover: "林浩：“这玩意儿真有用？”"},
		{Start: 3, End: 7, Visual: "演示", Voiceover: "苏晴：“你看，补水保湿，关键是清爽。”"},
		{Start: 7, End: 12, Visual: "吸收", Voiceover: "林浩：“涂完三秒就吸收，完全不粘手不搓泥。”"},
		{Start: 12, End: 15, Visual: "收尾", Voiceover: "苏晴：“专研清爽配方，补水不粘腻，下次记得用这一瓶，早晚都能涂。”"},
	}}
	// Only closing shot (3s final) overflows; shots 1-3 must fit directly without repair.
	for i := 0; i < 3; i++ {
		if !studioSpeechFits(script.Shots[i], script.Shots[i].End-script.Shots[i].Start, false) {
			t.Fatalf("shot %d unexpectedly overflowed: %q", i+1, script.Shots[i].Voiceover)
		}
	}
	maxCh, _ := studioShotSpeechBudget(script.Shots[3], 3, true)
	if maxCh > 6 {
		t.Fatalf("closing 3s shot maxChinese = %d, want <= 6 so shortened output satisfies studioSpeechFits", maxCh)
	}
	called := false
	fit := func(s *ViralScript) error { return fitStudioTimeline(s, 15, []int{15}) }
	err := repairStudioSpeech(&script, fit, func(raw string, out *studioShortLines) error {
		called = true
		if strings.Contains(raw, "林浩") {
			t.Fatalf("non-overflowing named shot sent to repair: %s", raw)
		}
		// Simulate model hallucinating leading "@" on speaker name when input has no "@" tags.
		out.Lines = map[string]string{"4": "@苏晴：“下次用这个。”"}
		return nil
	})
	if err != nil {
		t.Fatalf("repairStudioSpeech failed: %v", err)
	}
	if !called {
		t.Fatal("expected closing shot overflow to invoke repairStudioSpeech")
	}
	if script.Shots[3].Voiceover != "苏晴：“下次用这个。”" {
		t.Fatalf("sanitized voiceover = %q, want %q", script.Shots[3].Voiceover, "苏晴：“下次用这个。”")
	}
	// Arbitrary "@" mention must still be rejected.
	if got := sanitizeStudioShortLine("苏晴：“下次用这个。”", "苏晴：“看 @图片1”"); !strings.Contains(got, "@") {
		t.Fatalf("unexpectedly stripped interior @: %q", got)
	}
	// Output token allowance for short scripts must stay bounded well below 19k.
	if got := viralScriptOutputTokens(15); got != 7168 {
		t.Fatalf("viralScriptOutputTokens(15) = %d, want 7168", got)
	}
	if got := viralScriptOutputTokens(60); got > 16384 {
		t.Fatalf("viralScriptOutputTokens(60) = %d, want <= 16384", got)
	}
}
