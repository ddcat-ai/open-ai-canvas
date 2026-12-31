package production

import (
	"fmt"
	"slices"
	"strings"
)

type SourceWindow struct {
	StartQuote    string `json:"startQuote"`
	EndQuote      string `json:"endQuote"`
	RevisitReason string `json:"revisitReason,omitempty"`
}

func (window SourceWindow) Bounds(text string) (int, int, error) {
	start, end := strings.TrimSpace(window.StartQuote), strings.TrimSpace(window.EndQuote)
	if dialogueKey(start) == "" || dialogueKey(end) == "" {
		return 0, 0, fmt.Errorf("取材必须给出含正文的首尾原文引句")
	}
	first, last := strings.Index(text, start), strings.Index(text, end)
	if first < 0 || last < 0 || strings.LastIndex(text, start) != first || strings.LastIndex(text, end) != last {
		return 0, 0, fmt.Errorf("取材首尾引句在本章中不存在或不唯一")
	}
	if last < first || last+len(end) < first+len(start) {
		return 0, 0, fmt.Errorf("取材尾句位于起句之前")
	}
	return first, last + len(end), nil
}

func validatePlanWindows(episodes []PlannedEpisode, chapters []Chapter) error {
	texts := make(map[int]string, len(chapters))
	uses := map[int]int{}
	for _, chapter := range chapters {
		texts[chapter.Index] = chapter.Text
	}
	for _, episode := range episodes {
		for _, chapter := range episode.Chapters {
			uses[chapter]++
		}
	}
	lastEnd := map[int]int{}
	for index, episode := range episodes {
		for chapter := range episode.SourceWindows {
			if !slices.Contains(episode.Chapters, chapter) {
				return fmt.Errorf("分集 %d 的取材范围引用了不属于本集的第 %d 章", index+1, chapter)
			}
		}
		for _, chapter := range episode.Chapters {
			window, ok := episode.SourceWindows[chapter]
			if !ok {
				if uses[chapter] > 1 {
					return fmt.Errorf("第 %d 章被拆为多集，分集 %d 缺少 sourceWindows 的首尾引句", chapter, index+1)
				}
				continue
			}
			start, end, err := window.Bounds(texts[chapter])
			if err != nil {
				return fmt.Errorf("分集 %d 第 %d 章：%w", index+1, chapter, err)
			}
			if start < lastEnd[chapter] && dialogueKey(window.RevisitReason) == "" {
				return fmt.Errorf("分集 %d 与前集在第 %d 章的取材有重叠或倒序。若为有意复述，请在 revisitReason 中交代回看目的或新视角", index+1, chapter)
			}
			lastEnd[chapter] = max(lastEnd[chapter], end)
		}
	}
	return nil
}
