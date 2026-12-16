package app

import "testing"

func replicationDepthFixture() VideoReplicationSourceShot {
	return VideoReplicationSourceShot{
		StartMs: 9542, EndMs: 15000, ProductEffect: "projection", ProjectionView: "away", SourceView: "正面",
		Composition:    "投影仪前景底部锚点，投影画面填充中景地面，幼儿动线贯穿投影区，房间元素构成纵深框架。",
		ProductDisplay: "瓢虫投影仪静置于画面底部中央地板上，前置镜头朝前上方投射；光束在前方木地板上展开为大面积彩色动画画面。",
	}
}

func TestVideoReplicationDepthCut(t *testing.T) {
	sh := replicationDepthFixture()
	for _, tc := range []struct {
		name, want string
		change     func(*VideoReplicationSourceShot)
	}{
		{"front mounted, receding image", "背面", nil},
		{"camera facing", "正面", func(s *VideoReplicationSourceShot) { s.ProjectionView = "toward" }},
		{"explicit left", "正面", func(s *VideoReplicationSourceShot) { s.ProjectionView = "left" }},
		{"missing ray", "正面", func(s *VideoReplicationSourceShot) { s.ProjectionView = "" }},
		{"missing receiver", "正面", func(s *VideoReplicationSourceShot) {
			s.Composition = "投影仪前景底部锚点，房间呈现纵深"
		}},
		{"no emitter", "正面", func(s *VideoReplicationSourceShot) { s.ProductDisplay = "画面底部玩具发出光束" }},
		{"lateral lens", "正面", func(s *VideoReplicationSourceShot) { s.Action = "侧置镜头朝右侧投射" }},
		{"mirror", "正面", func(s *VideoReplicationSourceShot) { s.Action = "反射镜将光束折返" }},
		{"reverse emission", "正面", func(s *VideoReplicationSourceShot) { s.Action = "光束来自背部" }},
		{"rotating", "转动", func(s *VideoReplicationSourceShot) { s.SourceView = "转动" }},
		{"oblique rear", "斜后", func(s *VideoReplicationSourceShot) { s.SourceView = "斜后" }},
		{"light", "正面", func(s *VideoReplicationSourceShot) { s.ProductEffect = "light" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shot := sh
			if tc.change != nil {
				tc.change(&shot)
			}
			v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{shot}}
			for _, window := range [][2]int64{{0, 15000}, {11000, 14000}} {
				cuts := replicationCuts(v, window[0], window[1])
				if len(cuts) != 1 || cuts[0].SourceView != tc.want || v.Shots[0].SourceView != shot.SourceView {
					t.Fatal(cuts, shot)
				}
			}
		})
	}
}

func TestVideoReplicationDepthPhysicalPlan(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{replicationDepthFixture()}}
	spans := []videoReplicationAutoSegment{{Index: 1, StartMs: 9542, EndMs: 15000}}
	one := 1
	for _, tc := range []struct {
		view, action string
		valid        bool
	}{
		{"背面", "机身朝纵深，向远处投出画面", true},
		{"斜后", "保持头远尾近，口部朝远处", true},
		{"背面/斜后", "保持静止，持续从嘴部输出彩虹光影覆盖地面", true},
		{"斜后／背面", "保持头远尾近，口部朝远处", true},
		{"正面/背面", "机身朝纵深，向远处投出画面", false},
		{"左侧/背面", "沿画面左侧投射", false},
		{"左侧", "沿画面左侧投射", false},
		{"背面", "机身面向相机，背部射出光束", false},
		{"背面", "侧面出光口向外投射", false},
	} {
		seg := VideoReplicationStructureSegment{Index: 1, Presence: "hero",
			Placements: []replicationPlacement{{1, "product", "visible", &one, "画面底部", "原商品外观", "头部背离相机，投射画面"}},
			Physical:   []replicationPhysicalPlan{{1, "正面", tc.view, "四足触地", "头部和机身同向", tc.action, "projection", "adapted"}},
			Functions:  []replicationFunction{{Cut: 1, Kind: "projection", Observed: "前置光源投影", Axis: "背向镜头", Origin: replicationMouthOrigin, Area: "中景地板", Result: "地板出现动画", Interaction: "人物走入受光区"}},
		}
		s := &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}
		for i := 0; i < 2; i++ {
			alignReplicationSourceViews(v, spans, s, nil, VideoReplicationParameters{}, "")
			err := validatePhysicalPlan(v, spans, s)
			if (err == nil) != tc.valid {
				t.Fatal(tc, err, s)
			}
			if tc.valid {
				plan := s.Segments[0].Physical[0]
				if plan.View != "背面" || plan.SourceView != "背面" || plan.Action != tc.action {
					t.Fatal(tc, plan)
				}
			}
		}
	}
	// Also normalize compound rear view when source shot already recorded rear view.
	rearShot := replicationDepthFixture()
	rearShot.SourceView = "背面"
	vRear := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{rearShot}}
	seg := VideoReplicationStructureSegment{Index: 1, Presence: "hero",
		Placements: []replicationPlacement{{1, "product", "visible", &one, "画面底部", "原商品外观", "头部背离相机，投射画面"}},
		Physical:   []replicationPhysicalPlan{{1, "背面", "背面/斜后", "四足触地", "头部和机身同向", "保持静止，持续从嘴部输出彩虹光影覆盖地面", "projection", "adapted"}},
		Functions:  []replicationFunction{{Cut: 1, Kind: "projection", Observed: "前置光源投影", Axis: "背向镜头", Origin: replicationMouthOrigin, Area: "中景地板", Result: "地板出现动画", Interaction: "人物走入受光区"}},
	}
	sRear := &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}
	alignReplicationSourceViews(vRear, spans, sRear, nil, VideoReplicationParameters{}, "")
	if err := validatePhysicalPlan(vRear, spans, sRear); err != nil {
		t.Fatalf("rear compound view failed: %v", err)
	}
	if got := sRear.Segments[0].Physical[0]; got.SourceView != "背面" || got.View != "背面" {
		t.Fatalf("unexpected rear normalization: %+v", got)
	}
}
