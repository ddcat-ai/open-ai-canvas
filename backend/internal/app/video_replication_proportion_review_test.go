package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationProportionBindings(t *testing.T) {
	n := 1
	p := replicationPlacement{Cut: 1, Count: &n, Target: "product", State: "visible", At: "前景"}
	a := &VideoReplicationAnalysis{Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{
		Placements: []replicationPlacement{p}, Functions: []replicationFunction{{Cut: 1, Kind: "projection", Origin: replicationMouthOrigin}},
	}}}}
	refs := []map[string]string{{"category": model.VideoReplicationAssetProductImage, "assetId": "new"}}
	c := replicationCut{Cut: 1, RequiredKind: "projection"}
	prompt := replicationBodyBinding(a, refs, c, p)
	for _, want := range []string{"@图片1", "等比", "长宽高", "末帧", "旧外壳", "嘴部正前方", "胸腹"} {
		if !strings.Contains(prompt, want) {
			t.Fatal(want, prompt)
		}
	}
	f := &a.Structure.Segments[0].Functions[0]
	f.Origin, f.Result, f.Area = "镜头，非嘴部", "投出带口鼻的图案", "地板"
	if got := replicationBodyBinding(a, refs, c, p); strings.Contains(got, "嘴部") {
		t.Fatal(got)
	}
	c.End = 1000
	s, ok := replicationSampleFunction(*f, c, replicationReviewWindow{Count: 1, End: 1000}, 1000, 1000)
	if !ok || len(replicationProjectionCells(s)) != 0 {
		t.Fatal("artwork is not the outlet", s)
	}
}

func TestVideoReplicationProportionEmitterReview(t *testing.T) {
	w := replicationReviewWindow{Count: 1, End: 1000}
	s := replicationFunctionSample{Cells: []int{9}, Expect: "投影成像：嘴部"}
	for _, tc := range []struct{ origin, evidence, want string }{
		{"胸口", "胸口发射光束", "fail"},
		{"口部", "光束从胸口射出，嘴部无光", "fail"},
		{"口部", "嘴部出光，身体也射出第二束光", "fail"},
		{"口部", "光束从嘴部发出但嘴部发生偏移", "fail"},
		{"口部", "光束从嘴部中心射出，胸口只是反光", "pass"},
		{"口部", "光束由口鼻射出，光束在胸口反光", "pass"},
		{"口部", "光束从嘴部射出而非胸口射出，嘴部未偏移", "pass"},
		{"口部", "并非从胸口射出，光束从口鼻朝远端延伸", "pass"},
		{"口部", "嘴部未见光束", "skipped"},
		{"口部", "嘴部仅有光束反光", "skipped"},
		{"口部", "胸口有高光，口鼻被遮挡", "skipped"},
	} {
		o := replicationAxisSampleEvidence([]int{9})
		o[0].Origin, o[0].Evidence = tc.origin, tc.evidence
		r := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111"}, Issues: []videoReplicationProductIssue{}}
		checkReplicationFunctionFindings(&r, w, []replicationFunctionSample{s}, []replicationFunctionFinding{{Cell: 9, Status: "ok", Evidence: "彩虹桥画面", Axis: o}})
		w.Reports = []replicationTargetReport{r}
		got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, w.End)[0]
		if got.Status != tc.want || tc.want == "fail" && (len(got.Issues) != 1 || got.Issues[0].Start != replicationPairSample(w, 8)) {
			t.Fatal(tc, got)
		}
	}
}

func TestVideoReplicationProportionBodyReview(t *testing.T) {
	w := replicationReviewWindow{Count: 1, End: 1000}
	s := replicationPhysicalSample{Cells: []int{9}}
	s.focusBodies(replicationCut{display: "片尾底边"}, replicationPlacement{})
	for _, tc := range []struct{ evidence, issue string }{
		{"前景仍有旧外壳", "旧实物残留"},
		{"机身被压扁", "比例偏差"},
		{"侧面机身明显拉长", "比例偏差"},
		{"底边四足白马，旧外壳已清除", ""},
		{"白马头身未压扁，未见旧壳残留", ""},
	} {
		r := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111"}, Issues: []videoReplicationProductIssue{}}
		checkReplicationBodies(&r, []string{"1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P"}, w, s, []replicationBodyFinding{{Cell: 9, State: "N", Evidence: tc.evidence}})
		if tc.issue == "" {
			if !r.Compared || len(r.Issues) > 0 {
				t.Fatal(tc, r)
			}
		} else if len(r.Issues) != 1 || !strings.Contains(r.Issues[0].Evidence, tc.issue) || r.Issues[0].Start != replicationPairSample(w, 8) {
			t.Fatal(tc, r)
		}
	}
}
