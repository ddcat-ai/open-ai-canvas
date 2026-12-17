package app

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	shopClipCaptionColumns    = 32
	shopClipCaptionMaxRunes   = 80
	shopClipCaptionMaxCues    = 1000
	shopClipCaptionMinSplitMs = 100
	shopClipReadMs            = 400
	shopClipCaptionOverlapMs  = 250
)

func orderedShopClipSegments(segments []timelineTranscriptionSegment, durationMs int64) ([]timelineTranscriptionSegment, error) {
	if durationMs <= 0 || durationMs > 300000 {
		return nil, fmt.Errorf("字幕原视频时长无效")
	}
	ordered := make([]timelineTranscriptionSegment, 0, len(segments))
	characters := 0
	for _, segment := range segments {
		segment.Text = strings.TrimSpace(segment.Text)
		if segment.Text == "" {
			continue
		}
		if !utf8.ValidString(segment.Text) {
			return nil, fmt.Errorf("识别字幕包含无效文字，请检查音轨后重试")
		}
		characters += utf8.RuneCountInString(segment.Text)
		if characters > shopClipCaptionMaxRunes*shopClipCaptionMaxCues {
			return nil, fmt.Errorf("识别字幕文字过多，请缩短视频后重试")
		}
		segment.StartMs = max(0, segment.StartMs)
		segment.EndMs = min(durationMs, segment.EndMs)
		if segment.EndMs <= segment.StartMs {
			return nil, fmt.Errorf("识别字幕没有可用时间范围，请检查音轨后重试")
		}
		ordered = append(ordered, segment)
	}
	if len(ordered) == 0 {
		return nil, fmt.Errorf("没有识别到可用口播，请检查音轨")
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].StartMs < ordered[j].StartMs })
	for i := 1; i < len(ordered); i++ {
		previous, current := &ordered[i-1], &ordered[i]
		if previous.EndMs <= current.StartMs {
			continue
		}
		overlap := previous.EndMs - current.StartMs
		boundary := current.StartMs + overlap/2
		if overlap > shopClipCaptionOverlapMs || boundary <= previous.StartMs || boundary >= current.EndMs {
			return nil, fmt.Errorf("识别字幕时间重叠过多，无法自动校正，请检查音轨后重试")
		}
		previous.EndMs, current.StartMs = boundary, boundary
	}
	return ordered, nil
}

func (plan *ShopClipPlan) setASRTranscript(segments []timelineTranscriptionSegment, pauses []shopClipPause) error {
	ordered, err := orderedShopClipSegments(segments, plan.DurationMs)
	if err != nil {
		return err
	}
	cues := make([]ShopClipCue, 0, len(ordered))
	var timing map[int][]transcriptionWord
	for _, segment := range ordered {
		cue := ShopClipCue{StartMs: segment.StartMs, EndMs: segment.EndMs, Text: segment.Text}
		words := segment.words
		// Small overlaps or a short source can clip the original sentence.
		if len(words) > 0 && (words[0].StartMs < cue.StartMs || words[len(words)-1].EndMs > cue.EndMs) {
			words = nil
		}
		lines, err := layoutShopClipCue(cue, words, pauses, plan.ASRHotwords, shopClipCaptionColumns)
		if err != nil {
			return err
		}
		if len(cues)+len(lines) > shopClipCaptionMaxCues {
			return fmt.Errorf("识别字幕超过 1000 句，请缩短视频后重试")
		}
		for _, line := range lines {
			if plan.AutoRender && len(line.words) > 0 {
				if timing == nil {
					timing = make(map[int][]transcriptionWord)
				}
				timing[len(cues)] = line.words
			}
			cues = append(cues, line.ShopClipCue)
		}
	}
	plan.Transcript, plan.ASRWordTimes = cues, timing
	return nil
}

type shopClipLine struct {
	ShopClipCue
	words []transcriptionWord
}

func layoutShopClipCue(cue ShopClipCue, words []transcriptionWord, pauses []shopClipPause, hotwords []string, columns int) ([]shopClipLine, error) {
	runes := []rune(cue.Text)
	cuts := shopClipCuts(cue.Text, runes, words, hotwords)
	if len(cuts) == 0 || cuts[len(cuts)-1].at != len(runes) {
		return nil, fmt.Errorf("字幕断句与识别文字不一致")
	}
	if len(words) > 0 {
		cue.StartMs, cue.EndMs = words[0].StartMs, words[len(words)-1].EndMs
	} else {
		alignShopClipPauses(&cue, cuts, pauses)
		estimateShopClipTimes(cuts, cue)
	}
	var lines []shopClipLine
	start := cue.StartMs
	previous := shopClipCut{}
	for len(cuts) > 0 {
		minimum := int64(shopClipReadMs)
		// Dense speech may need more than two display lines in one reading interval.
		if len(runes)-previous.at > shopClipCaptionMaxRunes/2 && cue.EndMs-start < 2*shopClipReadMs {
			minimum = shopClipCaptionMinSplitMs
		}
		next := nextShopClipCut(cuts, previous, start, cue.EndMs, columns, minimum)
		if next < 0 {
			return nil, fmt.Errorf("识别字幕过密，无法在原时间内完整分句，请检查音轨后重试")
		}
		cut := cuts[next]
		part := strings.TrimSpace(string(runes[previous.at:cut.at]))
		line := shopClipLine{ShopClipCue: ShopClipCue{StartMs: start, EndMs: cut.endMs, Text: part}}
		if len(words) > 0 {
			base := 0
			if previous.word > 0 {
				base = words[previous.word-1].Through
			}
			for _, w := range words[previous.word:cut.word] {
				w.Through -= base
				line.words = append(line.words, w)
			}
		}
		lines = append(lines, line)
		start, previous, cuts = cut.nextMs, cut, cuts[next+1:]
	}
	return lines, nil
}

// Estimate only between known boundaries, never across a detected pause.
func estimateShopClipTimes(cuts []shopClipCut, cue ShopClipCue) {
	cuts[len(cuts)-1].endMs = cue.EndMs
	start, first, width := cue.StartMs, 0, 0
	for i, anchor := range cuts {
		if anchor.endMs == 0 {
			continue
		}
		for j := first; j < i; j++ {
			ms := start + (anchor.endMs-start)*int64(cuts[j].width-width)/int64(anchor.width-width)
			cuts[j].endMs, cuts[j].nextMs = ms, ms
		}
		start, first, width = anchor.nextMs, i+1, anchor.width
	}
}

func nextShopClipCut(cuts []shopClipCut, previous shopClipCut, start, end int64, columns int, minimum int64) int {
	last, punctuation := -1, -1
	for i, cut := range cuts {
		if cut.at-previous.at > shopClipCaptionMaxRunes {
			break
		}
		if i == len(cuts)-1 {
			return i
		}
		if cut.endMs-start < minimum || end-cut.nextMs < minimum {
			continue
		}
		if cut.nextMs-cut.endMs >= shopClipPauseMs {
			return i
		}
		width := cut.width - previous.width
		if cut.punctuation && width >= columns/2 {
			punctuation = i
		}
		if width >= columns && cuts[len(cuts)-1].width-cut.width >= min(6, columns/2) {
			if punctuation >= 0 {
				return punctuation
			}
			if width > columns && last >= 0 && cuts[last].width-previous.width >= columns/2 {
				return last
			}
			return i
		}
		last = i
	}
	return last
}

func shopClipCaptionRuneWidth(r rune) int {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x1f000 {
		return 2
	}
	return 1
}

func shopClipCaptionBoundary(text []rune, at int) bool {
	if at == len(text) {
		return true
	}
	previous, next := text[at-1], text[at]
	if previous == '\u200d' || next == '\u200d' || unicode.IsMark(next) || next >= 0xfe00 && next <= 0xfe0f || next >= 0x1f3fb && next <= 0x1f3ff || next >= 0xe0100 && next <= 0xe01ef {
		return false
	}
	if previous >= 0x1f1e6 && previous <= 0x1f1ff && next >= 0x1f1e6 && next <= 0x1f1ff {
		count := 0
		for i := at - 1; i >= 0 && text[i] >= 0x1f1e6 && text[i] <= 0x1f1ff; i-- {
			count++
		}
		return count%2 == 0
	}
	return true
}
