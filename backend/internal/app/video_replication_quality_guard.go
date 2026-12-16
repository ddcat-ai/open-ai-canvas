package app

import (
	"encoding/json"
	"fmt"
	"strings"
)

func (i *videoReplicationProductIssue) UnmarshalJSON(b []byte) error {
	var raw struct {
		Start, End *float64
		Evidence   string
	}
	*i = videoReplicationProductIssue{Start: -1}
	if json.Unmarshal(b, &raw) == nil && raw.Start != nil && raw.End != nil {
		*i = videoReplicationProductIssue{*raw.Start, *raw.End, raw.Evidence}
	}
	return nil
}

func replicationExpectedCaptions(b *VideoReplicationStoryboard) string {
	if !b.SubtitlesAdapted {
		return ""
	}
	var lines []string
	for _, s := range b.Shots {
		lines = append(lines, s.Subtitle)
	}
	return videoReplicationClipRunes(strings.Join(lines, " "), 1200)
}

func usableReplicationLine(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && !videoReplicationNoneText(text) && text != "无台词" && text != "无人声"
}

// Use the same midpoint rule as videoReplicationAssignVoiceLines. A pause or
// a sentence straddling a cut must not require a second copy of the line.
func validateReplicationShotSpeech(p VideoReplicationParameters, a *VideoReplicationAnalysis, b *VideoReplicationStoryboard) error {
	if p.ViralSource != "" || p.AudioMode == "mute" || a == nil || b == nil || len(a.Videos) == 0 || (!b.VoiceAdapted && p.AudioMode != "replace" && !p.RewriteVoice) {
		return nil
	}
	source := videoReplicationVoiceLineSource(a)
	for n, shot := range b.Shots {
		if usableReplicationLine(shot.Voiceover) || shot.SourceEndMs <= shot.SourceStartMs {
			continue
		}
		needs := false
		if source != nil {
			for _, line := range source.Segments {
				mid := (line.StartMs + line.EndMs) / 2
				text := strings.TrimSpace(line.Text)
				if mid >= shot.SourceStartMs && mid < shot.SourceEndMs && usableReplicationLine(text) {
					needs = true
					break
				}
			}
		}
		for _, seen := range a.Videos[0].Shots {
			mid := (seen.StartMs + seen.EndMs) / 2
			if !seen.SpeechDetected || mid < shot.SourceStartMs || mid >= shot.SourceEndMs {
				continue
			}
			covered := false
			if source != nil {
				for _, line := range source.Segments {
					if line.StartMs < seen.EndMs && line.EndMs > seen.StartMs && usableReplicationLine(line.Text) {
						covered = true
						break
					}
				}
			}
			if !covered {
				needs = true
				break
			}
		}
		if needs {
			return BadAuthRequest(fmt.Sprintf("第 %d 段（%.1f–%.1f 秒）检测到讲话但缺少台词，请重新分析并核对。未提交视频生成", n+1, float64(shot.SourceStartMs)/1000, float64(shot.SourceEndMs)/1000))
		}
	}
	return nil
}
