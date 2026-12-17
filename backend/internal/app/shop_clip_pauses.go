package app

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

const shopClipPauseMs = 360

type shopClipPause struct {
	start, end int64
}

func shopClipNeedsPauses(segments []timelineTranscriptionSegment) bool {
	for _, segment := range segments {
		if len(segment.words) == 0 && segment.EndMs-segment.StartMs >= 2*shopClipReadMs+shopClipPauseMs && strings.ContainsAny(strings.TrimRight(segment.Text, shopClipStops+". "), shopClipStops+".") {
			return true
		}
	}
	return false
}

// Use the same mono WAV as ASR. Machine-readable metadata avoids parsing
// localized FFmpeg log lines. At EOF a trailing silence has no end event.
func shopClipPauses(ctx context.Context, wav string, durationMs int64) ([]shopClipPause, error) {
	filter := fmt.Sprintf("silencedetect=noise=-40dB:d=%dms,ametadata=mode=print:file=-", shopClipPauseMs)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", wav, "-af", filter, "-f", "null", "-")
	hideCommandWindow(cmd)
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("检测口播停顿失败: %w", err)
	}
	var pauses []shopClipPause
	for line := range strings.SplitSeq(string(data), "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		if key != "lavfi.silence_start" && key != "lavfi.silence_end" {
			continue
		}
		seconds, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return nil, fmt.Errorf("音频停顿时间无效")
		}
		ms := int64(math.Round(seconds * 1000))
		if key == "lavfi.silence_start" {
			pauses = append(pauses, shopClipPause{ms, durationMs})
		} else if len(pauses) > 0 {
			pauses[len(pauses)-1].end = ms
		}
	}
	return pauses, nil
}

// A quiet interval without a matching clause is not evidence of a word
// boundary. Preserve the sentence clock if the pauses are ambiguous.
func alignShopClipPauses(cue *ShopClipCue, cuts []shopClipCut, pauses []shopClipPause) {
	var gaps []shopClipPause
	start, end := cue.StartMs, cue.EndMs
	for _, pause := range pauses {
		if pause.start >= end {
			break
		}
		if pause.end <= start {
			continue
		}
		switch {
		case pause.start <= start:
			start = pause.end
		case pause.end >= end:
			end = pause.start
		default:
			gaps = append(gaps, pause)
		}
	}
	if len(gaps) == 0 || end-start < int64(len(gaps)+1)*shopClipReadMs {
		return
	}
	var boundaries []int
	for i := range cuts[:len(cuts)-1] {
		if cuts[i].punctuation {
			boundaries = append(boundaries, i)
		}
	}
	if len(boundaries) != len(gaps) {
		return
	}
	total := int64(cuts[len(cuts)-1].width)
	previous := start
	for i, at := range boundaries {
		gap := gaps[i]
		expected := start + (end-start)*int64(cuts[at].width)/total
		if gap.start-previous < shopClipReadMs || expected < gap.start-750 || expected > gap.end+750 {
			return
		}
		previous = gap.end
	}
	if end-previous < shopClipReadMs {
		return
	}
	cue.StartMs, cue.EndMs = start, end
	for i, at := range boundaries {
		cuts[at].endMs, cuts[at].nextMs = gaps[i].start, gaps[i].end
	}
}
