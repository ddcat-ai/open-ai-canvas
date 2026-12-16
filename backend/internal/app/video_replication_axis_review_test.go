package app

import (
	"slices"
	"strings"
	"testing"
)

func replicationAxisSampleEvidence(cells []int) []replicationAxisObservation {
	var out []replicationAxisObservation
	for _, cell := range cells {
		out = append(out, replicationAxisObservation{Cell: cell, Source: "远离镜头", Body: "远离镜头", Origin: "口部", Landing: "远离镜头", Evidence: "尾朝相机，光束从口鼻前端延伸至远端木地板"})
	}
	return out
}

func TestVideoReplicationAxisReview(t *testing.T) {
	w := replicationReviewWindow{End: 15000, Count: 4}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Shots: []VideoReplicationSourceShot{{EndMs: 9542}, {StartMs: 9542, EndMs: 15000}}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Functions: replicationFunctionFixture(1)}}}}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000}}}
	exp := replicationFunctionSamples(a, b, w, 15000, 15000)
	if len(exp) != 2 || len(exp[0].AxisCells) != 0 || !slices.Equal(exp[1].AxisCells, []int{24, 30, 36}) {
		t.Fatal(exp)
	}
	if prompt := replicationFunctionReviewPrompt(exp); !strings.Contains(prompt, "鬃毛") || !strings.Contains(prompt, `"axisCells":[24,30,36]`) {
		t.Fatal(prompt)
	}
	for _, test := range []struct {
		name, want string
		change     func([]replicationAxisObservation) []replicationAxisObservation
	}{
		{"correct", "pass", func(o []replicationAxisObservation) []replicationAxisObservation { return o }},
		{"no axis", "skipped", func(o []replicationAxisObservation) []replicationAxisObservation { return nil }},
		{"missing last", "skipped", func(o []replicationAxisObservation) []replicationAxisObservation { return o[:2] }},
		{"repeat", "skipped", func(o []replicationAxisObservation) []replicationAxisObservation { o[1] = o[0]; return o }},
		{"uncertain", "skipped", func(o []replicationAxisObservation) []replicationAxisObservation { o[1].Origin = "不确定"; return o }},
		{"rainbow alone", "skipped", func(o []replicationAxisObservation) []replicationAxisObservation {
			o[1].Evidence = "地面可见彩虹桥"
			return o
		}},
		{"missing source", "skipped", func(o []replicationAxisObservation) []replicationAxisObservation { o[1].Source = ""; return o }},
		{"mane", "fail", func(o []replicationAxisObservation) []replicationAxisObservation {
			o[1].Body = "左"
			o[1].Origin = "鬃毛"
			o[1].Evidence = "侧身朝左，光柱由鬃毛射向远端地板"
			return o
		}},
		{"top", "fail", func(o []replicationAxisObservation) []replicationAxisObservation { o[1].Origin = "头顶"; return o }},
		{"side", "fail", func(o []replicationAxisObservation) []replicationAxisObservation { o[1].Body = "左"; return o }},
		{"landing", "fail", func(o []replicationAxisObservation) []replicationAxisObservation { o[1].Landing = "右"; return o }},
		{"source", "fail", func(o []replicationAxisObservation) []replicationAxisObservation { o[1].Source = "右"; return o }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111", "111111111", "111111111", "111111111"}, Issues: []videoReplicationProductIssue{}}
			checkReplicationFunctionFindings(&r, w, exp, []replicationFunctionFinding{{Cell: 1, Status: "ok", Evidence: "前端亮起"}, {Cell: 24, Status: "ok", Evidence: "彩虹桥", Axis: test.change(replicationAxisSampleEvidence(exp[1].AxisCells))}})
			w.Reports = []replicationTargetReport{r}
			got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, 15000)[0]
			if got.Status != test.want {
				t.Fatalf("got %+v want %s", got, test.want)
			}
			if got.Status == "fail" && got.Issues[0].Start != replicationPairSample(w, 29) {
				t.Fatal(got.Issues)
			}
		})
	}
}

func TestVideoReplicationAxisReviewScope(t *testing.T) {
	for _, expect := range []string{"投影成像：镜头朝墙面", "点亮：嘴部亮起", "喷射：口鼻"} {
		if len(replicationProjectionCells(replicationFunctionSample{Cells: []int{2, 3}, Expect: expect})) != 0 {
			t.Fatal(expect)
		}
	}
	for n := 1; n <= 3; n++ {
		cells := []int{3, 4, 5}[:n]
		if !slices.Equal(replicationProjectionCells(replicationFunctionSample{Cells: cells, Expect: "投影成像：嘴部"}), cells) {
			t.Fatal(cells)
		}
	}
}
