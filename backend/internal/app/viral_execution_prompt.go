package app

import (
	"fmt"
	"strings"
)

// The preview already contains shot direction. Preserve the editable prompt
// verbatim and add only saved constraints that are not already present in it.
func viralMissingDirection(script ViralScript, prompt string, start, end int) string {
	var lines []string
	missing := func(value string) bool {
		return strings.TrimSpace(value) != "" && !strings.Contains(prompt, strings.TrimSpace(value))
	}
	if d := script.Director; d != nil {
		inAnyShot, inThisSegment, _ := viralSegmentProductPresence(script.Shots, start, end)
		omitProductProp := inAnyShot && !inThisSegment
		for _, field := range []struct {
			label, value string
			skip         bool
		}{
			{"调性", d.Tone, false}, {"节奏", d.Pacing, false}, {"道具依据", d.PropPolicy, omitProductProp},
		} {
			if !field.skip && missing(field.value) {
				lines = append(lines, field.label+"："+field.value)
			}
		}
	}
	for _, shot := range script.Shots {
		if shot.End <= float64(start) || shot.Start >= float64(end) {
			continue
		}
		var fields []string
		if missing(shot.Performance) {
			fields = append(fields, "表演="+shot.Performance)
		}
		if missing(shot.Transition) {
			fields = append(fields, "衔接="+shot.Transition)
		}
		if len(fields) > 0 {
			lines = append(lines, fmt.Sprintf("%g-%g秒：%s", max(shot.Start-float64(start), 0), min(shot.End-float64(start), float64(end-start)), strings.Join(fields, "；")))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\n## 补充执行约束\n" + strings.Join(lines, "\n")
}
