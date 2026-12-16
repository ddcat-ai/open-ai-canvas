package app

import (
	"strings"
	"testing"
)

func TestVideoReplicationPerformanceOrder(t *testing.T) {
	v := VideoReplicationVideoAnalysis{DurationMs: 15000, Shots: []VideoReplicationSourceShot{
		{EndMs: 3292, ProductDisplay: "仅见包装印刷，商品实物未露出"},
		{StartMs: 3292, EndMs: 6375, ProductEffect: "light", ProductDisplay: "开箱时盒内顶部按钮已点亮，双手取出并翻转", SourceView: "转动"},
		{StartMs: 6375, EndMs: 9542, ProductEffect: "light", ProductDisplay: "正面朝相机。起初未发光，约8s 男子按下顶部按钮，前部射出明亮光束，地板投影图像尚未成形"},
		{StartMs: 9542, EndMs: 15000, ProductEffect: "projection", ProjectionView: "away", SourceView: "背面", ProductDisplay: "前景玩具投影图案在中景地板"}}}
	spans := []videoReplicationAutoSegment{{Index: 1, EndMs: 15000}}
	cuts := replicationCuts(v, 0, 15000)
	if !cuts[1].AlreadyLit || cuts[1].Press || !cuts[2].Beam || !cuts[2].Press || cuts[2].SourceView != "正面" || cuts[2].TriggerMs != 8000 {
		t.Fatal(cuts)
	}
	one, zero := 1, 0
	ff := replicationFunctionFixture(3)
	ff[0].Kind = "projection"
	ff[0].Observed = "食指按下按钮，前部射出光束"
	ff[0].Result = "按下侧钮投射出一道绚丽的彩虹光带"
	first := replicationFunction{Cut: 2, Kind: "lighting", Observed: "盒内已经点亮", Origin: "嘴部前方金环", Area: "金环表面", Axis: "头朝左", Result: "按下后发光", Interaction: "按压侧面按钮"}
	seg := VideoReplicationStructureSegment{Index: 1, Presence: "hero", Action: "开箱就按键", Functions: []replicationFunction{ff[1], ff[0], first, ff[0]},
		Placements: []replicationPlacement{{1, "product", "surface", &zero, "盒面印花", "旧图", "换为新图"}, {2, "product", "visible", &one, "手心", "旧物", "翻转展示"}, {3, "product", "visible", &one, "地面，头朝左前方", "旧物", "嘴部射出光束"}, {4, "product", "visible", &one, "地面前景", "旧图", "背向相机投影"}},
		Physical: []replicationPhysicalPlan{
			{2, "转动", "转动", "手接触底部", "四足与机身相连", "双手取出从正面翻转到底部", "light", "matched"},
			{3, "正面", "正面", "四足着地", "侧面圆钮", "按下侧面按钮射出光束", "projection", "adapted"},
			{4, "背面", "背面", "四足着地", "口部出光", "投影照亮地板", "projection", "adapted"},
		}}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{v}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}, Product: map[string]any{"details": "嘴部金环，左侧中部横向排列四枚圆形按钮"}}
	p := VideoReplicationParameters{ProductName: "彩虹小马"}
	for n := 0; n < 2; n++ {
		reconcileReplicationPerformance(v, spans, a.Structure, a.Product, p, "")
		if err := validateReplicationPlacements("product", v, spans, a.Structure); err != nil {
			t.Fatal(err)
		}
		if err := validateReplicationFunctions(v, spans, a.Structure, p, ""); err != nil {
			t.Fatal(err)
		}
		if err := validatePhysicalPlan(v, spans, a.Structure); err != nil {
			t.Fatal(err)
		}
	}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000, Prompt: "开箱时按键，头朝左前方"}}}
	applyReplicationOrderedPerformance(a, spans, b)
	actual := b.Shots[0].Prompt
	if len(a.Structure.Segments[0].Functions) != 3 || strings.Contains(actual, "朝左") || strings.Contains(actual, "开箱时按键") || !strings.Contains(actual, "第三镜") && !strings.Contains(actual, "第3镜") || !strings.Contains(actual, "正面朝向镜头") {
		t.Fatal(actual)
	}
	for _, target := range []videoReplicationTarget{{shotID: videoReplicationNativeShotID}, {shotID: "seg"}} {
		msg, err := replicationFunctionTimeline(a, b, target)
		if err != nil || !strings.Contains(msg, "约8.000秒触发") || !strings.Contains(msg, "侧面按钮") || !strings.Contains(msg, "嘴部正前方沿中轴射出可见光束") || !strings.Contains(msg, "彩虹桥") || strings.Contains(msg, "头朝左") {
			t.Fatal(err, msg)
		}
	}
	// The same geometry must be checked at submission, including edits in other fields.
	s := &a.Structure.Segments[0]
	s.Physical[1].Parts = "背部射出光束"
	if validateReplicationFunctions(v, spans, a.Structure, p, "") == nil {
		t.Fatal("back emission accepted")
	}
	s.Physical[1].Parts = "侧面按钮"
	s.Functions[1].Result = "仅亮灯"
	if validateReplicationFunctions(v, spans, a.Structure, p, "") == nil {
		t.Fatal("missing beam accepted")
	}
	s.Functions[1].Result = "地板投影图案中出现一束光束"
	s.Functions[1].Kind = "projection"
	reconcileReplicationPerformance(v, spans, a.Structure, a.Product, p, "")
	if validateReplicationFunctions(v, spans, a.Structure, p, "") == nil {
		t.Fatal("early image accepted")
	}
}

func TestVideoReplicationPerformanceConflicts(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{StartMs: 5000, EndMs: 9800, ProductEffect: "light", ProductDisplay: "正对相机，约8秒按下开关后射出光束"}}}
	for _, tc := range []struct {
		a, b, at    int64
		beam, press bool
	}{{5000, 7200, 0, false, false}, {7200, 9000, 8000, true, true}, {9000, 9800, 0, true, false}} {
		c := replicationCuts(v, tc.a, tc.b)[0]
		if c.TriggerMs != tc.at || c.Press != tc.press || c.Beam != tc.beam {
			t.Fatal(c)
		}
	}
	spans := []videoReplicationAutoSegment{{Index: 1, StartMs: 5000, EndMs: 9800}}
	p := VideoReplicationParameters{}
	f := replicationFunctionFixture(1)[0]
	for _, tc := range []struct{ kind, why string }{{"spray", "规划写成了喷射"}, {"unknown", "未识别出有效"}, {"", "未识别出有效"}, {"duplicate", "多条演示记录"}} {
		r := f
		r.Kind = tc.kind
		rows := []replicationFunction{r}
		if tc.kind == "duplicate" {
			r.Kind = "light"
			r.Origin = "另一盏灯"
			rows = []replicationFunction{f, r}
		}
		s := &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Index: 1, Functions: rows}}}
		reconcileReplicationPerformance(v, spans, s, nil, p, "")
		err := validateReplicationFunctions(v, spans, s, p, "")
		if err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Fatal(tc.kind, err)
		}
		retry := replicationCorrectionPrompt(*s, err)
		if !strings.Contains(retry, tc.why) || !strings.Contains(retry, r.Origin) {
			t.Fatal(retry)
		}
	}
}
