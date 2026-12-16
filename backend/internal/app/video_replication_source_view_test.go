package app

import (
	"strings"
	"testing"
)

func TestVideoReplicationSourceViewAcrossCuts(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{
		{EndMs: 2500, SourceView: "转动", ShotSize: "垂直俯拍", Action: "双手开箱将商品转向镜头展示正面", ProductDisplay: "俯视取出，转动至正面，亮灯", ProductEffect: "light"},
		{StartMs: 2500, EndMs: 5100, SourceView: "正面", ProductEffect: "light", ProductDisplay: "地板上正面朝相机，约4秒按压后射出光束"},
		{StartMs: 5100, EndMs: 9000, SourceView: "背面", ProductEffect: "projection", ProjectionView: "away", ProductDisplay: "背朝相机在木地板投出动画"},
	}}
	spans := []videoReplicationAutoSegment{{Index: 1, EndMs: 9000}}
	profile := map[string]any{"visualRole": "body", "appearance": "一只白色彩虹独角兽，四短足", "details": "体侧一排圆点，口鼻前方一枚金色圆形面"}
	p := VideoReplicationParameters{ProductName: "彩虹小马"}
	sample := func() *VideoReplicationStructure {
		one := 1
		s := VideoReplicationStructureSegment{Index: 1, Match: "新品资料仅描述外观，未见投影功能"}
		for k := 1; k <= 3; k++ {
			s.Physical = append(s.Physical, replicationPhysicalPlan{k, "俯视", "左侧身朝向镜头", "四足接触地板", "体侧彩色圆点", "展示左侧面", "none", "adapted"})
			s.Placements = append(s.Placements, replicationPlacement{k, "product", "visible", &one, "画面中间", "原图", "不出光"})
			s.Functions = append(s.Functions, replicationFunction{Cut: k, Kind: v.Shots[k-1].ProductEffect, Observed: "原片有演示", Result: "不运行", Exception: "新品素材未显示运行状态"})
		}
		return &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{s}}
	}
	s := sample()
	if validatePhysicalPlan(v, spans, s) == nil || validateReplicationFunctions(v, spans, s, p, "") == nil {
		t.Fatal("original should fail")
	}
	alignReplicationSourceViews(v, spans, s, profile, p, "")
	reconcileReplicationPerformance(v, spans, s, profile, p, "")
	if err := validateReplicationFunctions(v, spans, s, p, ""); err != nil {
		t.Fatal(err)
	}
	if err := validatePhysicalPlan(v, spans, s); err != nil {
		t.Fatal(err)
	}
	plan := s.Segments[0]
	if plan.Physical[0].View != "转动" || !strings.Contains(plan.Physical[0].Action, "转到正面") || plan.Physical[1].View != "正面" || plan.Physical[2].View != "背面" || !strings.Contains(plan.Functions[2].Result, "彩虹桥") {
		t.Fatal(plan)
	}
	for _, k := range []string{"appearance", "details", "visualRole", "user", "multiple", "unconfirmed", "artwork"} {
		s = sample()
		d := map[string]any{}
		for key, x := range profile {
			if key != k {
				d[key] = x
			}
		}
		brief := ""
		switch k {
		case "user":
			brief = "仅展示外观"
		case "multiple":
			*s.Segments[0].Placements[0].Count = 2
		case "unconfirmed":
			s.Segments[0].Physical[0].Fit = "unknown"
		case "artwork":
			d["effectArtwork"] = "包装指定的图案"
		}
		alignReplicationSourceViews(v, spans, s, d, p, brief)
		if s.Segments[0].Functions[0].Exception == "" {
			t.Fatal(k)
		}
	}
}
func TestVideoReplicationSourceViewMovingFurniture(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{EndMs: 4000, SourceView: "转动", ProductDisplay: "手托椅背，从正面转到背面"}}}
	spans := []videoReplicationAutoSegment{{Index: 1, EndMs: 4000}}
	one := 1
	seg := VideoReplicationStructureSegment{Index: 1, Physical: []replicationPhysicalPlan{{1, "正面", "正面", "手托木椅", "靠背与支架相连", "双手转动整件", "none", "matched"}}, Placements: []replicationPlacement{{1, "product", "visible", &one, "手上", "旧物", "转动木椅"}}}
	s := &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}
	alignReplicationSourceViews(v, spans, s, nil, VideoReplicationParameters{}, "")
	if err := validatePhysicalPlan(v, spans, s); err != nil || !strings.Contains(s.Segments[0].Physical[0].Action, "从正面随原片转到背面") || len(s.Segments[0].Functions) != 0 {
		t.Fatal(err, s)
	}
}
