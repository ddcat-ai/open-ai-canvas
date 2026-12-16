package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type replicationSeenSample struct {
	ms    int64
	count int
}

func (r replicationSkillReview) observations(w replicationReviewWindow) []replicationSeenSample {
	var groups []string
	if !r.Compared || json.Unmarshal(r.Pairs, &groups) != nil || len(groups) != w.Count {
		return nil
	}
	var out []replicationSeenSample
	for i, g := range groups {
		cells := strings.Fields(g)
		if len(cells) != 9 {
			return nil
		}
		for j, c := range cells {
			if v, _ := replicationPairVerdict(c); v == '1' {
				n, _, _ := strings.Cut(c, "/")
				count, _ := strconv.Atoi(n)
				out = append(out, replicationSeenSample{int64(replicationPairSample(w, i*9+j)*1000 + 0.5), count})
			}
		}
	}
	return out
}

// Seeing the package at the start cannot certify an unseen product at the end.
// A short interval without evidence stays unverified, even if every other cut passed.
func checkReplicationCutCoverage(checks []VideoReplicationQualityCheck, a *VideoReplicationAnalysis, board *VideoReplicationStoryboard, seen map[string][]replicationSeenSample) {
	if a == nil || a.Structure == nil || len(a.Structure.Skills) == 0 || len(a.Videos) == 0 || board == nil {
		return
	}
	for i := range checks {
		check := &checks[i]
		if check.Status != "pass" {
			continue
		}
		if len(board.Shots) != len(a.Structure.Segments) {
			check.Status, check.Detail = "skipped", "无法将成片与原片镜头逐一对应。"
			continue
		}
	outer:
		for j, seg := range a.Structure.Segments {
			sh := board.Shots[j]
			cuts := replicationCuts(a.Videos[0], sh.SourceStartMs, sh.SourceEndMs)
			for _, r := range seg.Placements {
				if check.Name != replacementCheckName(r.Target) || r.State == "absent" {
					continue
				}
				if r.Cut < 1 || r.Cut > len(cuts) || r.Count == nil {
					check.Status, check.Detail = "skipped", "缺少可对应的原片目标记录。"
					break outer
				}
				c := cuts[r.Cut-1]
				matched := false
				for _, s := range seen[r.Target] {
					if s.ms >= c.Start && s.ms < c.End && s.count == *r.Count {
						matched = true
						break
					}
				}
				if !matched {
					check.Status = "skipped"
					check.Detail = fmt.Sprintf("%.2f–%.2f 秒未取得与原片位置和数量相符的%s画面，请对照检查。", float64(c.Start)/1000, float64(c.End)/1000, videoReplicationTargetLabel(r.Target))
					break outer
				}
			}
		}
	}
}
