package app

import (
	"strings"
	"testing"
)

func TestVideoReplicationDirectionVerdictWire(t *testing.T) {
	var reply struct {
		Targets []replicationSkillReview `json:"targets"`
	}
	const raw = `{"targets":[{"target":"product","compared":true,"sheets":["111111XXX"],"pairs":["1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1O 1/1O 1/1O"],"issues":[{"start":10.29,"end":15,"evidence":"嘴部向左，投影方向错误"}]}]}`
	if err := ecommerceParseJSON(raw, &reply); err != nil || len(reply.Targets) != 1 {
		t.Fatal(err)
	}
	w := replicationReviewWindow{End: 15000, Count: 1}
	w.Reports = []replicationTargetReport{reply.Targets[0].checkedReport(w)}
	got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, 15000)[0]
	if got.Status != "fail" || !strings.Contains(got.Detail, "嘴部向左") || !strings.Contains(got.Detail, "10.3") {
		t.Fatal(got)
	}
}

func TestVideoReplicationProjectionAxisFromScene(t *testing.T) {
	sh := VideoReplicationSourceShot{StartMs: 9542, EndMs: 15000, ProductEffect: "projection", Composition: "低前景商品引导视线到中后景幼儿，宽景展示使用场景和投影覆盖范围"}
	if got := replicationProductAppearance("白身独角兽玩具，左侧视，金角与前置金喇叭口，侧排四色钮，彩鬃尾"); strings.Contains(got, "左侧视") || !strings.Contains(got, "侧排四色钮") {
		t.Fatal(got)
	}
	for _, tc := range []struct{ view, expect string }{{"", "背向镜头"}, {"left", "画面左侧"}, {"right", "画面右侧"}, {"toward", "正面朝向镜头"}} {
		sh.ProjectionView = tc.view
		v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{sh}}
		s := VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Index: 1, Functions: []replicationFunction{{Cut: 1, Kind: "projection", Observed: "前景投向幼儿脚下", Axis: "独角兽保持头朝左前方", Origin: "鬃毛", Area: "地板", Result: "小马跑过彩虹桥", Interaction: "幼儿走入光区"}}}}}
		alignReplicationProjectors(v, []videoReplicationAutoSegment{{EndMs: 15000}}, &s, nil, "彩虹小马")
		a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{v}, Structure: &s}
		b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000}}}
		text, err := replicationFunctionTimeline(a, b, videoReplicationTarget{})
		if err != nil || !strings.Contains(text, tc.expect) || !strings.Contains(text, "嘴部正前方中央") || strings.Contains(text, "头朝左前方") || !strings.Contains(text, "彩虹桥") {
			t.Fatal(err, text)
		}
	}
}
