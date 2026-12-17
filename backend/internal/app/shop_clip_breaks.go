package app

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Timing ignores typography only. The displayed sentence always comes from ASR.
func shopClipTimingRune(r rune) bool {
	return !unicode.IsSpace(r) && !strings.ContainsRune("，。！？；、：,.!?;:…“”‘’（）()【】《》", r)
}

func shopClipTimingText(text string) string {
	return strings.Map(func(r rune) rune {
		if !shopClipTimingRune(r) {
			return -1
		}
		return r
	}, text)
}

const shopClipStops = "，。！？；、：,!?;:…"

var shopClipProductToken = regexp.MustCompile(`(?i)[￥¥$€]?[a-z0-9]+(?:[.×/+:_-][a-z0-9]+|,[0-9]{3})*(?:[ ]?(?:毫升|千克|毫克|公斤|公分|厘米|毫米|千米|平方米|平方|英寸|毫安时|毫安|小时|分钟|元|块|升|克|斤|秒|米|瓦|寸|折|件|包|瓶|支|个|套|片|%|％|(?:ml|kg|mg|cm|mm|mah|gb|tb|hz|w|l|g)\b))?`)

// A boundary after a rune is shared by ASR, director reflow and ASS line wrapping.
func shopClipTextBreaks(text string, runes []rune, hotwords []string) []bool {
	safe := make([]bool, len(runes)+1)
	for i := 1; i < len(runes); i++ {
		safe[i] = shopClipCaptionBoundary(runes, i) &&
			!strings.ContainsRune(shopClipStops+".·”’）)]】》", runes[i]) &&
			!strings.ContainsRune("“‘（([【《", runes[i-1]) &&
			!unicode.IsSpace(runes[i])
	}
	safe[len(runes)] = true
	protect := func(start, end int) {
		if end-start <= shopClipCaptionMaxRunes {
			clear(safe[start+1 : end])
		}
	}
	// Regexp offsets are bytes, while word offsets and the subtitle limit are runes.
	bytePos, pos := 0, 0
	for _, m := range shopClipProductToken.FindAllStringIndex(text, -1) {
		start := pos + utf8.RuneCountInString(text[bytePos:m[0]])
		pos = start + utf8.RuneCountInString(text[m[0]:m[1]])
		bytePos = m[1]
		if pos-start <= shopClipCaptionColumns {
			protect(start, pos)
		}
	}
	for _, term := range hotwords {
		if term == "" {
			continue
		}
		n := utf8.RuneCountInString(term)
		offset := 0
		for rest := text; ; {
			idx := strings.Index(rest, term)
			if idx < 0 {
				break
			}
			offset += utf8.RuneCountInString(rest[:idx])
			protect(offset, offset+n)
			offset += n
			rest = rest[idx+len(term):]
		}
	}
	return safe
}

type shopClipCut struct {
	at, width, word int
	endMs, nextMs   int64
	punctuation     bool
}

// Only completed words can end a timed cue. Punctuation belongs to the word
// before it, even if it would be the first character beyond the width target.
func shopClipCuts(text string, runes []rune, words []transcriptionWord, hotwords []string) []shopClipCut {
	safe := shopClipTextBreaks(text, runes, hotwords)
	var cuts []shopClipCut
	var width, spoken, word int
	var previous rune
	for index, r := range runes {
		width += shopClipCaptionRuneWidth(r)
		if shopClipTimingRune(r) {
			spoken++
		}
		if !unicode.IsSpace(r) {
			previous = r
		}
		if !safe[index+1] {
			continue
		}
		cut := shopClipCut{at: index + 1, width: width, punctuation: strings.ContainsRune(shopClipStops, previous) || previous == '.'}
		if len(words) > 0 {
			for word < len(words) && words[word].Through < spoken {
				word++
			}
			if word == len(words) || words[word].Through != spoken || word == len(words)-1 && index+1 != len(runes) {
				continue
			}
			cut.word = word + 1
			cut.endMs = words[word].EndMs
			if cut.word < len(words) {
				cut.nextMs = words[cut.word].StartMs
			}
		}
		cuts = append(cuts, cut)
	}
	return cuts
}
