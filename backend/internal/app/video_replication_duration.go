package app

import (
	"fmt"
	"slices"

	"yingce/backend/internal/model"
)

// 自动复刻只按原片整秒和模型输出上限确定视频任务数。音色、切镜和口播不能增加任务。
func fixedReplicationDuration(p VideoReplicationParameters) bool {
	return p.Auto && p.ReplaceMode != "" && p.ViralSource == "" && p.Viral == nil
}

func matchesFixedReplicationDuration(p VideoReplicationParameters, sourceSeconds int) bool {
	return fixedReplicationDuration(p) && p.TargetSeconds > 0 && p.TargetSeconds == sourceSeconds
}

// The probe can include a fractional last frame. Match the exact whole-second
// interval actually sent to analysis without mutating the requested trim, the
// quote's approval scope, or masking a stale target after an edit.
func replicationAnalyzedInterval(p VideoReplicationParameters, assets []model.VideoReplicationAsset) VideoReplicationParameters {
	if matchesFixedReplicationDuration(p, replicationSourceSeconds(p, assets)) {
		p.TrimEndMs = p.TrimStartMs + int64(p.TargetSeconds)*1000
	}
	return p
}

func replicationSourceSeconds(p VideoReplicationParameters, assets []model.VideoReplicationAsset) int {
	for _, a := range assets {
		if a.Category == model.VideoReplicationAssetReferenceVideo && a.IsPrimary {
			return int(videoReplicationEffectiveDurationMs(p, a.DurationMs) / 1000)
		}
	}
	return 0
}

func replicationDurationError(total int) error {
	return BadAuthRequest(fmt.Sprintf("当前模型无法按 %d 秒生成并同时传入参考视频，请更换模型。未提交视频生成", total))
}

// 与前端 wholeReplicationPlan 保持一致。只在固定次数内找能精确拼成目标时长的合法档位。
// 不把剩余 1 到 3 秒独立提交，也不向上跳档多计费。存在合计上限时优先均分，留足参考画面。
func wholeReplicationPlan(p VideoReplicationParameters, total int) []int {
	longest := videoReplicationModelMaxSeconds(p.ShotSeconds, p.SegmentSeconds)
	if !videoReplicationEditMode(p) || total < 4 || total > int(videoReplicationMaxSourceMs/1000) || longest < 4 {
		return nil
	}
	count := (total-1)/longest + 1
	if count > videoReplicationMaxShotsOut {
		return nil
	}
	options := slices.Clone(p.ShotSeconds)
	if len(options) == 0 {
		for i := 4; i <= min(longest, total); i++ {
			options = append(options, i)
		}
	}
	slices.Sort(options)
	slices.Reverse(options)
	memo := map[[2]int][]int{}
	var solve func(int, int) []int
	solve = func(left, n int) []int {
		key := [2]int{left, n}
		if found, ok := memo[key]; ok {
			return found
		}
		var best []int
		for _, sec := range options {
			if sec < 4 || sec > left || left-sec < 4*(n-1) || left-sec > longest*(n-1) {
				continue
			}
			if p.MaxReferenceOutputSeconds > 0 && sec+4 > p.MaxReferenceOutputSeconds {
				continue
			}
			if n == 1 {
				best = []int{sec}
				break
			}
			rest := solve(left-sec, n-1)
			if rest == nil {
				continue
			}
			if best == nil || absInt(sec*n-left) < absInt(best[0]*n-left) {
				best = append([]int{sec}, rest...)
			}
			if p.MaxReferenceOutputSeconds == 0 || sec*n <= left {
				break
			}
		}
		memo[key] = best
		return best
	}
	return solve(total, count)
}

func wholeReplicationSegments(v VideoReplicationVideoAnalysis, p VideoReplicationParameters) []videoReplicationAutoSegment {
	total := int(v.DurationMs / 1000)
	if p.TargetSeconds > 0 {
		total = p.TargetSeconds
	}
	seconds := wholeReplicationPlan(p, total)
	out := make([]videoReplicationAutoSegment, 0, len(seconds))
	var start int64
	for i, d := range seconds {
		end := start + int64(d)*1000
		s := videoReplicationAutoSegment{Index: i + 1, Seconds: d, StartMs: start, EndMs: end, Start: float64(start / 1000), End: float64(end / 1000)}
		for j, shot := range v.Shots {
			if shot.StartMs < end && shot.EndMs > start {
				s.Refs = append(s.Refs, fmt.Sprintf("V1-S%d", j+1))
			}
		}
		out = append(out, s)
		start = end
	}
	return out
}

func checkWholeReplication(p VideoReplicationParameters, assets []model.VideoReplicationAsset, board *VideoReplicationStoryboard) error {
	if !fixedReplicationDuration(p) {
		return nil
	}
	total := replicationSourceSeconds(p, assets)
	plan := wholeReplicationPlan(p, total)
	if len(plan) == 0 || p.TargetSeconds != total || (board != nil && len(board.Shots) != len(plan)) {
		return replicationDurationError(total)
	}
	voices := 0
	if p.AudioMode == "replace" {
		voices = len(videoReplicationVoiceAudios(assets, videoReplicationMaxVoiceAudios))
		if voices < 1 || voices > p.MaxReferenceAudios {
			return BadAuthRequest("请检查上传的参考音色或更换模型，未提交视频生成")
		}
	}
	var start int64
	for i, d := range plan {
		if videoReplicationClipSeconds(p, d, voices) < 4 {
			return replicationDurationError(total)
		}
		end := start + int64(d)*1000
		if board != nil {
			shot := board.Shots[i]
			if shot.DurationSec != d || shot.SourceStartMs != start || shot.SourceEndMs != end || shot.DialogueExtended {
				return BadAuthRequest("原片时长或模型档位已变化，请重新分析。未提交视频生成")
			}
		}
		start = end
	}
	return validateVideoReplicationTaskCount(p, len(plan))
}
