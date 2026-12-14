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
