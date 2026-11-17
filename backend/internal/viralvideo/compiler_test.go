package viralvideo

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func fixtureState() State {
	s := DefaultState()
	s.Brief = Brief{Name: "玻璃杯", Category: "杯具", Features: []string{"透明杯身"}}
	s.Options.Seconds = 10
	s.SelectedScriptID = "script_a"
	s.Scripts = []Script{{ID: "script_a", Title: "晨间一杯水", Hook: "光线穿过杯身", Director: Director{FirstFrame: "窗边杯身特写", Payoff: "喝水后将杯子放回桌面"}, Shots: []Shot{
		{ID: "s1", Seconds: 5, Action: "拿起杯子", Voiceover: "从一杯水开始", Speaker: "旁白", ReferenceIDs: []string{"product"}},
		{ID: "s2", Seconds: 5, Action: "把杯子放回桌面", Voiceover: "给早晨留一点时间", Speaker: "旁白", ReferenceIDs: []string{"product"}},
	}}}
	return s
}

func TestViralSplitExactAndSpokenBoundary(t *testing.T) {
	script := fixtureState().Scripts[0]
	parts, err := Split(script, []int{4, 5, 6})
	if err != nil || !reflect.DeepEqual(parts, []int{5, 5}) {
		t.Fatalf("parts=%v err=%v", parts, err)
	}
	parts, err = Split(script, []int{5, 10})
	if err != nil || !reflect.DeepEqual(parts, []int{10}) {
		t.Fatalf("must prefer one task: %v %v", parts, err)
	}
	if _, err = Split(script, []int{4, 6}); err == nil {
		t.Fatal("must not cut inside a spoken shot")
	}
	script.Shots[0].Voiceover, script.Shots[1].Voiceover = "", ""
	parts, err = Split(script, []int{4, 6})
	if err != nil || len(parts) != 2 || parts[0]+parts[1] != 10 {
		t.Fatalf("silent exact split failed: %v %v", parts, err)
	}
	if _, err = Split(script, []int{6}); err == nil {
		t.Fatal("must not silently truncate or stretch duration")
	}
}

func TestViralCompileReferencesVoicesContinuityAndProjection(t *testing.T) {
	state := fixtureState()
	state.Options.VoiceBindings = []VoiceBinding{{Speaker: "旁白", AssetID: "voice"}}
	refs := []Reference{{AssetID: "product", ResourceID: "r1", Kind: "image", Role: "商品", Name: "杯子"}, {AssetID: "voice", ResourceID: "r2", Kind: "audio", Seconds: 4}}
	limits := Limits{Seconds: []int{5}, MaxImages: 2, MaxAudios: 1, MaxAudioSeconds: 15, Audio: true}
	segments, err := Compile(state, refs, limits)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 2 || segments[1].Start != 5 {
		t.Fatalf("segments=%+v", segments)
	}
	for _, want := range []string{"@图片1", "@音频1", "开场钩子", "不提前收尾"} {
		if !strings.Contains(segments[0].Prompt, want) {
			t.Errorf("first segment missing %s", want)
		}
	}
	for _, want := range []string{"@图片2 是上一段末帧", "不要重复开场", "末段完成兑现"} {
		if !strings.Contains(segments[1].Prompt, want) {
			t.Errorf("last segment missing %s", want)
		}
	}
	wire, err := json.Marshal(segments)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wire), "prompt") || strings.Contains(string(wire), state.Scripts[0].Hook) || strings.Contains(string(wire), "voiceover") {
		t.Fatalf("execution prompt exposed: %s", wire)
	}
	limits.FirstFrame = true
	segments, err = Compile(state, refs, limits)
	if err != nil || !strings.Contains(segments[1].Prompt, "@图片1 是上一段的末帧") || strings.Contains(segments[1].Prompt, "@图片2") {
		t.Fatalf("first-frame continuity failed: %v", err)
	}
}

func TestViralCompileRejectsInvalidInputs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*State, *[]Reference, *Limits)
	}{
		{"foreign image", func(s *State, _ *[]Reference, _ *Limits) {
			s.Scripts[0].Shots[0].ReferenceIDs = []string{"other-project"}
		}},
		{"duplicate shot", func(s *State, _ *[]Reference, _ *Limits) { s.Scripts[0].Shots[1].ID = "s1" }},
		{"duration mismatch", func(s *State, _ *[]Reference, _ *Limits) { s.Options.Seconds = 15 }},
		{"no image", func(_ *State, r *[]Reference, _ *Limits) { *r = nil }},
		{"image quota", func(_ *State, _ *[]Reference, l *Limits) { l.MaxImages = 0 }},
		{"short prompt limit", func(_ *State, _ *[]Reference, l *Limits) { l.PromptMaxChars = 50 }},
		{"unbound audio", func(_ *State, r *[]Reference, _ *Limits) {
			*r = append(*r, Reference{AssetID: "audio", Kind: "audio", Seconds: 2})
		}},
		{"missing audio", func(s *State, _ *[]Reference, _ *Limits) {
			s.Options.VoiceBindings = []VoiceBinding{{Speaker: "旁白", AssetID: "missing"}}
		}},
		{"too many candidates", func(s *State, _ *[]Reference, _ *Limits) { s.Options.Count = 4 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := fixtureState()
			refs := []Reference{{AssetID: "product", ResourceID: "r1", Kind: "image"}}
			limits := Limits{Seconds: []int{5}, MaxImages: 2, MaxAudios: 3, MaxAudioSeconds: 15, Audio: true}
			tc.mutate(&state, &refs, &limits)
			if _, err := Compile(state, refs, limits); err == nil {
				t.Fatal("invalid input was accepted")
			}
		})
	}
}
