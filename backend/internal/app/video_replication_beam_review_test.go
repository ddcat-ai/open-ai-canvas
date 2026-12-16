package app

import (
	"slices"
	"strings"
	"testing"
)

func replicationMouthBeamFixture() (replicationFunction, replicationCut) {
	f := replicationFunction{Cut: 3, Kind: "light", Origin: "唯一出光口固定在嘴部正前方中央，光沿口鼻中轴射出", Result: "按下后前方射出明亮光束", Interaction: "食指按下再松开"}
	c := replicationCut{Cut: 3, Start: 6375, End: 9542, SourceView: "正面", TriggerMs: 8000, Press: true}
	return f, c
}

func TestVideoReplicationBeamReviewTiming(t *testing.T) {
	f, c := replicationMouthBeamFixture()
	w := replicationReviewWindow{End: 15000, Count: 4}
	s, ok := replicationSampleFunction(f, c, w, 15000, 15000)
	if !ok || !s.Beam || !s.Front || !s.Press || !slices.Equal(s.Cells, []int{20, 21, 22, 23}) || !slices.Equal(s.AxisCells, []int{22}) {
		t.Fatal(s)
	}
	if p := replicationFunctionReviewPrompt([]replicationFunctionSample{s}); !strings.Contains(p, "按键") || !strings.Contains(p, `"triggerMs":8000`) || !strings.Contains(p, "背部") {
		t.Fatal(p)
	}
	for _, w := range []replicationReviewWindow{{Start: 6000, End: 7900, Count: 1}, {Start: 9542, End: 15000, Count: 1}} {
		if _, ok := replicationSampleFunction(f, c, w, 15000, 15000); ok {
			t.Fatal("required beam outside its active interval", w)
		}
	}
	w = replicationReviewWindow{Start: 3800, End: 5300, Count: 1}
	s, ok = replicationSampleFunction(f, c, w, 15000, 7500)
	if !ok || !slices.Equal(s.Cells, []int{3, 4, 5, 6}) || !slices.Equal(s.AxisCells, []int{5}) {
		t.Fatal("scaled sample times", s)
	}
	later := replicationReviewWindow{Start: 8100, End: 9500, Count: 1}
	if laterSample, ok := replicationSampleFunction(f, c, later, 15000, 15000); !ok || laterSample.Press || !laterSample.Beam {
		t.Fatal("later window must not repeat the press", laterSample)
	}
	continued := c
	continued.RequiredKind, continued.Beam, continued.Press, continued.TriggerMs = "light", true, false, 0
	if laterSample, ok := replicationSampleFunction(f, continued, later, 15000, 15000); !ok || laterSample.Press || !laterSample.Beam {
		t.Fatal("continued beam", laterSample)
	}
	continued.Beam = false
	if before, ok := replicationSampleFunction(f, continued, w, 15000, 7500); !ok || before.Beam || before.Press {
		t.Fatal("pre-trigger slice must not inherit beam", before)
	}
	continued.AlreadyLit = true
	if opening, ok := replicationSampleFunction(f, continued, w, 15000, 7500); !ok || opening.Beam || opening.Press {
		t.Fatal("unboxing light must not require a beam or button press", opening)
	}
	for _, result := range []string{"开箱后点亮", "口鼻亮起，未见光束", "只有指示灯发光，无光束"} {
		f.Result = result
		if s, ok := replicationSampleFunction(f, c, w, 15000, 7500); !ok || s.Beam || len(s.AxisCells) > 0 || s.Cells[0] != 1 {
			t.Fatal("ordinary light", s)
		}
	}
	f.Origin, f.Result = "前置手电筒", "射出一束光束"
	if s, ok := replicationSampleFunction(f, c, w, 15000, 7500); !ok || s.Beam {
		t.Fatal(s)
	}
}

func TestVideoReplicationBeamReviewVerdict(t *testing.T) {
	w := replicationReviewWindow{End: 15000, Count: 4}
	f, c := replicationMouthBeamFixture()
	for _, tc := range []struct {
		name, want string
		trigger    int64
		change     func(*replicationFunctionFinding)
	}{
		{"post trigger", "pass", 8000, nil},
		{"unknown trigger with evidence", "pass", 0, nil},
		{"unknown trigger lacks axis", "skipped", 0, func(o *replicationFunctionFinding) { o.Axis = nil }},
		{"between samples", "skipped", 9510, nil},
		{"before trigger", "skipped", 8000, func(o *replicationFunctionFinding) { o.Cell = 19 }},
		{"axis before trigger", "skipped", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Cell = 19 }},
		{"back", "fail", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Origin = "背部" }},
		{"no light", "fail", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Origin = "无光" }},
		{"wrong pose", "fail", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Body = "右" }},
		{"all agree but reversed", "fail", 8000, func(o *replicationFunctionFinding) {
			o.Axis[0].Source, o.Axis[0].Body, o.Axis[0].Landing = "远离镜头", "远离镜头", "远离镜头"
		}},
		{"unknown", "skipped", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Origin = "不确定" }},
		{"unclear detail", "skipped", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Evidence = "光束出口看不清" }},
		{"light only", "skipped", 8000, func(o *replicationFunctionFinding) { o.Axis[0].Evidence = "嘴部点亮" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.TriggerMs = tc.trigger
			s, ok := replicationSampleFunction(f, c, w, 15000, 15000)
			if !ok {
				t.Fatal("no beam requirement")
			}
			obs := replicationFunctionFinding{Cell: 22, Status: "ok", Evidence: "按下后嘴部出现光束", Axis: []replicationAxisObservation{{Cell: 22, Origin: "口部", Source: "朝向镜头", Body: "朝向镜头", Landing: "朝向镜头", Evidence: "光束从嘴部中心射向相机"}}}
			if tc.change != nil {
				tc.change(&obs)
			}
			report := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111", "111111111", "111111111", "111111111"}, Issues: []videoReplicationProductIssue{}}
			checkReplicationFunctionFindings(&report, w, []replicationFunctionSample{s}, []replicationFunctionFinding{obs})
			w.Reports = []replicationTargetReport{report}
			got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, 15000)[0]
			if got.Status != tc.want || tc.want == "fail" && (len(got.Issues) == 0 || got.Issues[0].Start != replicationPairSample(w, 21)) {
				t.Fatal(got)
			}
		})
	}
}
