package app

import (
	"strings"
	"testing"
)

func TestStudioCatalogSelectionToSegments(t *testing.T) {
	s := &Service{}
	cat, err := s.StudioCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for k, entries := range map[string][]StudioEntry{"模板": cat.Creatives, "创意": cat.Creatives, "风格": cat.Styles, "Hook": cat.Hooks, "技能": cat.Skills} {
		count := 0
		for _, e := range entries {
			if e.Disabled {
				continue
			}
			count++
			c := viralStudioChoices{}
			switch k {
			case "模板", "创意":
				if k == "模板" {
					c.Template = e.ID
				} else {
					c.Creative = e.ID
				}
				if studioGenreCues[e.Category][0] == "" {
					t.Error(e.Category)
				}
			case "风格":
				c.Style = e.ID
				if studioArtSound[e.Category] == "" {
					t.Error(e.Category)
				}
			case "Hook":
				c.Hook = e.ID
			case "技能":
				c.Skill = e.ID
				if e.Mode != "video" && studioSkillRender[e.ID] == "" {
					t.Error(e.ID)
				}
			}
			p := VideoReplicationParameters{Workspace: "script", GenerateAudio: true, TargetSeconds: 45, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, StudioChoices: c}}
			ctx, err := s.viralStudioChoiceContext(p)
			if err != nil || e.Guidance == "" || !strings.Contains(ctx, e.Guidance) || !strings.Contains(compactStudioChoices(c, ctx), e.Label) {
				t.Errorf("%s %s missing context: %v", k, e.ID, err)
			}
			b := cat.binding(p)
			if k != "Hook" && k != "技能" {
				assets := []viralStudioStoryAsset{{Kind: "character", VoiceText: "你好"}, {Kind: "scene"}}
				b.bind(assets)
				for _, prompt := range []string{assets[0].Prompt, assets[1].Prompt, assets[0].VoicePrompt} {
					if !strings.Contains(prompt, e.Label) {
						t.Errorf("%s missing asset direction", e.ID)
					}
				}
			}
			script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 15, Visual: "起"}, {Start: 15, End: 30, Visual: "承"}, {Start: 30, End: 45, Visual: "合"}}}
			b.applyScript(&script)
			for _, start := range []int{0, 15, 30} {
				raw := viralFittedScriptPrompt(script, nil, start, start+15)
				if strings.Contains(raw, e.Label) != (k != "Hook" || start == 0) {
					t.Errorf("%s %s segment %d", k, e.ID, start)
				}
			}
		}
		t.Log(k, count)
	}
}
func TestStudioCrossingAndWuxia(t *testing.T) {
	s := &Service{}
	p := VideoReplicationParameters{Workspace: "script", GenerateAudio: true, TargetSeconds: 30, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, StudioChoices: viralStudioChoices{Template: "time-crossing", Creative: "retro-wuxia", Style: "natural-7", Skill: "product-demo", Hook: "camera-reveal"}}}
	b := s.studioStyle(p)
	for _, want := range []string{"镜面揭场", "同方向同位置", "急推反打", "锣鼓", "晨间窗边", "三个连续动作", "古建只用于古代"} {
		if !strings.Contains(b.direction(), want) {
			t.Error(want)
		}
	}
	for _, tc := range [][2]string{{"蜜蜂挂件", "固定点"}, {"洗发水", "揉洗"}, {"衬衫", "剪裁"}, {"未知", "自主判别"}} {
		if !strings.Contains(studioProductFocus(p.Viral.StudioChoices, tc[0], ""), tc[1]) {
			t.Error(tc)
		}
	}
	p.GenerateAudio = false
	b = s.studioStyle(p)
	if b.Voice != "" || b.Sound != "" || !strings.Contains(b.Hook, "静音") {
		t.Fatal(b)
	}
}
func TestStudioDenseOpeningRetainsDirection(t *testing.T) {
	script := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 10, Visual: strings.Repeat("细节", 150)}}}
	studioStyleBinding{Visual: "两时代接切", Hook: "仅开场前三秒"}.applyScript(&script)
	expanded, ok := viralSplitDenseShot(script, 0, nil, []int{5}, func(v ViralScript, seg ViralGenerateSegment) bool {
		return len([]rune(v.Shots[0].Visual)) <= 90 && strings.Contains(seg.Prompt, "两时代接切")
	})
	if !ok {
		t.Fatal("did not preserve direction while fitting")
	}
	for i, shot := range expanded.Shots {
		raw := viralFittedScriptPrompt(expanded, nil, int(shot.Start), int(shot.End))
		if !strings.Contains(raw, "两时代接切") || strings.Contains(raw, "仅开场前三秒") != (i == 0) {
			t.Error(i, raw)
		}
	}
}
