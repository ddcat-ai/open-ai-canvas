package app

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestViralDialogueRejectsRushedHeadphoneScript(t *testing.T) {
	for _, tc := range []struct {
		line    string
		seconds float64
	}{
		{"太吵了，听不清他说话。", 2},
		{"姑娘，方才那番心意，你可曾听见？", 3},
		{"原来你说的是这句，真好听。", 2.5},
		{"给耳朵宁静，让心意不被打扰。", 2.5},
	} {
		t.Run(tc.line, func(t *testing.T) {
			if viralDialogueFits(tc.line, tc.seconds) {
				t.Fatal("rushed production dialogue passed")
			}
			if !viralDialogueFits(tc.line, tc.seconds+2) {
				t.Fatal("extending the shot should make the complete line usable")
			}
		})
	}
}

func TestViralDialogueBudgetsSpeechAndPausesAcrossLanguages(t *testing.T) {
	for _, tc := range []struct {
		line    string
		seconds float64
		fits    bool
	}{
		{"看", 0.5, true},
		{"看这里", 0.5, false},
		{"倒出来气泡还在。", 2, true},
		{"看这里真的很好", 2, true},
		{"看这里，真的很好", 2, false},
		{"【@音频1】太吵了。", 1, true},
		{"【@音频1 女声】太吵了。", 1, true},
		{"男主：听见了。", 1, true},
		{"“（女主）：听见了。”", 1, true},
		{"【@音频1】【男声】听见了。", 1, true},
		{"角色2：听见了。", 1, true},
		{"旁白：听见了。", 1, true},
		{"注意：听见了。", 1, false},
		{"男主听见了。", 1, false},
		{"@音频2 It feels good.", 2, true},
		{"It feels really good.", 2, false},
		{"【@音频1】Hello, world!", 1.5, true},
		{"Hello, world!", 1.25, false},
		{"It's soft.", 1.25, true},
		{"好 soft", 1, true},
		{"好 soft", 0.75, false},
		{"", 0, true},
		{"台词", math.NaN(), false},
		{"台词", math.Inf(1), false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			if got := viralDialogueFits(tc.line, tc.seconds); got != tc.fits {
				t.Fatalf("%q in %g seconds: fits=%v, want %v", tc.line, tc.seconds, got, tc.fits)
			}
		})
	}
}

func TestViralSpokenDialogueKeepsOrdinaryWordsAndOriginalLabels(t *testing.T) {
	original := "【@音频1】男主：听见了。\n【@音频2】女主：太好了。"
	if spoken := viralSpokenDialogue(original); spoken != "听见了。\n太好了。" {
		t.Fatalf("speaker labels entered speech timing: %q", spoken)
	}
	if got := viralSpokenDialogue("注意：看看男主：他来了。"); got != "注意：看看男主：他来了。" {
		t.Fatalf("spoken words were mistaken for labels: %q", got)
	}
	if got := viralSpokenDialogue("林浩：“这玩意儿真有用？”"); got != "“这玩意儿真有用？”" {
		t.Fatalf("named quoted speaker prefix was counted as speech: %q", got)
	}
	if got := viralVoiceLabel.FindAllString(original, -1); !reflect.DeepEqual(got, []string{"【@音频1】", "【@音频2】"}) {
		t.Fatal("speech timing changed the original voice labels")
	}
}

func TestViralLegacyScriptWithLongDialogueCanBeSaved(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 2, Voiceover: "太吵了，听不清他说话。"}}}
	for _, inputs := range []*ViralScriptInputs{nil, {GenerateAudio: true}} {
		if err := validateViralDirection(script, inputs); err != nil {
			t.Fatalf("speech timing estimate blocked the saved script: %v", err)
		}
	}
}

func TestViralDialogueExtendsFortySecondScriptAndPreservesEveryLine(t *testing.T) {
	shots := make([]ViralScriptShot, 40)
	for i := range shots {
		shots[i] = ViralScriptShot{Start: float64(i), End: float64(i + 1), Visual: "保留原镜头"}
	}
	shots[9].Voiceover = "【@音频1】西域机关，掌心大小也能带走。"
	shots[36].Voiceover = "【@音频2】西域机关，原来你早就帮我把这件事安排好了。"
	script := ViralScript{Shots: append([]ViralScriptShot(nil), shots...)}
	allowed := []int{15}
	if err := extendViralDialogueTimeline(&script, allowed, 60); err != nil {
		t.Fatal(err)
	}
	batch := ViralScriptBatch{ID: "batch", Seconds: 40, Inputs: &ViralScriptInputs{SegmentSeconds: []int{15, 15, 15}}, Scripts: []ViralScript{script}}
	seconds, segments := batch.scriptTimeline(script)
	if seconds <= 40 || !viralTimelineMatches(script.Shots, seconds) || !viralTimelineMatchesSegmentCuts(script.Shots, viralScriptSegmentCuts(segments, seconds)) {
		t.Fatalf("expected a continuous extended timeline, got %d seconds in %v", seconds, segments)
	}
	t.Logf("40 seconds extended to %d seconds with requests %v", seconds, segments)
	for i, shot := range script.Shots {
		if shot.Voiceover != shots[i].Voiceover || shot.Visual != shots[i].Visual || !viralDialogueFits(shot.Voiceover, shot.End-shot.Start) {
			t.Fatalf("shot %d lost content or still has insufficient time: %+v", i+1, shot)
		}
	}
	if script.Shots[10].Start <= shots[10].Start || script.Shots[37].Start <= shots[37].Start {
		t.Fatal("later shots did not move with the extended dialogue")
	}
	input := viralDirectInput(VideoReplicationParameters{Viral: &ViralPlanOptions{}, GenerateAudio: true}, batch)
	if err := validateViralExecutionDialogue(script, input.Segments); err != nil {
		t.Fatal(err)
	}
	scheduled := script
	scheduled.Shots = append([]ViralScriptShot(nil), script.Shots...)
	if err := extendViralDialogueTimeline(&script, allowed, 60); err != nil || !reflect.DeepEqual(script, scheduled) {
		t.Fatal("running the extension again should keep the scheduled durations")
	}
}

func TestViralReviewCanRejectAudibleDialogueConflict(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		system, prompt, stream, _ := viralChunkRequest(t, r)
		for _, want := range []string{"角色听不清不等于观众听不清", "商品解决冲突须有已确认功能依据", "服装", "声音的前后状态"} {
			if !strings.Contains(system, want) {
				t.Errorf("review did not receive quality constraint %q", want)
			}
		}
		if !strings.Contains(prompt, "低频嗡嗡声，无法分辨内容") || !strings.Contains(prompt, "温和自然") {
			t.Error("sound or delivery was omitted from the review input")
		}
		viralChunkRespond(w, map[string]any{"pass": false, "issues": []viralScriptReviewIssue{
			{Shot: 1, Quote: "听见了吗", Detail: "台词时长不足", Kind: "dialogue_timing"},
			{Shot: 1, Quote: "低频嗡嗡声，无法分辨内容", Detail: "此镜为关键主对白，保留清晰干声并降低背景声", Kind: "content"},
		}}, stream)
	}))
	defer upstream.Close()
	cfg := ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: "chat-completion", BaseURL: upstream.URL, Model: "review-test", APIKey: "test"}, TextTimeout: 30 * time.Second}
	script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 3, Visual: "男子开口回答", Voiceover: "听见了吗？", Delivery: "温和自然", Sound: "男子声音被处理为低频嗡嗡声，无法分辨内容"}}}
	err := svc.reviewViralScript(context.Background(), cfg, "draft", &ViralPlanOptions{Mode: "studio", Format: "dialogue"}, ViralInsight{}, nil, script)
	var rejection *viralScriptReviewRejection
	if !errors.As(err, &rejection) || len(rejection.issues) != 1 || rejection.issues[0].Shot != 1 {
		t.Fatalf("a grounded sound issue must reach local repair, got %v", err)
	}
}
