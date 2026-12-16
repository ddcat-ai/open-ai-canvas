package app

import (
	"strings"
	"testing"
)

func TestStudioGitDirectors(t *testing.T) {
	cfg := VideoReplicationSetting{}
	total, routes := 0, 0
	for _, sp := range videoScriptKnowledgeSpecs {
		if sp.scope == "model" {
			continue
		}
		if sp.github != nil {
			total++
			g := sp.github
			if len(g.Routes) == 0 || len(g.Commit) != 40 || g.Files[g.Path] == "" || !strings.Contains(g.Files["LICENSE"], "ermission is hereby granted") {
				t.Error(sp.id)
			}
			for _, key := range []string{g.Story, g.Shots} {
				if p := g.passage(key, 1700); gitExampleTime.MatchString(p) || len([]rune(p)) < 48 || strings.Contains(p, "://") {
					t.Errorf("%s %q", key, p)
				}
			}
			continue
		}
		routes++
		if len(sp.originals) == 0 {
			t.Error("missing route", sp.id)
		}
	}
	t.Log(total, routes)
	p := VideoReplicationParameters{Workspace: "script", TargetSeconds: 30, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, StudioChoices: viralStudioChoices{Creative: "ancient-absurd-commerce", Skill: "sales-script", Hook: "giant-entry"}}}
	cards := cfg.studioCards(p)
	story, shots := cfg.gitReadings(cards, false), cfg.gitReadings(cards, true)
	seen := map[string]bool{}
	for i, r := range story {
		if seen[r.ID] || len(r.Passage) < 30 {
			t.Fatal(r.ID)
		}
		seen[r.ID] = true
		if r.ID == "github:product-video-ad" && (!strings.Contains(r.Passage, "按本片分配") || !strings.Contains(r.Passage, "一个镜头只讲一件事")) {
			t.Error(r.Passage)
		}
		if r.ID == "github:drama" && (!strings.Contains(r.Passage, "Hook 六分类") || !strings.Contains(shots[i].Passage, "表演的生命")) {
			t.Fatal(r, shots[i])
		}
	}
	for _, id := range []string{"github:product-video-ad", "github:drama", "github:sales", "github:ad-creative", "github:drama-writing"} {
		if !seen[id] {
			t.Error(id)
		}
	}
	cfg.ScriptKnowledge = []VideoScriptKnowledgeBase{{ID: "github:drama", Enabled: false}, {ID: "github:sales", Enabled: true, Content: "补充验证"}}
	for _, r := range cfg.gitReadings(cards, true) {
		if r.ID == "github:drama" || r.ID == "github:sales" && r.Supplement != "补充验证" {
			t.Error(r.ID)
		}
	}
}

func TestStudioOptionOriginals(t *testing.T) {
	cfg := VideoReplicationSetting{}
	n := 0
	for _, v := range cfg.scriptKnowledgeViews() {
		if v.Scope != "studio" {
			continue
		}
		n++
		items := []*videoScriptActiveKnowledge{{ID: v.ID, Scope: v.Scope}}
		for _, shots := range []bool{false, true} {
			readings := cfg.gitReadings(items, shots)
			if len(readings) == 0 || len(readings) != len(v.GitHubIDs) {
				t.Fatal(v.ID)
			}
			for i, r := range readings {
				if r.ID != v.GitHubIDs[i] || r.Passage == "" {
					t.Fatal(v.ID, r.ID)
				}
			}
		}
	}
	if n != 363 {
		t.Fatal(n)
	}
}
