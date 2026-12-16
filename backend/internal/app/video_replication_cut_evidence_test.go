package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVideoReplicationCutPrintCount(t *testing.T) {
	one := 1
	rows := []replicationPlacement{{1, "product", "surface", &one, "男子高举的包装盒表面印刷图", "旧图案", "包装盒上印新图"}, {2, "product", "visible", &one, "托盘", "旧物", "新实物"}}
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{EndMs: 3300, ProductDisplay: "仅见红色长方形包装盒，实物玩具仍在盒内不可见，属平面包装图案展示"}, {StartMs: 3300, EndMs: 6400, ProductDisplay: "开箱后露出实物", ProductEffect: "light"}}}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{v}, Structure: &VideoReplicationStructure{Skills: []string{"replicate-product"}, Segments: []VideoReplicationStructureSegment{{Index: 1, Presence: "hero", Packaging: true, Placements: rows}}}}
	if err := validateReplicationPlacements("product", v, []videoReplicationAutoSegment{{EndMs: 6400}}, a.Structure); err != nil {
		t.Fatal(err)
	}
	got := a.Structure.Segments[0].Placements
	if *got[0].Count != 0 || *got[1].Count != 1 || one != 1 {
		t.Fatal(got)
	}
	prompt, err := replicationPlacementTimeline(a, "product", videoReplicationTarget{sourceEndMs: 6400})
	if err != nil || !strings.Contains(prompt, "仅换载体") || !strings.Contains(prompt, "包装盒上印新图") || !strings.Contains(prompt, "同屏最多1个") {
		t.Fatal(prompt, err)
	}
	cuts := replicationCuts(v, 0, 6400)
	for _, d := range []string{"实物玩具不可见，随即打开包装盒露出实物", "举着包装盒", "实物可见，包装印花", ""} {
		cuts[0].display = d
		if _, err := replicationOrderedPlacements(1, cuts, []string{"product"}, rows); err == nil {
			t.Fatal(d)
		}
	}
}

func TestVideoReplicationBeamBeforeProjection(t *testing.T) {
	const beam = "触发后前部圆形镜头发出强白光，下部白色面板发光，光束朝前上方射出，但地面投影图像尚未清晰成形。"
	for _, tc := range []struct{ display, kind, want string }{
		{beam, "", "light"}, {beam, "projection", "light"},
		{"顶部黄色圆顶与两根触角尖端发光", "", "light"},
		{beam + "随后木地板的投影图案为卡通森林。", "", "projection"},
		{"地面投影图像尚未形成。", "", ""},
		{"前部镜头未发光，投影画面仍未出现。", "", ""},
		{"包装盒面显示按钮亮起，未见实物玩具本体。", "", ""},
		{"屏幕显示动画，按钮亮起。", "display", "display"},
	} {
		if got := replicationSourceEffect(VideoReplicationSourceShot{ProductDisplay: tc.display, ProductEffect: tc.kind}); got != tc.want {
			t.Errorf("%s: %s -> %s, want %s", tc.display, tc.kind, got, tc.want)
		}
	}
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{EndMs: 9500, ProductDisplay: beam}}}
	s := VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Index: 1, Functions: replicationFunctionFixture(1)[:1]}}}
	s.Segments[0].Functions[0].Result = "地板投影画面出现小马"
	if err := validateReplicationFunctions(v, []videoReplicationAutoSegment{{EndMs: 9500}}, &s, VideoReplicationParameters{}, ""); err == nil {
		t.Fatal("early projection allowed")
	}
}

func TestVideoReplicationCutRequiredKind(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{EndMs: 6400}, {StartMs: 6400, EndMs: 9500, ProductEffect: "light"}, {StartMs: 9500, EndMs: 15000, ProductEffect: "projection"}}}
	seg := []videoReplicationAutoSegment{{StartMs: 6600, EndMs: 15000}}
	cuts := replicationCuts(v, 6600, 15000)
	b, _ := json.Marshal(cuts)
	if len(cuts) != 2 || cuts[0].Start != 6600 || cuts[1].Cut != 2 || !strings.Contains(string(b), `"requiredKind":"light"`) || cuts[1].RequiredKind != "projection" {
		t.Fatal(string(b))
	}
	s := VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Index: 1, Functions: replicationFunctionFixture(1)}}}
	s.Segments[0].Functions[0].Kind = "projection"
	if err := validateReplicationFunctions(v, seg, &s, VideoReplicationParameters{}, ""); err == nil || !strings.Contains(err.Error(), "点亮") {
		t.Fatal(err)
	}
}
