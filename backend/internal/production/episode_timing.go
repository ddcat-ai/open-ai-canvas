package production

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func segmentBudgetGuide(episodeSeconds int, limits SegmentLimits, model DurationOptions) string {
	_, modelMax := model.Bounds()
	if modelMax <= 0 {
		return ""
	}
	var allowed []int
	for seconds := max(1, int(limits.MinMs/1000)); seconds <= min(modelMax, int(limits.MaxMs/1000), episodeSeconds); seconds++ {
		if SnapVideoSeconds(int64(seconds)*1000, model) == seconds {
			allowed = append(allowed, seconds)
		}
	}
	if len(allowed) == 0 {
		return ""
	}
	first, last := allowed[0], allowed[len(allowed)-1]
	var label string
	switch {
	case first == last:
		label = strconv.Itoa(first)
	case last-first+1 == len(allowed):
		label = fmt.Sprintf("%d–%d", first, last)
	default:
		var values []string
		for _, seconds := range allowed {
			values = append(values, strconv.Itoa(seconds))
		}
		label = strings.Join(values, "、")
	}
	guide := fmt.Sprintf("当前分段范围内模型可生成 %s 秒的剧情段。", label)
	for index := len(allowed) - 1; index >= 0; index-- {
		seconds := allowed[index]
		if episodeSeconds%seconds == 0 {
			return guide + fmt.Sprintf("本集可按 %d 段 × %d 秒安排，每段内按项目节奏切镜。\n", episodeSeconds/seconds, seconds)
		}
	}
	return guide + "先为各段预留可用秒数，再把对应的动作和对白排进镜头。\n"
}

func (settings StoryboardSettings) PlanEpisodeTiming(shots []ScriptShot, episodeSeconds int, model DurationOptions) ([]int64, []Segment, error) {
	limits := settings.SegmentLimits(model)
	if _, err := limits.RequestSeconds(1, model); err != nil {
		return nil, nil, err
	}
	minimumShot, maximumShot := settings.BoundsMs()
	budget := int64(episodeSeconds) * 1000
	scenes := make([]ShotScene, len(shots))
	minimums := make([]int64, len(shots))
	preferred := make([]int64, len(shots))
	render := segmentRenderTiming{model: model, shotCeilings: make([]int64, len(shots)), roundingRoomMs: int64(settings.AverageShotSeconds() * 1000)}
	var minimumTotal, preferredTotal int64
	for index, shot := range shots {
		scenes[index] = shot.shotScene()
		minimums[index] = max(minimumShot, settings.SpokenMs(shot.Dialogue))
		render.shotCeilings[index] = max(maximumShot, minimums[index])
		if limits.MaxMs > 0 && minimums[index] > limits.MaxMs {
			return nil, nil, fmt.Errorf("目标 %d 秒，第 %d 镜对白含气口需 %.1f 秒，超过单段上限 %.1f 秒。请调整该镜对白或分段设置", episodeSeconds, index+1, float64(minimums[index])/1000, float64(limits.MaxMs)/1000)
		}
		preferred[index] = max(minimums[index], settings.ShotMs(shot.DurationSeconds, shot.Dialogue))
		if limits.MaxMs > 0 {
			preferred[index] = min(preferred[index], limits.MaxMs)
		}
		minimumTotal += minimums[index]
		preferredTotal += preferred[index]
	}
	if minimumTotal > budget || len(shots) == 0 {
		return nil, nil, fmt.Errorf("目标 %d 秒，%d 镜按当前对白、气口与镜头节奏至少需 %.1f 秒。请精简次要节拍或调整本集时长", episodeSeconds, len(shots), float64(minimumTotal)/1000)
	}
	segments, requestedMs := partitionShots(scenes, preferred, limits, &render)
	if len(segments) != 0 && requestedMs <= budget {
		return preferred, segments, nil
	}
	bestSegments, leastMs := partitionShots(scenes, minimums, limits, &render)
	if len(bestSegments) == 0 {
		minRequest := SnapVideoSeconds(1, model)
		return nil, nil, fmt.Errorf("目标 %d 秒，%d 镜原稿 %.1f 秒，模型单段至少 %.1f 秒。换场分别生成后，场内镜头不足以支撑所选时长档位，请调整场内节拍、分段范围或模型", episodeSeconds, len(shots), float64(preferredTotal)/1000, float64(minRequest))
	}
	if leastMs > budget {
		return nil, nil, fmt.Errorf("目标 %d 秒，%d 镜按场景分段并计入模型档位后至少需 %.1f 秒。请调整场次、分段档位或本集时长", episodeSeconds, len(shots), float64(leastMs)/1000)
	}
	bestDurations := minimums
	room := preferredTotal - minimumTotal
	for low, high := int64(1), min(room, budget-minimumTotal); low <= high; {
		available := low + (high-low)/2
		candidate := make([]int64, len(shots))
		for index, minimum := range minimums {
			candidate[index] = minimum + (preferred[index]-minimum)*available/room
		}
		parts, cost := partitionShots(scenes, candidate, limits, &render)
		if len(parts) > 0 && cost <= budget {
			bestSegments, bestDurations, low = parts, candidate, available+1
		} else {
			high = available - 1
		}
	}
	return bestDurations, bestSegments, nil
}

func (settings StoryboardSettings) PlanWrittenTiming(shots []ScriptShot, locked bool, model DurationOptions) ([]int64, []Segment, error) {
	limits := settings.SegmentLimits(model)
	if _, err := limits.RequestSeconds(1, model); err != nil {
		return nil, nil, err
	}
	scenes := make([]ShotScene, len(shots))
	durations := make([]int64, len(shots))
	for index, shot := range shots {
		scenes[index] = shot.shotScene()
		duration := settings.ShotMs(shot.DurationSeconds, shot.Dialogue)
		if locked && shot.DurationSeconds != 0 {
			duration = int64(math.Round(shot.DurationSeconds * 1000))
			if duration < 1000 || duration > MaxStoryboardShotSeconds*1000 {
				return nil, nil, fmt.Errorf("第 %d 镜写定 %.2f 秒，分镜支持 1–%d 秒，请核对原分镜", index+1, shot.DurationSeconds, MaxStoryboardShotSeconds)
			}
		}
		if spoken := settings.SpokenMs(shot.Dialogue); spoken > duration {
			return nil, nil, fmt.Errorf("第 %d 镜安排 %.2f 秒，台词含气口需 %.2f 秒，请调整该镜时长或对白", index+1, float64(duration)/1000, float64(spoken)/1000)
		}
		if _, err := limits.RequestSeconds(duration, model); err != nil {
			return nil, nil, fmt.Errorf("第 %d 镜：%w", index+1, err)
		}
		durations[index] = duration
	}
	segments, _ := partitionShots(scenes, durations, limits, &segmentRenderTiming{model: model})
	if len(segments) == 0 {
		return nil, nil, fmt.Errorf("当前分镜无法按场景和所选模型档位切段，请核对分镜")
	}
	return durations, segments, nil
}

func FitSegmentPromptTiming(shots []SegmentShot, seconds int, settings StoryboardSettings) {
	_, ceiling := settings.BoundsMs()
	var total, room int64
	for _, shot := range shots {
		total += shot.DurationMs
		room += max(0, ceiling-shot.DurationMs)
	}
	padding := int64(seconds)*1000 - total
	if total <= 0 || padding <= 0 {
		return
	}
	withinPacing := min(room, padding)
	var elapsed, elapsedRoom, allocated int64
	for index := range shots {
		elapsed += shots[index].DurationMs
		elapsedRoom += max(0, ceiling-shots[index].DurationMs)
		next := (padding - withinPacing) * elapsed / total
		if room > 0 {
			next += withinPacing * elapsedRoom / room
		}
		shots[index].DurationMs += next - allocated
		allocated = next
	}
}
