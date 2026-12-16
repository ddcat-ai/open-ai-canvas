package app

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Use the product's own instructions. No category list or catalog match is
// required. Only literal, unambiguous contradictions warrant a local veto.
// Paraphrases, alternative uses and creative editing are reviewed in context.
type viralProductRules struct {
	buttons    viralControls
	order      [][2]string
	directions map[string]string
	steps      []string
	details    []string
}

var (
	viralOrderPattern     = regexp.MustCompile(`先([\p{Han}A-Za-z0-9]{2,16}?)[，,、 ]*再([\p{Han}A-Za-z0-9]{2,16})`)
	viralDirectionPattern = regexp.MustCompile(`(逆时针|顺时针|向左|向右|向上|向下|向内|向外)(旋开|拧开|旋紧|拧紧|旋转|转动|滑动|推入|拉出|拨动|掀开|折叠|翻折|撕开)([\p{Han}A-Za-z0-9]{0,12})`)
	viralUncertainAction  = regexp.MustCompile(`不要|不用|不可|不能|禁止|没有|并非|并未|无需|不必|误以为|错误|反例|示错|切勿|假设|倒叙|倒放|回忆|回放|闪回|[?？]`)
	viralPairOpposite     = map[string]string{"逆时针": "顺时针", "顺时针": "逆时针", "向左": "向右", "向右": "向左", "向上": "向下", "向下": "向上", "向内": "向外", "向外": "向内"}
)

func newViralProductRules(o *ViralPlanOptions, in ViralInsight) viralProductRules {
	rules := viralProductRules{buttons: viralConfirmedControls(o, in), directions: map[string]string{}}
	if o == nil {
		return rules
	}
	if o.Insight != nil {
		in = *o.Insight
	}
	// A user correction overrides a mistaken summary. Do not add guesses or
	// silently copy instructions from creative references to the render.
	for _, s := range append([]string{o.Supplement}, viralConfirmedAnswers(o)...) {
		rules.learn(s, true)
	}
	for _, s := range viralUsageSteps(in.UsageSteps, nil, o.Insight != nil) {
		if _, d := rules.conflict(s); d != "" {
			continue
		}
		rules.learn(s, false)
		rules.steps = append(rules.steps, s)
	}
	for _, s := range viralUsageSteps(in.Features, nil, o.Insight != nil) {
		if _, d := rules.conflict(s); d == "" {
			rules.details = append(rules.details, s)
		}
	}
	return rules
}

func (r *viralProductRules) learn(s string, explicit bool) {
	for _, clause := range strings.FieldsFunc(s, func(c rune) bool { return strings.ContainsRune("。；;！\n", c) }) {
		if viralUncertainAction.MatchString(clause) || strings.ContainsAny(clause, "或可") {
			continue
		}
		for _, m := range viralOrderPattern.FindAllStringSubmatch(clause, 6) {
			a, b := m[1], m[2]
			if strings.Contains(a, b) || strings.Contains(b, a) {
				continue
			}
			found := false
			for _, pair := range r.order {
				if pair == [2]string{a, b} || pair == [2]string{b, a} {
					found = true
					break
				}
			}
			if !found {
				r.order = append(r.order, [2]string{a, b})
			}
		}
		for _, m := range viralDirectionPattern.FindAllStringSubmatch(clause, 6) {
			if m[3] == "" {
				continue
			}
			key := m[2] + m[3]
			if explicit || r.directions[key] == "" {
				r.directions[key] = m[1]
			}
		}
	}
}

// Compare only literal reversed instructions; the order of independently
// edited clips alone is not proof of a reversed operating sequence.
func (r viralProductRules) conflict(text string) (string, string) {
	if q, d := r.buttons.conflict(text); d != "" {
		return q, d
	}
	if len(r.order) == 0 && len(r.directions) == 0 {
		return "", ""
	}
	for _, clause := range strings.FieldsFunc(text, func(c rune) bool { return strings.ContainsRune("。；;！\n", c) }) {
		if viralUncertainAction.MatchString(clause) {
			continue
		}
		for _, m := range viralOrderPattern.FindAllStringSubmatch(clause, -1) {
			for _, pair := range r.order {
				if m[1] == pair[1] && m[2] == pair[0] {
					return m[0], fmt.Sprintf("商品步骤写反了，应先%s，再%s", pair[0], pair[1])
				}
			}
		}
		for _, m := range viralDirectionPattern.FindAllStringSubmatch(clause, -1) {
			key := m[2] + m[3]
			if want := r.directions[key]; want != "" && want == viralPairOpposite[m[1]] {
				return m[0], "商品操作方向与说明不符，应" + want + key
			}
		}
	}
	return "", ""
}

func (r viralProductRules) instruction() string {
	parts := []string{}
	if buttons := r.buttons.instruction(); buttons != "" {
		parts = append(parts, buttons)
	}
	for _, pair := range r.order {
		parts = append(parts, "先"+pair[0]+"，再"+pair[1])
	}
	for key, dir := range r.directions {
		parts = append(parts, dir+key)
	}
	sort.Strings(parts)
	return strings.Join(parts, "；")
}
