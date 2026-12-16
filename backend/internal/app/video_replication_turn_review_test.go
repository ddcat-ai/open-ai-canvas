package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestVideoReplicationPhysicalReviewTurn(t *testing.T) {
	w := replicationReviewWindow{Count: 4, End: 15000}
	seg := VideoReplicationStructureSegment{
		Placements: []replicationPlacement{{Cut: 2, Target: "product", State: "visible"}},
		Physical:   []replicationPhysicalPlan{{Cut: 2, SourceView: "转动", View: "转动", Action: "俯视开箱后提起至正面"}},
	}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Shots: []VideoReplicationSourceShot{{EndMs: 3292}, {StartMs: 3292, EndMs: 6375, SourceView: "转动"}, {StartMs: 6375, EndMs: 15000}}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000}}}
	samples := replicationPhysicalSamples([]string{"product"}, a, b, w, 15000, 15000)
	if len(samples) != 1 || !slices.Equal(samples[0].Cells, []int{9, 10, 11, 12, 13, 14, 15}) || !strings.Contains(replicationPhysicalReviewPrompt(samples), "turn 数组") {
		t.Fatal(samples)
	}
	const pairs = `["1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 0/0C","1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P","1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P","1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P"]`
	const raw = `{"physical":[{"cell":10,"source":"俯视","view":"俯视","checks":["P俯拍转正面","P左手托住底座","P盒盖向上打开","P手掌托出玩具","P玩具四足可见","-"],"turn":[{"cell":10,"source":"俯视","view":"俯视"},{"cell":15,"source":"正面","view":"正面"}]}]}`
	for _, tc := range []struct {
		name, want string
		change     func(*replicationPhysicalFinding)
	}{
		{"overhead to front", "pass", nil},
		{"front representative", "pass", func(f *replicationPhysicalFinding) { f.Cell, f.Source, f.View = 15, "正面", "正面" }},
		{"trajectory with paired proof", "pass", func(f *replicationPhysicalFinding) { f.Source, f.View = "转动", "转动" }},
		{"summary alone", "skipped", func(f *replicationPhysicalFinding) { f.Source, f.View, f.Turn = "转动", "转动", nil }},
		{"only one phase", "skipped", func(f *replicationPhysicalFinding) { f.Turn = f.Turn[:1] }},
		{"duplicate frame", "skipped", func(f *replicationPhysicalFinding) { f.Turn[1].Cell = 10 }},
		{"other cut", "skipped", func(f *replicationPhysicalFinding) { f.Turn[1].Cell = 16 }},
		{"print not physical", "skipped", func(f *replicationPhysicalFinding) { f.Turn[0].Cell = 9 }},
		{"ambiguous", "skipped", func(f *replicationPhysicalFinding) { f.Turn[1].Source = "不确定" }},
		{"missing view", "skipped", func(f *replicationPhysicalFinding) { f.View = "" }},
		{"no change", "skipped", func(f *replicationPhysicalFinding) { f.Turn[1].Source, f.Turn[1].View = "俯视", "俯视" }},
		{"wrong end", "fail", func(f *replicationPhysicalFinding) { f.Turn[1].View = "背面" }},
		{"frozen", "fail", func(f *replicationPhysicalFinding) { f.Turn[1].View = "俯视" }},
		{"opposite main pose", "fail", func(f *replicationPhysicalFinding) { f.View = "仰视" }},
		{"bad grip", "fail", func(f *replicationPhysicalFinding) { f.Checks[1] = "X玩具穿过手掌" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire replicationReviewResponse
			if err := ecommerceParseJSON(raw, &wire); err != nil || len(wire.Physical) != 1 || len(wire.Physical[0].Turn) != 2 {
				t.Fatal(err, wire)
			}
			if tc.change != nil {
				tc.change(&wire.Physical[0])
			}
			r := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111", "111111111", "111111111", "111111111"}, Issues: []videoReplicationProductIssue{}}
			checkReplicationPhysicalFindings(&r, json.RawMessage(pairs), w, samples, wire.Physical)
			w.Reports = []replicationTargetReport{r}
			got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, w.End)[0]
			if got.Status != tc.want || tc.name == "wrong end" && (len(got.Issues) != 1 || got.Issues[0].Start != replicationPairSample(w, 14)) {
				t.Fatal(got)
			}
		})
	}
}
