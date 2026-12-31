package production

import (
	"strings"
	"testing"
)

func TestSegmentStyleNameFallback(t *testing.T) {
	cases := []struct {
		declared string
		style    string
		want     string
	}{
		{"", "水墨，留白", segmentCustomStyleName},
		{"片名风格", "水墨", "片名风格"},
		{"", "写实电影感", "写实电影感"},
		{strings.Repeat("长", maxStyleNameRunes+1), "x", segmentCustomStyleName},
		{"a|b", "x", segmentCustomStyleName},
		{"a\nb", "x", segmentCustomStyleName},
	}
	for _, tc := range cases {
		if got := segmentStyleName(tc.declared, tc.style); got != tc.want {
			t.Fatalf("segmentStyleName(%q, %q) = %q, want %q", tc.declared, tc.style, got, tc.want)
		}
	}
}

func TestSummarizeSegmentShots(t *testing.T) {
	shots := []SegmentShot{
		{DurationMs: 1000, Dialogue: " ", Speaker: "主角"},
		{DurationMs: 2000, Dialogue: "台词", Speaker: "主角"},
		{DurationMs: 3000, Dialogue: "画外", Speaker: ""},
		{DurationMs: 500, Dialogue: "旁白", Speaker: "旁白"},
	}
	total, speech := summarizeSegmentShots(shots)
	if total != 6500 {
		t.Fatalf("total = %d, want 6500", total)
	}
	if !speech.characterSpeech || !speech.narration {
		t.Fatalf("speech = %+v, want both character speech and narration", speech)
	}
	total, speech = summarizeSegmentShots([]SegmentShot{{DurationMs: 700, Dialogue: " ", Speaker: "主角"}})
	if total != 700 || speech.characterSpeech || speech.narration {
		t.Fatalf("blank dialogue summary = %d %+v", total, speech)
	}
}

func TestSegmentAudioMode(t *testing.T) {
	speech := segmentSpeechSummary{characterSpeech: true, narration: true}
	cases := []struct {
		in   SegmentPromptInput
		want string
	}{
		{SegmentPromptInput{GenerateAudio: false, SoundMode: SoundOnSet}, "静音画面"},
		{SegmentPromptInput{GenerateAudio: true, SoundMode: SoundSilent}, "静音画面"},
		{SegmentPromptInput{GenerateAudio: true, SoundMode: SoundOnSet}, "中文对白"},
		{SegmentPromptInput{GenerateAudio: true, SoundMode: SoundAsWritten}, "中文对白"},
	}
	for _, tc := range cases {
		if got := segmentAudioMode(tc.in, "中文", speech); got != tc.want {
			t.Fatalf("segmentAudioMode(%+v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := segmentAudioMode(SegmentPromptInput{GenerateAudio: true}, "English", segmentSpeechSummary{narration: true}); got != "English旁白" {
		t.Fatalf("narration audio mode = %q", got)
	}
	if got := segmentAudioMode(SegmentPromptInput{GenerateAudio: true}, "中文", segmentSpeechSummary{}); got != "有声·无台词" {
		t.Fatalf("silent dialogue audio mode = %q", got)
	}
}

func TestSegmentScenesFallsBackToShotScenes(t *testing.T) {
	shots := []SegmentShot{{Scene: " 街道 "}, {Scene: "街道"}, {Scene: ""}, {Scene: "巷口"}}
	if got := segmentScenes(nil, shots); strings.Join(got, "|") != "街道|巷口" {
		t.Fatalf("fallback scenes = %v", got)
	}
	refs := []SegmentReference{{Kind: "scene", Label: "参考图1", Name: "仓库", Detail: " 昏暗 "}}
	got := segmentScenes(refs, shots)
	if len(got) != 1 || got[0] != "仓库（参考图1）：昏暗" {
		t.Fatalf("reference scenes = %v", got)
	}
}

func TestSegmentVideoPromptEmptyShots(t *testing.T) {
	prompt := SegmentVideoPrompt(SegmentPromptInput{Index: 0, Count: 1})
	if !strings.Contains(prompt, "0个镜头") {
		t.Fatalf("empty-shot prompt missing shot count: %s", prompt)
	}
	if strings.Contains(prompt, "【00.00") || strings.Contains(prompt, "本段起幅") || strings.Contains(prompt, "首帧：") {
		t.Fatalf("empty-shot prompt must omit shot framing: %s", prompt)
	}
}

func TestSegmentVideoPromptClosingOnlyWhenContinuing(t *testing.T) {
	shot := SegmentShot{ShotSize: "中景", Action: "转身", DurationMs: 1200}
	cases := []struct {
		name      string
		in        SegmentPromptInput
		continues bool
	}{
		{"continues", SegmentPromptInput{Index: 0, Count: 2, Shots: []SegmentShot{shot}}, true},
		{"last-segment", SegmentPromptInput{Index: 1, Count: 2, Shots: []SegmentShot{shot}}, false},
		{"independent", SegmentPromptInput{Index: 0, Count: 2, Independent: true, Shots: []SegmentShot{shot}}, false},
		{"end-at-cut", SegmentPromptInput{Index: 0, Count: 2, EndAtCut: true, Shots: []SegmentShot{shot}}, false},
	}
	for _, tc := range cases {
		prompt := SegmentVideoPrompt(tc.in)
		if got := strings.Contains(prompt, "作为第2段的接续基准"); got != tc.continues {
			t.Fatalf("%s: closing line present = %v, want %v", tc.name, got, tc.continues)
		}
	}
}

func TestSegmentVideoPromptTransitionsOnlyAfterFirstShot(t *testing.T) {
	in := SegmentPromptInput{
		Index: 0, Count: 1,
		Shots: []SegmentShot{
			{ShotSize: "中景", Action: "开场", Transition: TransitionBlack, DurationMs: 1000},
			{ShotSize: "中景", Action: "黑场", Transition: TransitionBlack, DurationMs: 1000},
			{ShotSize: "中景", Action: "闪白", Transition: TransitionWhite, DurationMs: 1000},
		},
	}
	prompt := SegmentVideoPrompt(in)
	if strings.Count(prompt, "本镜从黑场淡入。") != 1 || strings.Count(prompt, "本镜以短暂闪白切入。") != 1 {
		t.Fatalf("transition lines mismatch: %s", prompt)
	}
	firstShotEnd := strings.Index(prompt, "开场")
	if firstShotEnd < 0 || strings.Index(prompt, "本镜从黑场淡入。") < firstShotEnd {
		t.Fatalf("first shot must not emit a transition: %s", prompt)
	}
}

func TestSegmentVideoPromptTrailingHandleAndSpeakerFallback(t *testing.T) {
	prompt := SegmentVideoPrompt(SegmentPromptInput{
		Index: 0, Count: 1, TrailingHandleMs: 500, GenerateAudio: true, SoundMode: SoundOnSet,
		Style: "水墨，留白",
		Shots: []SegmentShot{{ShotSize: "全景", Action: "远景", Dialogue: "结束", DurationMs: 1000}},
	})
	for _, want := range []string{
		"｜自定义画风｜",
		"画风：水墨，留白",
		"旁白：“结束”",
		"原分镜于 1 秒结束。其后至 1.5 秒延续末镜自然余韵",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q: %s", want, prompt)
		}
	}
}
