package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestVideoReplicationBodyReviewSamples(t *testing.T) {
	seg := VideoReplicationStructureSegment{Placements: []replicationPlacement{
		{Cut: 1, Target: "product", State: "surface", At: "彩盒"},
		{Cut: 2, Target: "product", State: "visible", At: "内托"},
		{Cut: 3, Target: "product", State: "visible", At: "地板"},
		{Cut: 4, Target: "product", State: "visible", At: "前景"},
	}}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Shots: []VideoReplicationSourceShot{
		{EndMs: 3292, ProductDisplay: "仅见盒面印刷"},
		{StartMs: 3292, EndMs: 6375, ProductDisplay: "开箱后取出玩具"},
		{StartMs: 6375, EndMs: 9542, ProductEffect: "light", ProductDisplay: "正面按下按钮后射出光束"},
		{StartMs: 9542, EndMs: 15000, ProductEffect: "projection", ProductDisplay: "前景小实物向地板投射画面"},
	}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000}}}
	w := replicationReviewWindow{Count: 4, End: 15000}
	samples := replicationPhysicalSamples([]string{"product"}, a, b, w, 15000, 15000)
	if len(samples) != 3 || !slices.Equal(samples[0].BodyCells, []int{9, 10, 12, 13, 15}) || !slices.Contains(samples[1].BodyCells, 21) || !slices.Equal(samples[2].BodyCells, []int{24, 25, 30, 34, 36}) {
		t.Fatal(samples)
	}
	prompt := replacementReviewPrompt("", nil, []string{"product"}, w) + replicationPhysicalReviewPrompt(samples)
	for _, term := range []string{"0/0C", "0/1A", "盒内及手中", "前景及边缘", "出光机身", "bodyCells", "bodies", "独有部件"} {
		if !strings.Contains(prompt, term) {
			t.Fatal(term, prompt)
		}
	}
}

func TestVideoReplicationBodyReviewEvidence(t *testing.T) {
	w := replicationReviewWindow{Count: 1, End: 4000}
	s := replicationPhysicalSample{Focus: "开箱时盒内及手中", BodyCells: []int{1, 2, 5, 9}, Cells: []int{1, 2, 3, 4, 5, 6, 7, 8, 9}}
	pairs := json.RawMessage(`["0/0C 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P"]`)
	const reply = `{"physical":[{"cell":5,"checks":["P俯拍取物","P掌心托底","P帘盖展开","P手指托起","P四足彩色鬃毛","-"],"bodies":[{"cell":1,"state":"C","evidence":"盒面平印小马"},{"cell":2,"state":"N","evidence":"内衬上有彩色鬃毛和四足"},{"cell":5,"state":"N","evidence":"掌心可见白色马身"},{"cell":9,"state":"N","evidence":"托起后露出彩色长尾"}]}]}`
	for _, tc := range []struct{ name, from, to, want string }{
		{"valid", "", "", "pass"},
		{"box art", `"state":"C"`, `"state":"N"`, "skipped"},
		{"missing body proof", "bodies", "ignored", "skipped"},
		{"no physical evidence", "掌心可见白色马身", "仅见包装印刷", "skipped"},
		{"projected image", "掌心可见白色马身", "仅有投影画面", "skipped"},
		{"repeated", `"cell":9`, `"cell":2`, "skipped"},
		{"old toy despite accepted pairs", `"state":"N","evidence":"内衬上有彩色鬃毛和四足"`, `"state":"R","evidence":"内托可见红底黑斑旧瓢虫"`, "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire replicationReviewResponse
			if err := ecommerceParseJSON(strings.Replace(reply, tc.from, tc.to, 1), &wire); err != nil || len(wire.Physical) != 1 {
				t.Fatal(err, wire)
			}
			r := replicationTargetReport{Target: "product", Sheets: []string{"111111111"}, Compared: true, Issues: []videoReplicationProductIssue{}}
			checkReplicationPhysicalFindings(&r, pairs, w, []replicationPhysicalSample{s}, wire.Physical)
			w.Reports = []replicationTargetReport{r}
			got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, w.End)[0]
			if got.Status != tc.want || tc.want == "fail" && (len(got.Issues) != 1 || got.Issues[0].Start != replicationPairSample(w, 1) || !strings.Contains(got.Detail, "旧瓢虫")) {
				t.Fatal(got)
			}
		})
	}
}

func TestVideoReplicationBodyReviewPriority(t *testing.T) {
	w := replicationReviewWindow{Count: 2, End: 15000}
	r := replicationSkillReview{replicationTargetReport: replicationTargetReport{Target: "product", Sheets: []string{"111111111", "111111111"}, Compared: true, Issues: []videoReplicationProductIssue{}}, Pairs: json.RawMessage(`["0/1P 0/1P 0/1P 0/1P 0/1P 0/1P 0/1P 0/1P 0/1P","1/1P 1/1O 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/0R"]`)}
	checked := r.checkedReport(w)
	checked.Issues = append(checked.Issues,
		videoReplicationProductIssue{Start: 14.925, End: 14.925, Evidence: "前景旧实物残留，底部小玩具仍为瓢虫"},
		videoReplicationProductIssue{Start: 3.95, End: 3.95, Evidence: "盒内旧实物残留，内托仍是旧商品"},
	)
	w.Reports = []replicationTargetReport{checked}
	got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, w.End)[0]
	if got.Status != "fail" || len(got.Issues) != 5 || got.Issues[0].Start != 3.95 || got.Issues[1].Start != 14.925 || !strings.Contains(got.Issues[2].Evidence, "朝向") || strings.Count(got.Detail, "数量不符") != 1 || strings.Contains(got.Detail, "14.9–14.9") {
		t.Fatal(got)
	}
}
