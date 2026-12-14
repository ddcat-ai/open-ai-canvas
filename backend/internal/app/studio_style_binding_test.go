package app

import (
	"strings"
	"testing"
)

func TestStudioStyleAcrossAssetsAndSegments(t *testing.T) {
	s := &Service{}
	for _, c := range []viralStudioChoices{{Template: "retro-wuxia"}, {Creative: "retro-wuxia"}} {
		p := VideoReplicationParameters{Workspace: "script", GenerateAudio: true, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, StudioChoices: c}}
		b := s.studioStyle(p)
		assets := []viralStudioStoryAsset{{Kind: "character", Description: "青年", VoiceText: "且慢"}, {Kind: "scene", Prompt: "客栈"}, {Kind: "character", VoiceOnly: true, VoiceText: "旁白"}, {Kind: "character"}}
		b.bind(assets)
		if !strings.Contains(assets[0].Description, "邵氏") || !strings.Contains(assets[0].Prompt, "交领") || !strings.Contains(assets[0].VoicePrompt, "武侠片配音") || !strings.Contains(assets[1].Prompt, "摄影棚") || assets[2].Prompt != "" || assets[2].VoicePrompt == "" || assets[3].VoicePrompt != "" {
			t.Fatal(assets)
		}
		script := ViralScript{SceneLighting: []string{b.Visual + b.Sound}, Shots: []ViralScriptShot{{Start: 0, End: 15, Visual: "开场"}, {Start: 15, End: 30, Visual: "结尾"}}}
		for _, start := range []int{0, 15} {
			prompt := viralFittedScriptPrompt(script, nil, start, start+15)
			if !strings.Contains(prompt, "急推反打") || !strings.Contains(prompt, "锣鼓") {
				t.Fatal(prompt)
			}
		}
		p.GenerateAudio = false
		if b := s.studioStyle(p); b.Sound != "" || b.Voice != "" {
			t.Fatal(b)
		}
		p.Viral.StudioChoices = viralStudioChoices{Style: "natural-7"}
		if b := s.studioStyle(p); strings.Contains(b.Visual, "武侠") || !strings.Contains(b.Visual, "晨间窗边") {
			t.Fatal(b)
		}
	}
}
