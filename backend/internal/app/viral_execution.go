package app

import (
	"fmt"
	"regexp"
	"strings"
)

var viralUnconfirmedDirection = regexp.MustCompile(`(?:逆时针|顺时针)(?:方向)?(旋转|转动|旋开|旋紧|拧开|拧紧)`)
var viralUndecidedAction = regexp.MustCompile(`或改为|修正策略|假设已完成|假设已在|空杯[（(]或`)

// Remove an unconfirmed direction from ordinary lid instructions rather than
// teaching a made-up thread direction. Explicit supplied facts and fantasy
// choreography retain their original wording.
func normalizeViralExecution(script *ViralScript, confirmed string, options *ViralPlanOptions) {
	if options.Scene == "创意策划" || options.Format == "brand-concept" || strings.Contains(confirmed, "顺时针") || strings.Contains(confirmed, "逆时针") {
		return
	}
	clean := func(value *string) {
		if strings.Contains(*value, "盖") {
			*value = viralUnconfirmedDirection.ReplaceAllString(*value, "$1")
		}
	}
	for i := range script.Shots {
		shot := &script.Shots[i]
		for _, field := range []*string{&shot.Visual, &shot.Performance, &shot.Voiceover, &shot.Evidence, &shot.Transition} {
			clean(field)
		}
	}
	for i := range script.Narrative {
		clean(&script.Narrative[i].Action)
	}
}

func validateViralExecution(script ViralScript) error {
	for i, shot := range script.Shots {
		if viralUndecidedAction.MatchString(shot.Visual) {
			return fmt.Errorf("镜头%d含未定操作或作者修正笔记，请确定唯一实际画面", i+1)
		}
	}
	return nil
}
