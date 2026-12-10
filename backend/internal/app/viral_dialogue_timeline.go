package app

import (
	"fmt"
	"slices"
)

const viralDialoguePlanningRule = "按自然语速安排对白：中文每秒3–4字，空格分词语言每秒约2词；预留起收、句内停顿和表演反应时间，音色标记不计。目标时长是初排目标，服务端会延长说不完的镜头并顺延后续镜头。保留完整自然的台词。连续对白若超过模型单段上限，在自然停顿处分成连续镜头，保留说话人和语意。半秒插镜只用单字提示或动作。"

// Allocate speech in half-second ticks. Repack only when a shot needs more time.
func extendViralDialogueTimeline(script *ViralScript, allowed []int, maxSeconds int) error {
	if len(allowed) == 0 || len(script.Shots) == 0 {
		return fmt.Errorf("没有可用于生成的镜头或模型时长")
	}
	changed := viralSplitLongDialogue(script, slices.Max(allowed))
	durations := make([]int, len(script.Shots))
	extended := changed
	oldStarts := make([]float64, len(script.Shots))
	longest := slices.Max(allowed) * 2
	for i, shot := range script.Shots {
		oldStarts[i] = shot.Start
		ticks := int((shot.End - shot.Start) * 2)
		if !viralDialogueFits(shot.Voiceover, float64(ticks)/2) {
			extended = true
			for ticks < longest && !viralDialogueFits(shot.Voiceover, float64(ticks)/2) {
				ticks++
			}
			if !viralDialogueFits(shot.Voiceover, float64(ticks)/2) {
				return fmt.Errorf("镜头 %d 的连续对白超过模型单段 %d 秒上限，需要在自然停顿处分镜", i+1, longest/2)
			}
		}
		durations[i] = ticks
	}
	if !extended && len(viralGenerationSegmentsWithDialogue(int(script.Shots[len(script.Shots)-1].End), allowed, script.Shots)) == 0 {
		extended = true
	}
	if !extended {
		return nil
	}

	type partition struct {
		total, next, seconds int
	}
	const maxSegments = 40
	// Prefer the shortest retained runtime, then fewer requests. The last
	// request can be trimmed, while earlier cuts must match a supported duration.
	plans := make([][maxSegments + 1]partition, len(durations)+1)
	for start := len(durations) - 1; start >= 0; start-- {
		ticks := 0
		for end := start + 1; end <= len(durations); end++ {
			ticks += durations[end-1]
			used := (ticks + 1) / 2
			index, _ := slices.BinarySearch(allowed, used)
			if index == len(allowed) {
				break
			}
			seconds := allowed[index]
			if end == len(durations) {
				plans[start][1] = partition{total: used, next: end, seconds: seconds}
				continue
			}
			for n := 2; n <= maxSegments; n++ {
				suffix := plans[end][n-1]
				best := &plans[start][n]
				if suffix.total > 0 && (best.total == 0 || seconds+suffix.total <= best.total) {
					*best = partition{total: seconds + suffix.total, next: end, seconds: seconds}
				}
			}
		}
	}
	count, total := 0, maxSeconds+1
	for n := 1; n <= maxSegments; n++ {
		if plan := plans[0][n]; plan.total > 0 && plan.total < total {
			count, total = n, plan.total
		}
	}
	if count == 0 {
		return fmt.Errorf("完整对白超出当前 %d 秒或 %d 个生成片段的上限", maxSeconds, maxSegments)
	}

	segments := make([]int, 0, count)
	cursor := 0
	for start := 0; count > 0; count-- {
		part := plans[start][count]
		segments = append(segments, part.seconds)
		end := cursor + part.seconds*2
		if count == 1 {
			end = total * 2
		}
		for i := start; i < part.next; i++ {
			shot := &script.Shots[i]
			shot.Start = float64(cursor) / 2
			cursor += durations[i]
			if i == part.next-1 {
				cursor = end
			}
			shot.End = float64(cursor) / 2
		}
		start = part.next
	}
	script.ExtendedSeconds, script.SegmentSeconds = total, segments
	for i := range script.ReferenceNeeds {
		for j, old := range script.ReferenceNeeds[i].ShotStarts {
			if index := slices.Index(oldStarts, old); index >= 0 {
				script.ReferenceNeeds[i].ShotStarts[j] = script.Shots[index].Start
			}
		}
	}
	return nil
}
