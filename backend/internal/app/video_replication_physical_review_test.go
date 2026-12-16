package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestVideoReplicationPhysicalReviewScope(t *testing.T) {
	seg := VideoReplicationStructureSegment{
		Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "surface"}, {Cut: 2, Target: "product", State: "visible", At: "掌心"}, {Cut: 3, Target: "product", State: "absent"}, {Cut: 4, Target: "model", State: "visible"}},
		Physical:   []replicationPhysicalPlan{{Cut: 2, SourceView: "右侧", View: "右侧", Support: "手握瓶身", Parts: "喷头朝右，扳机", Action: "食指按压", Effect: "spray"}},
	}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Shots: []VideoReplicationSourceShot{{EndMs: 2500}, {StartMs: 2500, EndMs: 5000, ProductEffect: "spray"}, {StartMs: 5000, EndMs: 8000}, {StartMs: 8000, EndMs: 10000}}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 10000}}}
	w := replicationReviewWindow{End: 20000, Count: 1}
	get := func(targets ...string) []replicationPhysicalSample {
		return replicationPhysicalSamples(targets, a, b, w, 10000, 20000)
	}
	if len(get("model")) != 0 || replicationPhysicalReviewPrompt(nil) != "" {
		t.Fatal("unexpected checks on non-product")
	}
	samples := get("model", "product")
	if len(samples) != 1 || !samples[0].Output || !slices.Equal(samples[0].Cells, []int{4, 5}) {
		t.Fatal(samples)
	}
	prompt := replicationPhysicalReviewPrompt(samples)
	for _, expected := range []string{"喷头朝右", "右侧", "spray", "physical", "checks", "支撑承重", "开合", "作用落点"} {
		if !strings.Contains(prompt, expected) {
			t.Fatal(prompt)
		}
	}
	a.Structure.Segments[0].Physical = nil
	if !strings.Contains(get("product")[0].Expect, "掌心") {
		t.Fatal("saved placements lost")
	}
	if replicationReviewTokens(3072, 1, samples, nil) != 3072 || replicationReviewTokens(3072, 2, make([]replicationPhysicalSample, 30), nil) <= 3072 {
		t.Fatal("wrong window allocation")
	}
}

func TestVideoReplicationPhysicalReviewWire(t *testing.T) {
	w := replicationReviewWindow{Count: 1, End: 10000}
	const reply = `{"targets":[{"target":"product","compared":true,"sheets":["111111111"],"pairs":["0/0C 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P"],"issues":[]}],"physical":[{"cell":4,"checks":["P喷头朝右","P手掌握瓶","P瓶盖闭合","P食指按下扳机","P方瓶蓝色喷头","P右侧喷嘴喷到玻璃"]}]}`
	for _, tt := range []struct{ name, from, to, want string }{
		{"positive", "", "", "pass"},
		{"missing", "physical", "missing", "skipped"},
		{"missing output", "P右侧喷嘴喷到玻璃", "-", "skipped"},
		{"incomplete", `,"P瓶盖闭合"`, "", "skipped"},
		{"unverified", "P瓶盖闭合", "?被手指遮挡", "skipped"},
		{"ambiguous", "P瓶盖闭合", "P看不清瓶盖", "skipped"},
		{"print only", `"cell":4`, `"cell":1`, "skipped"},
		{"other cut", `"cell":4`, `"cell":8`, "skipped"},
		{"direction", "P喷头朝右", "X喷头反向朝左", "fail"},
		{"support", "P手掌握瓶", "X瓶底悬空穿掌", "fail"},
		{"hinge", "P瓶盖闭合", "X瓶盖与瓶口分离", "fail"},
		{"action", "P食指按下扳机", "X手指穿过扳机", "fail"},
		{"shape", "P方瓶蓝色喷头", "X方瓶变圆柱体", "fail"},
		{"output", "P右侧喷嘴喷到玻璃", "X水雾从瓶底发出", "fail"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var wire replicationReviewResponse
			if err := ecommerceParseJSON(strings.Replace(reply, tt.from, tt.to, 1), &wire); err != nil || len(wire.Targets) != 1 {
				t.Fatal(err, wire)
			}
			target := wire.Targets[0]
			r := target.checkedReport(w)
			checkReplicationPhysicalFindings(&r, target.Pairs, w, []replicationPhysicalSample{{Cells: []int{1, 2, 3, 4, 5}, Output: true}}, wire.Physical)
			w.Reports = []replicationTargetReport{r}
			check := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, 10000)[0]
			if check.Status != tt.want {
				t.Fatalf("got %+v want %s", check, tt.want)
			}
			if check.Status == "fail" && (len(check.Issues) != 1 || check.Issues[0].Start != replicationPairSample(w, 3) || !strings.Contains(check.Issues[0].Evidence, tt.to[1:])) {
				t.Fatal(check.Issues)
			}
		})
	}
}

func TestVideoReplicationPhysicalReviewStatic(t *testing.T) {
	w := replicationReviewWindow{Count: 1, End: 2000}
	r := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111"}}
	pairs := json.RawMessage(`["1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P"]`)
	items := []replicationPhysicalFinding{{Cell: 1, Checks: []string{"P杯柄朝右", "P杯底贴桌", "P杯盖旋紧", "P静放未移动", "P瓷白杯身", "-"}}}
	checkReplicationPhysicalFindings(&r, pairs, w, []replicationPhysicalSample{{Cells: []int{1}}}, items)
	if !r.Compared || len(r.Issues) > 0 {
		t.Fatal(r)
	}
	r.Compared = false
	checkReplicationPhysicalFindings(&r, pairs, w, []replicationPhysicalSample{{Cells: []int{1}}}, items)
	if r.Compared {
		t.Fatal("overrode prior failed review")
	}
	r.Compared = true
	sample := []replicationPhysicalSample{{Cells: []int{1}, Source: "背面", View: "背面"}}
	checkReplicationPhysicalFindings(&r, pairs, w, sample, items)
	if r.Compared {
		t.Fatal("missing observed view passed")
	}
	r.Compared = true
	items[0].Source, items[0].View = "背面", "右侧"
	checkReplicationPhysicalFindings(&r, pairs, w, sample, items)
	if len(r.Issues) != 1 || !strings.Contains(r.Issues[0].Evidence, "右侧") {
		t.Fatal("contradictory view passed", r)
	}
}
