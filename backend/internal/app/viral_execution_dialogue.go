package app

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var viralExecutionTimecode = regexp.MustCompile(`^\s*(?:[-*]\s*)?([0-9]+(?:\.[0-9]+)?)\s*[-–—~～]\s*([0-9]+(?:\.[0-9]+)?)\s*秒`)
var viralExecutionSpeechLine = regexp.MustCompile(`^\s*(?:[-*]\s*)?(?:口播|对白|台词|旁白)\s*[:：]\s*(.*)$`)

// Validate the explicit speech contract without rewriting the user's prompt.
// Free-form visual text remains editable. Speech hidden in arbitrary prose is
// not inferable here; only saved lines and explicit platform speech fields are
// checked, without treating every quoted string as spoken dialogue.
func validateViralExecutionDialogue(script ViralScript, segments []ViralGenerateSegment) error {
	covered := make(map[int]bool)
	start := 0.0
	for segmentIndex, segment := range segments {
		end := start + float64(segment.Seconds)
		expected := make(map[int]string)
		for shotIndex, shot := range script.Shots {
			line := viralExecutionDialogueText(shot.Voiceover)
			if line == "" || shot.End <= start || shot.Start >= end {
				continue
			}
			if shot.Start < start || shot.End > end {
				return fmt.Errorf("镜头 %d 的对白跨越第 %d 段边界，请先调整并保存镜头时长，让完整台词落在同一生成片段内", shotIndex+1, segmentIndex+1)
			}
			if !strings.Contains(segment.Prompt, line) {
				return fmt.Errorf("第 %d 段提示词改动或遗漏了镜头 %d 的台词，请先保存脚本修改", segmentIndex+1, shotIndex+1)
			}
			expected[shotIndex], covered[shotIndex] = line, true
		}
		seen := make(map[int]bool)
		lines := strings.Split(segment.Prompt, "\n")
		shotStart, shotEnd, hasTime := 0.0, 0.0, false
		for lineIndex := 0; lineIndex < len(lines); lineIndex++ {
			line := strings.TrimSpace(lines[lineIndex])
			if match := viralExecutionTimecode.FindStringSubmatch(line); match != nil {
				shotStart, _ = strconv.ParseFloat(match[1], 64)
				shotEnd, _ = strconv.ParseFloat(match[2], 64)
				hasTime = true
				continue
			}
			if strings.HasPrefix(line, "#") {
				hasTime = false
			}
			match := viralExecutionSpeechLine.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			text := strings.TrimSpace(match[1])
			// A saved exchange may contain its own quoted lines inside the UI's
			// outer quotes. Match the known shot and its exact line count first;
			// a closing quote on the first speaker's line is not the field end.
			for shotIndex, saved := range expected {
				shot := script.Shots[shotIndex]
				extraLines := strings.Count(saved, "\n")
				if !hasTime || extraLines == 0 || lineIndex+extraLines >= len(lines) ||
					math.Abs(shot.Start-start-shotStart) >= 1e-9 || math.Abs(shot.End-start-shotEnd) >= 1e-9 {
					continue
				}
				candidate := text + "\n" + strings.Join(lines[lineIndex+1:lineIndex+extraLines+1], "\n")
				if viralExecutionDialogueText(candidate) == saved {
					text = candidate
					lineIndex += extraLines
					break
				}
			}
			// The UI wraps the whole saved voiceover in quotes, including a
			// multiline exchange. Consume that one field before matching shots.
			if closing := viralExecutionClosingQuote(text); closing != "" && !strings.HasSuffix(text, closing) {
				for lineIndex+1 < len(lines) {
					next := strings.TrimSpace(lines[lineIndex+1])
					if viralExecutionTimecode.MatchString(next) || strings.HasPrefix(next, "#") {
						break
					}
					lineIndex++
					text += "\n" + strings.TrimSpace(lines[lineIndex])
					if strings.HasSuffix(strings.TrimSpace(text), closing) {
						break
					}
				}
			}
			text = viralExecutionDialogueText(text)
			if text == "" || viralExecutionNoSpeech(text, expected) {
				continue
			}
			if !hasTime || shotStart < 0 || shotEnd <= shotStart || shotEnd > float64(segment.Seconds) {
				return fmt.Errorf("第 %d 段的对白缺少有效镜头时间，请先保存脚本修改并保留对应的逐秒分镜", segmentIndex+1)
			}
			matched := -1
			for shotIndex, saved := range expected {
				shot := script.Shots[shotIndex]
				if saved == text && math.Abs(shot.Start-start-shotStart) < 1e-9 && math.Abs(shot.End-start-shotEnd) < 1e-9 {
					matched = shotIndex
					break
				}
			}
			if matched < 0 {
				return fmt.Errorf("第 %d 段新增、改写了台词或更改了说话时段，请先保存脚本修改", segmentIndex+1)
			}
			if seen[matched] {
				return fmt.Errorf("第 %d 段重复标注了镜头 %d 的台词，请删除重复口播；需要重复说话时请先保存脚本修改", segmentIndex+1, matched+1)
			}
			seen[matched] = true
		}
		start = end
	}
	for shotIndex, shot := range script.Shots {
		if viralExecutionDialogueText(shot.Voiceover) != "" && !covered[shotIndex] {
			return fmt.Errorf("镜头 %d 的台词没有对应生成片段，请先调整并保存镜头时长", shotIndex+1)
		}
	}
	return nil
}

func viralExecutionDialogueText(text string) string {
	return strings.Trim(strings.TrimSpace(text), "\"'“”‘’「」『』")
}

func viralExecutionClosingQuote(text string) string {
	for _, pair := range [][2]string{{"“", "”"}, {"‘", "’"}, {"「", "」"}, {"『", "』"}, {"\"", "\""}, {"'", "'"}} {
		if strings.HasPrefix(text, pair[0]) {
			return pair[1]
		}
	}
	return ""
}

func viralExecutionNoSpeech(text string, expected map[int]string) bool {
	for _, saved := range expected {
		if text == saved {
			return false
		}
	}
	switch text {
	case "无", "无。", "无口播", "无对白", "无台词", "无旁白":
		return true
	}
	return false
}
