package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationSkillsRouting(t *testing.T) {
	for _, tc := range []struct {
		kind, mode, want string
		dance            bool
	}{
		{"product", "product", "product", false}, {"model", "model", "model", false}, {"apparel", "clothing", "apparel", false},
		{"face", "face", "face", false}, {"background", "background", "background", false}, {"product", "precise-product", "product,precise-product", false},
		{"model", "precise-person", "model,precise-person", false}, {"model,product", "combination", "combination,product,model", false},
		{"background,model,apparel", "combination", "combination,model,apparel,background,dance", true},
	} {
		p := VideoReplicationParameters{ReplaceMode: tc.mode, Dance: tc.dance}
		if got := strings.Join(replicationSkillIDs(tc.kind, p), ","); got != tc.want {
			t.Fatalf("%s: %s", tc.mode, got)
		}
		for _, stage := range []string{"inspect", "plan", "generate", "review"} {
			for _, id := range strings.Split(tc.want, ",") {
				if !strings.Contains(replicationSkillText(tc.kind, p, stage), replicationSkillLibrary[id][stage]) {
					t.Fatal(stage, tc)
				}
			}
		}
		p.ViralSource = "viral"
		if len(replicationSkillTrace(tc.kind, p)) > 0 {
			t.Fatal("script route leaked")
		}
	}
}

func TestVideoReplicationSkillsSavedJob(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", Model: "seedance2.0-fast-Y"}
	spec, _ := videoReplicationKnowledgeSpecByID("seedance")
	k := &videoReplicationActiveKnowledge{ID: spec.id, Name: spec.name, Content: spec.content}
	if !strings.Contains(replicationSkillKnowledge(k, p).Name, "2.0") {
		t.Fatal("wrong version")
	}
	k.Content = "custom"
	if replicationSkillKnowledge(k, p) != k {
		t.Fatal("lost admin template")
	}
	var fixture struct {
		Params  VideoReplicationParameters
		Board   VideoReplicationStoryboard
		Quality VideoReplicationQuality
	}
	if path := os.Getenv("REPLICATION_SKILLS_CASE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &fixture) != nil {
			t.Fatal("fixture")
		}
		if replacementFailure("product", fixture.Params, &fixture.Quality) == "" {
			t.Fatal("historical failure accepted")
		}
		shot := fixture.Board.Shots[0]
		refs := []map[string]string{{"category": model.VideoReplicationAssetProductImage}}
		prompt := replicationSkillEdit("product", fixture.Params, shot, fixture.Board, "", refs) + videoReplicationProductCoverage("product", fixture.Params, fixture.Board, shot.ID, refs)
		for _, term := range []string{"瓢虫玩具", "独角兽", "前景地面", "投影区", "@图片1"} {
			if !strings.Contains(prompt, term) {
				t.Fatal(term, prompt)
			}
		}
		if strings.Contains(prompt, "咀嚼吞咽") {
			t.Fatal("irrelevant action")
		}
	}
}

func TestVideoReplicationSkillsPlacements(t *testing.T) {
	one, zero := 1, 0
	rows := []replicationPlacement{
		{1, "product", "surface", &zero, "头顶双手", "旧盒印刷", "棕纸盒"},
		{2, "product", "visible", &one, "双手托起", "旧外壳", "露出独角兽"},
		{3, "product", "visible", &one, "地板", "光束", "手触侧钮"},
		{4, "product", "visible", &one, "前景地面", "光束投影", "原位一只独角兽，恢复周围木纹"},
	}
	video := VideoReplicationVideoAnalysis{DurationMs: 15000}
	for i, x := range []int64{3300, 6400, 9500, 15000} {
		video.Shots = append(video.Shots, VideoReplicationSourceShot{StartMs: []int64{0, 3300, 6400, 9500}[i], EndMs: x})
	}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{video}, Structure: &VideoReplicationStructure{Skills: []string{"replicate-product"}, Segments: []VideoReplicationStructureSegment{{Index: 1, Presence: "hero", Packaging: true, Placements: rows}}}}
	seg := []videoReplicationAutoSegment{{Index: 1, EndMs: 15000}}
	if err := validateReplicationPlacements("product", video, seg, a.Structure); err != nil {
		t.Fatal(err)
	}
	prompt, err := replicationPlacementTimeline(a, "product", videoReplicationTarget{sourceEndMs: 15000})
	if err != nil || !strings.Contains(prompt, "9.500–15.000秒 商品同屏最多1个") || !strings.Contains(prompt, "前景地面") || !strings.Contains(prompt, "清除光束投影") {
		t.Fatal(prompt, err)
	}
	t.Log(prompt)
	for _, bad := range [][]replicationPlacement{rows[:3], append(append([]replicationPlacement{}, rows...), rows[3]), {{1, "product", "unknown", &one, "桌面", "", "新品"}}, {{1, "product", "visible", nil, "桌面", "", "新品"}}} {
		if _, err := replicationOrderedPlacements(1, replicationCuts(video, 0, 15000), []string{"product"}, bad); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := replicationOrderedPlacements(1, replicationCuts(video, 0, 15000), []string{"product", "model"}, rows); err == nil {
		t.Fatal("omitted combination target")
	}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000}}}
	seen := map[string][]replicationSeenSample{"product": {{0, 0}, {4000, 1}, {7100, 1}}}
	for _, want := range []string{"skipped", "pass"} {
		checks := []VideoReplicationQualityCheck{{Name: replacementCheckName("product"), Status: "pass"}}
		checkReplicationCutCoverage(checks, a, b, seen)
		if checks[0].Status != want {
			t.Fatal(checks)
		}
		seen["product"] = append(seen["product"], replicationSeenSample{14400, 1})
	}
}
