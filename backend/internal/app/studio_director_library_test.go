package app

import (
	"strings"
	"testing"
	"yingce/backend/internal/viraldirector"
)

func TestStudioAllDirectorCards(t *testing.T) {
	ids := map[string]bool{}
	counts := map[string]int{}
	for _, s := range videoScriptKnowledgeSpecs {
		if ids[s.id] || len([]rune(s.content)) > 30000 {
			t.Fatal(s.id)
		}
		ids[s.id] = true
		counts[s.scope]++
		if s.scope == "studio" && (!strings.Contains(s.content, "https://") || !strings.Contains(s.content, "分镜交接")) {
			t.Fatal(s.name)
		}
	}
	t.Log(counts)
	if counts["studio"] != 363 || counts["drama-style"] != len(viraldirector.DramaStyles) {
		t.Fatal(counts)
	}
	for id := range viraldirector.Formats {
		if directorMethods[formatMethods[id]].source == "" {
			t.Fatal(id)
		}
	}
	p := VideoReplicationParameters{Workspace: "script", TargetSeconds: 30, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, StudioChoices: viralStudioChoices{Template: "retro-wuxia", Creative: "retro-wuxia"}}}
	cfg := VideoReplicationSetting{}
	cat, _ := (&Service{}).StudioCatalog()
	for _, group := range []struct {
		kind string
		rows []StudioEntry
	}{{"模板与创意", cat.Creatives}, {"技能", cat.Skills}, {"Hook", cat.Hooks}, {"视觉风格", cat.Styles}} {
		for _, entry := range group.rows {
			v := viralStudioChoices{}
			switch group.kind {
			case "模板与创意":
				v.Creative = entry.ID
			case "技能":
				v.Skill = entry.ID
			case "Hook":
				v.Hook = entry.ID
			case "视觉风格":
				v.Style = entry.ID
			}
			params := p
			options := *p.Viral
			params.Viral = &options
			options.StudioChoices = v
			list := cfg.studioCards(params)
			if len(list) == 0 || list[0].ID != studioCardID(group.kind, entry.ID) || strings.Contains(list[0].Content, "github.com/") {
				t.Fatal(group.kind, entry.ID)
			}
		}
	}
	for _, d := range studioDimensions {
		v := *p.Viral
		v.StudioChoices = viralStudioChoices{}
		switch d.kind {
		case "内容类型":
			v.ContentType = d.label
		case "拍摄方式":
			v.FilmingMethod = d.label
		case "视频风格":
			v.VideoStyle = d.label
		}
		q := p
		q.Viral = &v
		list := cfg.studioCards(q)
		if len(list) != 1 || list[0].ID != studioCardID(d.kind, d.label) {
			t.Fatal(d.label)
		}
	}

	cards := cfg.studioCards(p)
	if len(cards) != 1 || !strings.Contains(cards[0].Content, "停车") || !strings.Contains(studioSelectedRhythm(p), "27–30秒") {
		t.Fatal(cards)
	}
	cfg.ScriptKnowledge = []VideoScriptKnowledgeBase{{ID: cards[0].ID, Enabled: true, Content: "改写测试"}}
	if cfg.studioCards(p)[0].Content != "改写测试" {
		t.Fatal("custom")
	}
	cfg.ScriptKnowledge[0].Enabled = false
	if len(cfg.studioCards(p)) != 0 {
		t.Fatal("toggle")
	}
}

func TestStudioConflictingReview(t *testing.T) {
	v := studioVerdict{Blockers: []string{}, Scores: studioScores{18, 16, 14, 14, 9, 8, 5, 4}, Reason: "敲击声证明耐用属于过度演绎，缺乏直接实证支持"}
	if v.grade().editable() {
		t.Fatal("contradictory review was saved")
	}
	v.Reason = "仅展示可见挂环，没有过度演绎"
	if !v.grade().editable() {
		t.Fatal("valid action rejected")
	}
	v.Fixes = []studioCorrection{{Quote: "未经证实", Replacement: "挂环"}}
	if v.grade().editable() {
		t.Fatal("missing fix")
	}
}
