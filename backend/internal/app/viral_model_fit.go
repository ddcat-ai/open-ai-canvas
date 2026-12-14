package app

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
)

// Preparation is deterministic and does not submit a task or invoke a text model.
// Generation recomputes the same plan against the current model capability.
type ViralVideoPreparation struct {
	ReferenceMapping      map[string]string      `json:"referenceMapping"`
	ReferenceLayout       string                 `json:"referenceLayout"`
	ReferenceCounts       map[string]int         `json:"referenceCounts"`
	Ratio                 string                 `json:"ratio"`
	Resolution            string                 `json:"resolution"`
	GenerateAudio         bool                   `json:"generateAudio"`
	MaxReferenceImages    int                    `json:"maxReferenceImages"`
	MaxReferenceAudios    int                    `json:"maxReferenceAudios"`
	Segments              []ViralGenerateSegment `json:"segments"`
	ActualDuration        int                    `json:"actualDuration"`
	EstimatedCredits      float64                `json:"estimatedCredits"`
	TailFrameContinuation bool                   `json:"tailFrameContinuation"`
	AutoFit               bool                   `json:"autoFit"`
	Adjustments           []string               `json:"adjustments"`
}

func (s *Service) PrepareViralVideo(userID, projectID string, input ViralGenerateInput) (*ViralVideoPreparation, error) {
	result := &ViralVideoPreparation{Adjustments: []string{}}
	input.IdempotencyKey = "prepare-video"
	if len(input.Segments) == 0 {
		input.AutoFit = true
	}
	_, err := s.generateViralVideo(userID, projectID, input, "", false, result)
	return result, err
}

// Split at natural punctuation/word boundaries when possible; never remove words.
// A language without spaces can fall back to a character boundary. The returned
// pieces concatenate to the exact original text, including punctuation.
func viralDialoguePieces(text string, maxSeconds int) []string {
	var result []string
	for text != "" && !viralDialogueFits(text, float64(maxSeconds)) {
		runes := []rune(text)
		low, high := 1, len(runes)
		for low < high {
			mid := (low + high + 1) / 2
			if viralDialogueFits(string(runes[:mid]), float64(maxSeconds)) {
				low = mid
			} else {
				high = mid - 1
			}
		}
		cut := low
		for i := low - 1; i >= low/2; i-- {
			if unicode.IsSpace(runes[i]) || strings.ContainsRune("，。；！？,.;!?", runes[i]) {
				cut = i + 1
				break
			}
		}
		result = append(result, string(runes[:cut]))
		text = string(runes[cut:])
	}
	if text != "" {
		result = append(result, text)
	}
	return result
}

func viralSplitLongDialogue(script *ViralScript, maxSeconds int) bool {
	var shots []ViralScriptShot
	oldToNew := map[int]int{}
	starts := map[float64][]float64{}
	cursor := 0.0
	changed := false
	for i, shot := range script.Shots {
		oldToNew[i+1] = len(shots) + 1
		pieces := viralDialoguePieces(shot.Voiceover, maxSeconds)
		if len(pieces) == 0 {
			pieces = []string{""}
		}
		// A visual-only shot is allowed to cross a cut. Repack a long held shot
		// only when continuity of spoken dialogue needs a protected boundary.
		if strings.TrimSpace(shot.Voiceover) != "" {
			for len(pieces)*maxSeconds < int(math.Ceil(shot.End-shot.Start)) {
				pieces = append(pieces, "")
			}
		}
		changed = changed || len(pieces) > 1
		identity := strings.TrimSpace(viralSpeakerLabel.FindString(viralVoiceLabel.ReplaceAllString(shot.Voiceover, "")))
		for piece, line := range pieces {
			next := shot
			next.Voiceover = line
			if piece > 0 && strings.TrimSpace(line) != "" {
				voice := viralVoiceLabel.FindString(strings.Join(pieces[:piece], ""))
				if identity != "" || voice != "" {
					next.Delivery = strings.TrimSpace(next.Delivery + " 延续上一段同一说话者和音色：" + identity + " " + voice)
				}
			}
			duration := (shot.End - shot.Start) / float64(len(pieces))
			if len(pieces) > 1 {
				duration = min(float64(maxSeconds), math.Max(0.5, math.Ceil(duration*2)/2))
				for duration < float64(maxSeconds) && !viralDialogueFits(line, duration) {
					duration += 0.5
				}
			}
			next.Start, next.End = cursor, cursor+duration
			starts[shot.Start] = append(starts[shot.Start], next.Start)
			shots = append(shots, next)
			cursor = next.End
		}
	}
	if !changed {
		return false
	}
	script.Shots = shots
	script.Narrative = append([]ViralNarrativeBeat(nil), script.Narrative...)
	for i := range script.Narrative {
		script.Narrative[i].Shot = oldToNew[script.Narrative[i].Shot]
	}
	script.ReferenceNeeds = append([]ViralReferenceNeed(nil), script.ReferenceNeeds...)
	for i := range script.ReferenceNeeds {
		var remapped []float64
		for _, old := range script.ReferenceNeeds[i].ShotStarts {
			remapped = append(remapped, starts[old]...)
		}
		script.ReferenceNeeds[i].ShotStarts = remapped
	}
	return true
}

// Compact repeated lines without shortening user text or product facts.
func viralUniquePrompt(parts ...string) string {
	var blocks []string
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" && !seen[part] && (len(blocks) == 0 || !strings.Contains(strings.Join(blocks, "\n"), part)) {
			seen[part] = true
			blocks = append(blocks, part)
		}
	}
	return strings.Join(blocks, "\n")
}

func viralShotMentionsPrimaryProduct(shot ViralScriptShot) bool {
	for _, match := range viralImageMention.FindAllStringSubmatch(shot.Visual, -1) {
		if match[1] == "1" {
			return true
		}
	}
	return false
}

func viralSegmentProductPresence(shots []ViralScriptShot, start, end int) (inAnyShot, inThisSegment, inOpening bool) {
	for _, shot := range shots {
		if !viralShotMentionsPrimaryProduct(shot) {
			continue
		}
		inAnyShot = true
		if shot.End > float64(start) && shot.Start < float64(end) {
			inThisSegment = true
			if start == 0 && shot.Start < 3 {
				inOpening = true
			}
		}
	}
	return
}

func viralFittedScriptPrompt(script ViralScript, inputs *ViralScriptInputs, start, end int) string {
	var out strings.Builder
	inAnyShot, inThisSegment, inOpening := viralSegmentProductPresence(script.Shots, start, end)
	omitProductHeader := inAnyShot && !inThisSegment
	for _, group := range [][]string{script.Overview, script.SceneLighting} {
		fmt.Fprintln(&out, strings.Join(group, "；"))
	}
	fmt.Fprintln(&out, strings.Join(script.Alignment, "；"))
	if p := script.ProductClarity; p != nil && !omitProductHeader {
		fmt.Fprintf(&out, "商品事实：%s；使用：%s；证明：%s\n", p.Identity, p.Usage, p.Proof)
	}
	fmt.Fprintln(&out, viralCreativeSegmentAlignment(script, start, end))
	if d := script.Director; d != nil {
		if omitProductHeader {
			fmt.Fprintf(&out, "调性：%s；节奏：%s\n", d.Tone, d.Pacing)
		} else {
			fmt.Fprintf(&out, "调性：%s；节奏：%s；道具：%s\n", d.Tone, d.Pacing, d.PropPolicy)
		}
		fmt.Fprintf(&out, "兑现：%s；剪辑：%s\n", d.HookPayoff, d.EditStyle)
		if start == 0 {
			if omitProductHeader || (inAnyShot && !inOpening) {
				fmt.Fprintf(&out, "开场：%s；首帧：%s；三秒事件：%s\n", d.OpeningStyle, d.HookFirstFrame, d.HookBy3s)
			} else {
				fmt.Fprintf(&out, "开场：%s；首帧：%s；三秒事件：%s；商品关联：%s\n", d.OpeningStyle, d.HookFirstFrame, d.HookBy3s, d.HookProductLink)
			}
		}
	}
	if omitProductHeader {
		fmt.Fprintln(&out, "本段暂不出场商品，专注人物冲突、场景氛围与镜头动作，严禁提前画出商品。")
	} else if start == 0 && inAnyShot && inThisSegment && !inOpening {
		fmt.Fprintln(&out, "商品出场时序：前段未标注 @图片1 的镜头严禁提前出现或手持商品，必须严格等到下方标明 @图片1 的时间码镜头才让商品入画。")
	}
	for _, shot := range script.Shots {
		if shot.End <= float64(start) || shot.Start >= float64(end) {
			continue
		}
		fmt.Fprintf(&out, "%g-%g秒：%s\n镜头：%s\n表演：%s\n证据：%s\n", max(0, shot.Start-float64(start)), min(float64(end-start), shot.End-float64(start)), shot.Visual, shot.Camera, shot.Performance, shot.Evidence)
		if shot.Framing != "" {
			fmt.Fprintf(&out, "构图：%s\n", shot.Framing)
		}
		if strings.TrimSpace(shot.Voiceover) != "" {
			fmt.Fprintf(&out, "口播：%s\n语气：%s\n", shot.Voiceover, shot.Delivery)
		}
		if shot.Sound != "" {
			fmt.Fprintf(&out, "声音：%s\n", shot.Sound)
		}
		if shot.Transition != "" {
			fmt.Fprintf(&out, "衔接：%s\n", shot.Transition)
		}
	}
	fmt.Fprintln(&out, strings.Join(script.Forbidden, "；"))
	if inputs != nil && len(inputs.VoiceResourceIDs) > 0 {
		fmt.Fprintln(&out, "按台词中的 @音频N 使用同编号参考音色；仅画内说话者对口型，旁白保持画外音。")
		for _, binding := range inputs.VoiceBindings {
			if index := slices.Index(inputs.VoiceResourceIDs, binding.AudioResourceID); index >= 0 {
				fmt.Fprintf(&out, "@音频%d 用于角色：%s\n", index+1, binding.Role)
			}
		}
	}
	return viralUniquePrompt(out.String())
}

func viralAutoFitScript(original ViralScript, inputs *ViralScriptInputs, allowed []int, maxSeconds int) (ViralScript, []ViralGenerateSegment, error) {
	var script ViralScript
	raw, err := json.Marshal(original)
	if err != nil {
		return original, nil, err
	}
	if err = json.Unmarshal(raw, &script); err != nil {
		return original, nil, err
	}
	if len(allowed) == 0 {
		return script, nil, BadAuthRequest("当前模型没有可用的视频时长")
	}
	if err := extendViralDialogueTimeline(&script, allowed, maxSeconds); err != nil {
		return script, nil, err
	}
	target := int(math.Ceil(script.Shots[len(script.Shots)-1].End))
	if target > maxSeconds {
		return script, nil, BadAuthRequest("保留完整台词需要的时长超过当前开放上限")
	}
	durations := viralGenerationSegmentsForScript(target, allowed, script)
	if len(durations) == 0 {
		return script, nil, BadAuthRequest("完整剧本超过当前模型可生成的片段范围")
	}
	segments := make([]ViralGenerateSegment, 0, len(durations))
	start := 0
	for _, seconds := range durations {
		end := min(start+seconds, target)
		segments = append(segments, ViralGenerateSegment{Seconds: seconds, Start: start, End: end, Prompt: viralFittedScriptPrompt(script, inputs, start, end)})
		start = end
	}
	script.ExtendedSeconds, script.SegmentSeconds = target, slices.Clone(durations)
	return script, segments, nil
}

func viralExecutionPrompt(script ViralScript, inputs *ViralScriptInputs, segment ViralGenerateSegment, params VideoReplicationParameters, bindings []viralVideoReference, styleBinding string) string {
	bindings = append([]viralVideoReference(nil), bindings...)
	for i := range bindings {
		for _, need := range script.ReferenceNeeds {
			if need.ID == bindings[i].need.ID {
				bindings[i].need = need
				break
			}
		}
	}
	prompt := viralUniquePrompt(segment.Prompt, viralDeliveryInstructions(inputs), viralDramaDeliveryInstructions(inputs), viralRealismInstructions(inputs, params.GenerateAudio), viralReferenceBindingText(bindings, script.Shots, segment.Start, segment.End), styleBinding)
	prompt = viralUniquePrompt(prompt, viralMissingDirection(script, prompt, segment.Start, segment.End), viralCreativeText(inputs.CreativeBrief))
	if inputs.ConflictResolution != "" {
		prompt += "\n已确认的冲突处理：" + inputs.ConflictResolution
	}
	if retained := segment.End - segment.Start; retained < segment.Seconds {
		prompt += fmt.Sprintf("\n本段仅保留前 %d 秒，台词、关键动作和收尾须完成；余下时间延续收尾画面。", retained)
	}
	return prompt
}

func viralNaturalTextCut(runes []rune, limit int) int {
	for i := limit - 1; i >= limit/2; i-- {
		if unicode.IsSpace(runes[i]) || strings.ContainsRune("，。；！？,.;!?\n", runes[i]) {
			return i + 1
		}
	}
	return limit
}

// Preserve an unusually long individual description by carrying consecutive
// pieces in consecutive shots. Speech occurs once, never once per text piece.
func viralSplitDenseShot(script ViralScript, index int, inputs *ViralScriptInputs, allowed []int, fits func(ViralScript, ViralGenerateSegment) bool) (ViralScript, bool) {
	shot := script.Shots[index]
	text := viralUniquePrompt(shot.Visual, "镜头："+shot.Camera, "表演："+shot.Performance, "证据："+shot.Evidence, "声音："+shot.Sound, "衔接："+shot.Transition)
	base := script
	// Global descriptions are carried into the same continuation rather than
	// silently discarded when they themselves exceed one provider request.
	if index == 0 {
		// Preserve the director constraint in every continuation, including
		// the budget check. Do not flatten it into just the opening shot.
		lighting := script.SceneLighting
		base.Overview, base.SceneLighting = nil, nil
		if len(lighting) > 0 && strings.HasPrefix(lighting[0], studioRenderPrefix) {
			base.SceneLighting = lighting[:1:1]
			lighting = lighting[1:]
			text = viralUniquePrompt("镜头："+shot.Camera, shot.Visual, "表演："+shot.Performance, "证据："+shot.Evidence, "声音："+shot.Sound, "衔接："+shot.Transition, strings.Join(script.Overview, "；"), strings.Join(lighting, "；"))
		} else {
			text = viralUniquePrompt(strings.Join(script.Overview, "；"), strings.Join(lighting, "；"), text)
		}
	}
	var split []ViralScriptShot
	for text != "" {
		next := shot
		next.Camera, next.Performance, next.Evidence, next.Sound, next.Transition = "", "", "", "", ""
		if len(split) > 0 {
			next.Voiceover = ""
			next.Delivery = ""
			next.Overlay = ""
		}
		seconds := allowed[0]
		for _, value := range allowed {
			seconds = value
			if viralDialogueFits(next.Voiceover, float64(value)) {
				break
			}
		}
		segmentStart := int(math.Ceil(shot.Start))
		for _, previous := range split {
			segmentStart += int(previous.End - previous.Start)
		}
		next.Start, next.End = float64(segmentStart), float64(segmentStart+seconds)
		runes := []rune(text)
		fitsPrefix := func(n int) bool {
			candidate := base
			next.Visual = string(runes[:n])
			candidate.Shots = []ViralScriptShot{next}
			candidate.ReferenceNeeds = append([]ViralReferenceNeed(nil), script.ReferenceNeeds...)
			for i, need := range candidate.ReferenceNeeds {
				candidate.ReferenceNeeds[i].ShotStarts = nil
				if slices.ContainsFunc(need.ShotStarts, func(at float64) bool { return at >= shot.Start && at < shot.End }) {
					candidate.ReferenceNeeds[i].ShotStarts = []float64{next.Start}
				}
			}
			return fits(candidate, ViralGenerateSegment{Seconds: seconds, Start: segmentStart, End: segmentStart + seconds, Prompt: viralFittedScriptPrompt(candidate, inputs, segmentStart, segmentStart+seconds)})
		}
		if !fitsPrefix(1) {
			return script, false
		}
		low, high := 1, len(runes)
		for low < high {
			mid := (low + high + 1) / 2
			if fitsPrefix(mid) {
				low = mid
			} else {
				high = mid - 1
			}
		}
		cut := low
		if cut < len(runes) {
			cut = viralNaturalTextCut(runes, cut)
		}
		next.Visual = string(runes[:cut])
		split = append(split, next)
		text = string(runes[cut:])
	}
	if len(split) < 2 {
		return script, false
	}
	result := base
	result.Shots = append([]ViralScriptShot(nil), script.Shots[:index]...)
	result.Shots = append(result.Shots, split...)
	result.Shots = append(result.Shots, script.Shots[index+1:]...)
	cursor := 0.0
	for i := range result.Shots {
		duration := result.Shots[i].End - result.Shots[i].Start
		result.Shots[i].Start = cursor
		cursor += duration
		result.Shots[i].End = cursor
	}
	result.ExtendedSeconds, result.SegmentSeconds = 0, nil
	result.Narrative = append([]ViralNarrativeBeat(nil), script.Narrative...)
	for i := range result.Narrative {
		if result.Narrative[i].Shot > index+1 {
			result.Narrative[i].Shot += len(split) - 1
		}
	}
	result.ReferenceNeeds = append([]ViralReferenceNeed(nil), script.ReferenceNeeds...)
	for i := range result.ReferenceNeeds {
		var starts []float64
		for _, old := range script.ReferenceNeeds[i].ShotStarts {
			for oldIndex, oldShot := range script.Shots {
				if old >= oldShot.Start && old < oldShot.End {
					newIndex := oldIndex
					if oldIndex > index {
						newIndex += len(split) - 1
					}
					if oldIndex == index {
						for j := 0; j < len(split); j++ {
							starts = append(starts, result.Shots[newIndex+j].Start)
						}
					} else {
						starts = append(starts, result.Shots[newIndex].Start)
					}
					break
				}
			}
		}
		result.ReferenceNeeds[i].ShotStarts = starts
	}
	return result, true
}

// When a dense prompt cannot fit, divide its shots into more requests. All
// dialogue, factual descriptions and shot directions remain in the execution
// copy; only exact repeated lines and formatting are compacted.
func viralFitExecutionPrompts(script ViralScript, inputs *ViralScriptInputs, segments []ViralGenerateSegment, params VideoReplicationParameters, profile *VideoCapabilityConfig, interfaceType string, allowed []int, maxSeconds int, bindings []viralVideoReference, styleBinding string, tail bool, tailIndex int) (ViralScript, []ViralGenerateSegment, error) {
	fits := func(plan ViralScript, segment ViralGenerateSegment) bool {
		return viralPromptFits(viralExecutionPrompt(plan, inputs, segment, params, bindings, styleBinding), tail && segment.Start > 0, tailIndex, params, profile, interfaceType)
	}
	allFit := true
	for _, segment := range segments {
		if !fits(script, segment) {
			allFit = false
			break
		}
	}
	if allFit {
		return script, segments, nil
	}
	// Lower the duration ceiling first; this keeps the original total whenever
	// a supported shorter request can carry fewer shots without cutting speech.
	for ceiling := len(allowed) - 2; ceiling >= 0; ceiling-- {
		candidate, next, err := viralAutoFitScript(script, inputs, allowed[:ceiling+1], maxSeconds)
		if err != nil {
			continue
		}
		ok := true
		for _, segment := range next {
			if !fits(candidate, segment) {
				ok = false
				break
			}
		}
		if ok {
			return candidate, next, nil
		}
	}
	// Fixed-duration models cannot reduce request seconds. Repack the shots
	// and pad their end state, adding requests rather than cutting the text.
	result := script
	result.Shots = append([]ViralScriptShot(nil), script.Shots...)
	var next []ViralGenerateSegment
	cursor := 0
	for first := 0; first < len(result.Shots); {
		bestLast, bestSeconds := first, 0
		for last := first + 1; last <= len(result.Shots); last++ {
			duration := 0.0
			for i := first; i < last; i++ {
				duration += script.Shots[i].End - script.Shots[i].Start
			}
			index, _ := slices.BinarySearch(allowed, int(math.Ceil(duration)))
			if index == len(allowed) {
				break
			}
			seconds := allowed[index]
			candidate := result
			candidate.Shots = append([]ViralScriptShot(nil), result.Shots...)
			position := float64(cursor)
			for i := first; i < last; i++ {
				d := script.Shots[i].End - script.Shots[i].Start
				candidate.Shots[i].Start = position
				candidate.Shots[i].End = position + d
				position += d
			}
			candidate.Shots[last-1].End = float64(cursor + seconds)
			candidate.ReferenceNeeds = viralReferenceTimesForShots(script, candidate, first, last)
			// Exclude subsequent shots until they have been moved to their segment.
			visible := candidate
			visible.Shots = candidate.Shots[first:last]
			segment := ViralGenerateSegment{Seconds: seconds, Start: cursor, End: cursor + seconds, Prompt: viralFittedScriptPrompt(visible, inputs, cursor, cursor+seconds)}
			if !fits(visible, segment) {
				break
			}
			bestLast, bestSeconds = last, seconds
		}
		if bestLast == first {
			if expanded, ok := viralSplitDenseShot(script, first, inputs, allowed, fits); ok && len(expanded.Shots) <= 240 {
				expanded, prepared, e := viralAutoFitScript(expanded, inputs, allowed, maxSeconds)
				if e != nil {
					return script, nil, e
				}
				return viralFitExecutionPrompts(expanded, inputs, prepared, params, profile, interfaceType, allowed, maxSeconds, bindings, styleBinding, tail, tailIndex)
			}
			return script, nil, BadAuthRequest("完整对白和不可省略的公共约束超过模型单段容量，无法无损自动适配")
		}
		position := float64(cursor)
		for i := first; i < bestLast; i++ {
			d := script.Shots[i].End - script.Shots[i].Start
			result.Shots[i].Start = position
			result.Shots[i].End = position + d
			position += d
		}
		result.Shots[bestLast-1].End = float64(cursor + bestSeconds)
		visible := result
		visible.Shots = result.Shots[first:bestLast]
		next = append(next, ViralGenerateSegment{Seconds: bestSeconds, Start: cursor, End: cursor + bestSeconds, Prompt: viralFittedScriptPrompt(visible, inputs, cursor, cursor+bestSeconds)})
		cursor += bestSeconds
		first = bestLast
		if cursor > maxSeconds || len(next) > 40 {
			return script, nil, BadAuthRequest("保留完整剧本需要的时长或分段数超过当前开放上限")
		}
	}
	result.ExtendedSeconds = cursor
	result.SegmentSeconds = nil
	for _, segment := range next {
		result.SegmentSeconds = append(result.SegmentSeconds, segment.Seconds)
	}
	result.ReferenceNeeds = viralReferenceTimesForShots(script, result, 0, len(result.Shots))
	return result, next, nil
}

// Prompt budgeting must use the same shifted reference times as submission.
// Future shots are excluded while a candidate segment is being assembled.
func viralReferenceTimesForShots(original, shifted ViralScript, first, last int) []ViralReferenceNeed {
	needs := append([]ViralReferenceNeed(nil), original.ReferenceNeeds...)
	for i := range needs {
		var starts []float64
		for _, old := range original.ReferenceNeeds[i].ShotStarts {
			for j, shot := range original.Shots {
				if old >= shot.Start && old < shot.End {
					if j >= first && j < last {
						starts = append(starts, shifted.Shots[j].Start)
					}
					break
				}
			}
		}
		needs[i].ShotStarts = starts
	}
	return needs
}
