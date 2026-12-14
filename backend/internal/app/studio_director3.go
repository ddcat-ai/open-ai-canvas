package app

import (
	"regexp"
	"strings"
	"unicode"
)

// The director supplies these once. Expand them into the actual shot text so
// existing editors and model-specific segment builders keep the same anchors.
type studioPart struct {
	Name string `json:"name"`
	Look string `json:"look"`
}

const studioPartsRule = `
【同一商品的不同部件】按原图和演示识别独立实物，套装在 director 内附 parts 数组，每项 {"name":"唯一固定部件名","look":"可见形状颜色及识别点"}，不超过8件。单件商品可省略。只写确认的特征，不写编号。各镜 visual 逐字复用对应部件名及商品参考图编号，不用统称代替。不同部件不可互变。递交必须看见谁交谁接，切新部件前先拍旧件落点与新件所在位置，优先用同框中景或连续移镜，再切操作特写；组装先分清各件，再看见接合。揭晓前不提前露品。把交接写进实际动作，不能只在说明里解释。`

const studioPartReview = `
对照 director.parts、propPolicy 和商品图说明，按镜核实同名同物、形色一致。尤其检查从手中小件直接跳到外形不同的另一部件，缺少前件落点和后件来源，或把配件当主体。即使道具说明正确，实际 visual 缺失桥接仍判 content，优先在原镜时长内改成可见交接或同框，保留出场时间。检查开头是否给出可辨识期待、中段有无推进、结尾是否用实际变化兑现；带货用真实结果让人记住商品，避免收尾集中念参数。`

func bindStudioParts(script *ViralScript) {
	if script.Director == nil {
		return
	}
	parts := script.Director.Parts
	script.Director.Parts = nil
	seen := map[string]bool{}
	for _, p := range parts {
		p.Name = strings.TrimSpace(p.Name)
		p.Look = strings.TrimSpace(p.Look)
		if len([]rune(p.Name)) < 2 || len([]rune(p.Name)) > 18 || p.Look == "" || seen[p.Name] || strings.ContainsAny(p.Name+p.Look, "@\r\n") {
			continue
		}
		p.Look = videoReplicationClipRunes(p.Look, 32)
		seen[p.Name] = true
		script.Director.Parts = append(script.Director.Parts, p)
		if len(seen) == 8 {
			break
		}
	}
	for i := range script.Shots {
		s := &script.Shots[i]
		var anchors []string
		for _, p := range script.Director.Parts {
			if strings.Contains(s.Visual, p.Name) && !strings.Contains(s.Visual, p.Look) {
				anchors = append(anchors, p.Name+"："+p.Look)
			}
		}
		if len(anchors) > 0 {
			s.Visual += "（" + strings.Join(anchors, "；") + "）"
		}
	}
}

var studioNumber = regexp.MustCompile(`[0-9]+(\.[0-9]+)?(毫升|分钟|公斤|元|kg|ml|cm|mm|%)?`)

// Count decimal digits and units as pronounced. Do not change the displayed
// copy, reference IDs, or the spelling of the actual price.
func studioSpeechFits(shot ViralScriptShot, seconds float64, final bool) bool {
	text := viralSpokenDialogue(shot.Voiceover)
	if !viralDialogueFits(shot.Voiceover, seconds) {
		return false
	}
	if strings.IndexFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
		return true
	}
	spoken := studioNumber.ReplaceAllStringFunc(text, func(n string) string {
		n = strings.NewReplacer("ml", "毫升", "kg", "公斤", "cm", "厘米", "mm", "毫米", "%", "百分之", ".", "点").Replace(n)
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return '数'
			}
			return r
		}, n)
	})
	units := viralDialogueUnits(spoken)
	if units <= 12 {
		return true
	}
	speed := 3.6
	if strings.Contains(shot.Delivery, "慢") || strings.Contains(shot.Delivery, "沉稳") || strings.Contains(shot.Delivery, "深情") {
		speed = 3.1
	}
	if studioNumber.MatchString(text) {
		speed = min(speed, 3.2)
	}
	if final {
		speed = min(speed, 3.3)
		seconds -= 0.5
	}
	return float64(units)*4/speed <= float64(viralDialogueMaxUnits(spoken, seconds))
}

type studioHeardLine struct {
	Shot  int    `json:"shot"`
	Text  string `json:"text"`
	Clear *bool  `json:"clear"`
}

func hasStudioSpeech(shots []ViralScriptShot) bool {
	for _, s := range shots {
		if viralDialogueUnits(s.Voiceover) > 0 {
			return true
		}
	}
	return false
}
func studioWords(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Missing evidence stays unverified. Suspected mismatches never trigger billing.
func compareStudioSpeech(result *viralOutputReviewResponse, shots []ViralScriptShot, duration float64) bool {
	if !hasStudioSpeech(shots) {
		return true
	}
	byShot := map[int]studioHeardLine{}
	for _, line := range result.Heard {
		if _, ok := byShot[line.Shot]; ok || line.Shot < 1 || line.Shot > len(shots) {
			return false
		}
		byShot[line.Shot] = line
	}
	complete := true
	for i, s := range shots {
		if viralDialogueUnits(s.Voiceover) == 0 {
			continue
		}
		l := byShot[i+1]
		if l.Clear == nil || (*l.Clear && studioWords(l.Text) == "") || s.Start < 0 || min(duration, s.End) <= s.Start {
			complete = false
			continue
		}
		want := strings.TrimSpace(viralSpokenDialogue(s.Voiceover))
		if *l.Clear && studioWords(want) == studioWords(l.Text) {
			continue
		}
		duplicate := false
		for _, v := range result.Issues {
			if v.Dimension == "sound" && v.Start < s.End && v.End > s.Start {
				duplicate = true
			}
		}
		if duplicate {
			continue
		}
		if len(result.Issues) >= 8 {
			complete = false
			continue
		}
		got := videoReplicationClipRunes(strings.TrimSpace(l.Text), 180)
		if got == "" {
			got = "未听清完整台词"
		}
		result.Issues = append(result.Issues, ViralOutputDeviation{Dimension: "sound", Start: s.Start, End: min(duration, s.End), Expected: videoReplicationClipRunes(want, 180), Observed: "原声听辨待核对：" + got, Suggestion: "回听该段，核对发音、字词和音色，必要时精简口播并预留停顿。"})
	}
	return complete
}
