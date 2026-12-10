package app

import (
	"strings"
	"testing"
)

func TestViralExecutionDialogueRejectsEditedSpeechBeforeSubmission(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{
		{Start: 0, End: 2, Voiceover: "听见了。"},
		{Start: 2, End: 5, Visual: "耳机特写"},
	}}
	for _, tc := range []struct {
		name   string
		prompt string
	}{
		{"rewritten production line", "- 0-2秒 女主侧耳\n  口播：“太吵了，听不清他说话。”"},
		{"added speech", "- 0-2秒 女主回答\n  口播：“听见了。”\n- 2-5秒 商品特写\n  旁白：给耳朵宁静，让心意不被打扰。"},
		{"duplicate speech label", "- 0-2秒 女主回答\n  口播：“听见了。”\n  对白：听见了。"},
		{"same line moved to shorter slot", "- 0-0.5秒 女主回答\n  台词：“听见了。”"},
		{"speech without timecode", "口播：听见了。"},
		{"line only kept in notes", "备注：原台词是听见了。\n- 0-2秒 女主回答\n  口播：太吵了，听不清他说话。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateViralExecutionDialogue(script, []ViralGenerateSegment{{Seconds: 5, Prompt: tc.prompt}})
			if err == nil || !strings.Contains(err.Error(), "保存脚本") {
				t.Fatalf("edited speech bypassed saved script timing: %v", err)
			}
		})
	}
}

func TestViralExecutionDialoguePreservesVisualEditsAndQuoteWrappers(t *testing.T) {
	for _, voice := range []string{"听见了。", "“听见了。”", "【@音频1】男主：听见了。", "太吵了，听不清他说话。"} {
		script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 2, Voiceover: voice}, {Start: 2, End: 5}}}
		prompt := "## 逐秒分镜\n- 0-2秒 改为侧面近景，保留红色灯笼\n  口播：“" + voice + "”\n  语气：轻声回答\n- 2-5秒 耳机特写\n  声音：布料轻响\n  旁白：无"
		segments := []ViralGenerateSegment{{Seconds: 5, Prompt: prompt}}
		if err := validateViralExecutionDialogue(script, segments); err != nil {
			t.Fatalf("unchanged saved speech rejected: %v", err)
		}
		if segments[0].Prompt != prompt || script.Shots[0].Voiceover != voice {
			t.Fatal("validation rewrote user text or audio references")
		}
	}
}

func TestViralExecutionDialogueMatchesRelativeTimesAndRepeatedSavedLines(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 2, Voiceover: "听见了。"}, {Start: 2, End: 4, Voiceover: "听见了。"}, {Start: 15, End: 17.5, Voiceover: "真好听。"}}}
	segments := []ViralGenerateSegment{
		{Seconds: 15, Prompt: "0–2 秒：近景\n口播：听见了。\n2–4 秒：对方回应\n对白：听见了。"},
		{Seconds: 15, Prompt: "0–2.5 秒：微笑\n台词：“真好听。”"},
	}
	if err := validateViralExecutionDialogue(script, segments); err != nil {
		t.Fatalf("valid relative timing or repeated scripted lines rejected: %v", err)
	}
	segments[1].Prompt = "15–17.5 秒：微笑\n台词：“真好听。”"
	if err := validateViralExecutionDialogue(script, segments); err == nil {
		t.Fatal("global times were accepted as segment-relative times")
	}
}

func TestViralExecutionDialogueCannotRepeatWholeLineAcrossSegmentCut(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{{Start: 14, End: 17, Voiceover: "你听见了吗？"}}}
	segments := []ViralGenerateSegment{
		{Seconds: 15, Prompt: "14-15秒 人物开口\n口播：你听见了吗？"},
		{Seconds: 15, Prompt: "0-2秒 人物继续\n口播：你听见了吗？"},
	}
	if err := validateViralExecutionDialogue(script, segments); err == nil || !strings.Contains(err.Error(), "跨越") {
		t.Fatalf("a full line was repeated on both sides of the cut: %v", err)
	}
	script.Shots[0].Start, script.Shots[0].End = 12, 15
	segments[0].Prompt = "12-15秒 人物开口\n口播：你听见了吗？"
	segments[1].Prompt = "人物点头，保持服装与灯光一致，不说话。"
	if err := validateViralExecutionDialogue(script, segments); err != nil {
		t.Fatalf("line ending exactly at the cut should pass: %v", err)
	}
}

func TestViralExecutionDialogueSupportsQuotedMultilineExchange(t *testing.T) {
	for _, voice := range []string{"男主：听见了。\n女主：太好了。", "男主：“听见了。”\n女主：“太好了。”"} {
		script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 4, Voiceover: voice}}}
		segments := []ViralGenerateSegment{{Seconds: 4, Prompt: "- 0-4秒 两人对话\n  口播：“" + voice + "”\n  语气：放松自然"}}
		if err := validateViralExecutionDialogue(script, segments); err != nil {
			t.Fatalf("multiline saved exchange %q rejected: %v", voice, err)
		}
		segments[0].Prompt += "\n对白：“" + voice + "”"
		if err := validateViralExecutionDialogue(script, segments); err == nil {
			t.Fatal("matching a saved multiline field swallowed a duplicate speech field")
		}
	}
}

func TestViralExecutionDialogueDoesNotGuessSpeechFromFreeProse(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 5}}}
	for _, prompt := range []string{
		"镜头缓慢靠近耳机，保留包装上的“宁静”字样，无口播。",
		"5秒静物展示，旁白和音乐关闭，只有环境声。",
		"0-5秒 耳机静物\n旁白：无",
		// Deliberate boundary: a deterministic field parser cannot infer speech
		// intent from arbitrary natural language or quoted scene descriptions.
		"人物手里的牌子写着“你好”，保持安静。",
	} {
		if err := validateViralExecutionDialogue(script, []ViralGenerateSegment{{Seconds: 5, Prompt: prompt}}); err != nil {
			t.Fatalf("silent visual editing was blocked: %v", err)
		}
	}
	if err := validateViralExecutionDialogue(script, []ViralGenerateSegment{{Seconds: 5, Prompt: "0-5秒 静物\n旁白：你好"}}); err == nil {
		t.Fatal("an explicitly added line bypassed a silent saved script")
	}
}
