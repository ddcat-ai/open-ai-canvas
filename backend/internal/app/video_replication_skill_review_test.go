package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVideoReplicationSkillReviewPairs(t *testing.T) {
	w := replicationReviewWindow{End: 4000, Count: 1}
	const valid = `{"target":"product","compared":true,"sheets":["011111111"],"pairs":["0/0E 0/0C 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 2/2P"],"issues":[]}`
	for _, tc := range []struct{ old, new, want string }{
		{"2/2P", "2/2P", "pass"},
		{"2/2P", "1/1A", "fail"},
		{"2/2P", "1/1D", "fail"},
		{"2/2P", "1/0L", "fail"},
		{"2/2P", "0/0R", "fail"},
		{"2/2P", "1/2P", "fail"},
		{"2/2P", "2/1P", "fail"},
		{"2/2P", "0/0P", "skipped"},
		{"2/2P", "0/0E", "skipped"},
		{"2/2P", "?", "skipped"},
		{"2/2P", "1/1Q", "skipped"},
		{"2/2P", "", "skipped"},
		{"2/2P", "1/1P 1/1P", "skipped"},
		{"0/0C", "1/1C", "skipped"},
		{"pairs", "ignored", "skipped"},
		{"true", "false", "skipped"},
	} {
		var r replicationSkillReview
		if err := json.Unmarshal([]byte(strings.Replace(valid, tc.old, tc.new, 1)), &r); err != nil {
			t.Fatal(err)
		}
		w.Reports = []replicationTargetReport{r.checkedReport(w)}
		got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, w.End)[0]
		if got.Status != tc.want {
			t.Fatalf("%+v got %+v", tc, got)
		}
		if got.Status == "fail" && (len(got.Issues) != 1 || got.Issues[0].Start != 3.925 || got.Issues[0].Evidence == "") {
			t.Fatalf("%+v missing or invalid time %+v", tc, got)
		}
	}
}

func TestVideoReplicationSkillReviewWindow(t *testing.T) {
	const ok = "1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P 1/1P"
	const empty = "0/0E 0/0E 0/0E 0/0E 0/0E 0/0E 0/0E 0/0E 0/0E"
	targets := []string{"model", "product"}
	windows := replicationReviewWindows(15000, 2)
	makeReport := func(w replicationReviewWindow, target, first, last, group1, group2 string, issues ...videoReplicationProductIssue) replicationTargetReport {
		pairs, err := json.Marshal([]string{group1, group2})
		if err != nil {
			t.Fatal(err)
		}
		r := replicationSkillReview{replicationTargetReport{target, true, []string{first, last}, append([]videoReplicationProductIssue{}, issues...)}, pairs}
		return r.checkedReport(w)
	}
	for i, w := range windows {
		windows[i].Reports = []replicationTargetReport{
			makeReport(w, "model", "111111111", "111111111", ok, ok),
			makeReport(w, "product", "000000000", "000000000", empty, empty),
		}
	}
	check := func(want string) VideoReplicationQualityCheck {
		t.Helper()
		checks := replacementChecks(targets, windows, 15000)
		if checks[0].Status != "pass" || checks[1].Status != want {
			t.Fatalf("expected model pass, product %s, got %+v", want, checks)
		}
		return checks[1]
	}
	check("skipped")
	w := windows[1]
	w.Reports[1] = makeReport(w, "product", "000000000", "111111111", empty, ok)
	check("pass")
	bad := strings.TrimSuffix(ok, "1/1P") + "1/1A"
	w.Reports[1] = makeReport(w, "product", "111111111", "11111111X", ok, bad)
	if got := check("fail"); len(got.Issues) != 1 || got.Issues[0].Start != 14.925 {
		t.Fatal(got)
	}
	issue := videoReplicationProductIssue{Start: 11.6, End: 15, Evidence: "原物仍在，右侧出现了新品"}
	w.Reports[1] = makeReport(w, "product", "111111111", "11111111X", ok, bad, issue)
	if got := check("fail"); len(got.Issues) != 1 || got.Issues[0] != issue {
		t.Fatal(got)
	}
}

func TestVideoReplicationSkillReviewPrompt(t *testing.T) {
	prompt := replacementReviewPrompt("红框内的桌面摆件", []string{"新商品"}, []string{"product"}, replicationReviewWindow{End: 4000, Count: 1})
	for _, key := range []string{"红框内的桌面摆件", "仅数选中实例", "未选同款", "pairs", "0/0C", "1/1A", "原位置还有旧物", "旧功能效果"} {
		if !strings.Contains(prompt, key) {
			t.Errorf("missing %s", key)
		}
	}
}
