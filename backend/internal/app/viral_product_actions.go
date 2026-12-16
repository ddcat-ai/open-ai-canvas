package app

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const studioProductFirst = `
【带货主线】先选一个目标顾客愿意为之购买的真实优势，再从它倒推故事。黄金三秒把该优势对应的困境、反常结果或对比拍出来。可荒诞、可抽象，夸张放在人物和情境上。出场后尽快用实物操作或细节证明优势，让观众看到具体省了哪一步、解决了什么或获得了什么。留足操作和结果的镜头，不能让配角反应、煽情或无关特写占掉证明时间。结尾让人物因这个优势做选择，回收开场。不强加促销台词。换成普通道具仍然成立，或只记住笑点却说不出为什么选这件商品，就重写。非剧情形式按类型呈现同一优势，不强加人物、反转或对白。
`

const viralOperationRule = `
【全品类商品核验】按这件商品的实际用途判断顾客最关心的选择问题，逐项对照用户说明与同款实拍。选择最能证明优势的一项真实过程或细节，写清对象、条件、动作与能观察到的差异。穿戴可用上身活动看版型，食品可看制作过程与质地，美妆看取用与实际妆感，家居看结构和空间利用，数码看输入与反馈，服务看体验与交付。例子只说明方法，不限定品类，不套用其他产品的动作。无操作的商品用多角度、比例、搭配、场景变化等给出可复核的购买理由，不虚构开关、演示或效果。
有步骤时按实拍逐一核对对象、顺序、部位、方向、用量、次数、持续时间、适用条件和结果。只采用有依据的参数，保留步骤间状态；关键动作前后拍清接触点与反馈，禁镜像、错位、遮挡或跳过关键步骤。不同操作不能互换功能。用户明确要求展示的优势和操作不得省略。创意、参考模板、摘要、旧稿和 evidence 不得改变原始说明；资料有冲突只采用无争议事实。逐镜检查动作、台词和声音是否吻合，人物反应不能单独证明功效。
`

// Preserve explicit instructions when the visual pass adds timed observations.
func viralUsageSteps(steps, demo []string, manual bool) []string {
	var confirmed, visible []string
	for _, s := range steps {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "【用户】") || (manual && !strings.HasPrefix(s, "【")):
			confirmed = append(confirmed, s)
		case strings.HasPrefix(s, "【可见】"):
			visible = append(visible, s)
		}
	}
	return viralCleanTags(append(append(confirmed, demo...), visible...))
}

// A narrow guard for unambiguous button mappings. Open-ended actions and
// evidence across shots still need the independent visual/script reviewer.
type viralTrigger struct{ part, press string }
type viralControls map[viralTrigger]string

var (
	viralPartName = strings.NewReplacer("脚掌", "脚", "侧", "", "边", "", "按键", "键", "按钮", "键")
	viralPart     = regexp.MustCompile(`[左右](?:侧|边)?(?:脚掌?|按键|按钮|键|耳)|(?:电源|功能|模式|开关|录音|播放)(?:按键|按钮|键)`)
	viralPress    = regexp.MustCompile(`长按|双击|双按|单击|单按|[一两二12](?:下|次)`)
	viralEffect   = regexp.MustCompile(`自动(?:连续|循环)?播放|循环播放|回放|(?:昨晚|之前|先前).{0,26}(?:流出|响起|传出)|播放(?:出)?[^。；，\n]{0,12}(?:录制|录下|录音)|录音|录制|儿歌|开机|关机|暂停|切歌|下一曲|上一曲|增大音量|减小音量`)
	viralNegative = regexp.MustCompile(`没有|并无|未响|未播放|未开启|不播放|不响|并非|不要|未能|不是|不会|不能|禁止|不触发|切勿|不得|误以为|以为|[?？]`)
)

func viralControlEffects(text string, visit func(viralTrigger, string, string)) {
	for _, line := range strings.Split(text, "\n") {
		part := ""
		hits := viralPress.FindAllStringIndex(line, -1)
		last := 0
		for i, h := range hits {
			before := line[last:h[0]]
			if j := strings.LastIndexAny(before, "。！？；"); j >= 0 {
				part = ""
				_, size := utf8.DecodeRuneInString(before[j:])
				before = before[j+size:]
			}
			parts := viralPart.FindAllString(before, -1)
			if len(parts) > 0 {
				part = parts[len(parts)-1]
			}
			end := len(line)
			if i+1 < len(hits) {
				end = hits[i+1][0]
			}
			after := line[h[1]:end]
			last = h[1]
			press := line[h[0]:h[1]]
			verb := strings.ContainsAny(press, "按击")
			if verb || strings.HasSuffix(strings.TrimSpace(before), "按") || strings.HasSuffix(strings.TrimSpace(before), "按了") {
				if p := viralPart.FindStringIndex(after); p != nil && utf8.RuneCountInString(after[:p[0]]) <= 9 && !strings.ContainsAny(after[:p[0]], "。！？，；是") && !viralEffect.MatchString(after[:p[0]]) {
					part = after[p[0]:p[1]]
					last += p[1]
					after = after[p[1]:]
				}
			}
			if part == "" || (!verb && !strings.ContainsAny(before, "按击点触") && len(parts) == 0 && strings.TrimSpace(before) != "") {
				continue
			}
			if j := strings.IndexAny(after, "；！？"); j >= 0 {
				after = after[:j]
			}
			if p := viralPart.FindStringIndex(after); p != nil {
				after = after[:p[0]]
			}
			// Bound both matching and allocation even for very long free-form notes.
			if len(after) > 55 {
				n := 0
				for pos := range after {
					if n == 55 {
						after = after[:pos]
						break
					}
					n++
				}
			}
			at := viralEffect.FindStringIndex(after)
			if at == nil || viralNegative.MatchString(before+after[:at[0]]) || strings.HasSuffix(strings.TrimSpace(after[:at[0]]), "无") {
				continue
			}
			effect := after[at[0]:at[1]]
			switch {
			case strings.Contains(after, "录音回放") || strings.Contains(after, "/回放") || effect == "回放" || strings.HasPrefix(effect, "播放") || strings.HasSuffix(effect, "流出") || strings.HasSuffix(effect, "响起") || strings.HasSuffix(effect, "传出"):
				effect = "回放"
			case effect == "录制":
				effect = "录音"
			case strings.Contains(effect, "播放"):
				effect = "自动播放"
			case effect == "儿歌":
				// A song can be mentioned or recorded without being played.
				if !strings.Contains(after[:at[0]], "播") && !strings.Contains(after[:at[0]], "响") && !strings.HasPrefix(after[at[1]:], "响起") && !strings.HasPrefix(after[at[1]:], "播放") {
					continue
				}
				effect = "播放儿歌"
			}
			if press != "长按" {
				if strings.ContainsAny(press, "两二2双") {
					press = "按两下"
				} else {
					press = "按一下"
				}
			}
			key := viralTrigger{viralPartName.Replace(part), press}
			visit(key, effect, strings.TrimSpace(line[h[0]-len(before):last+len(after)]))
		}
	}
}

func viralConfirmedControls(options *ViralPlanOptions, insight ViralInsight) viralControls {
	rules := viralControls{}
	if options == nil {
		return rules
	}
	if options.Insight != nil {
		insight = *options.Insight
	}
	for _, s := range viralUsageSteps(insight.UsageSteps, nil, options.Insight != nil) {
		viralControlEffects(s, func(k viralTrigger, v, _ string) {
			if _, ok := rules[k]; !ok {
				rules[k] = v
			}
		})
	}
	for _, s := range append([]string{options.Supplement}, viralConfirmedAnswers(options)...) {
		viralControlEffects(s, func(k viralTrigger, v, _ string) { rules[k] = v })
	}
	return rules
}

func (rules viralControls) instruction() string {
	var parts []string
	for k, v := range rules {
		parts = append(parts, k.part+k.press+"→"+v)
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	return "已确认按法（只执行当前镜头涉及的动作）：" + strings.Join(parts, "；") + "。"
}

func (rules viralControls) conflict(text string) (quote, detail string) {
	if len(rules) == 0 {
		return
	}
	viralControlEffects(text, func(k viralTrigger, v, q string) {
		expected := rules[k]
		if expected == "" || v == expected || detail != "" || (expected == "自动播放" && v == "播放儿歌") {
			return
		}
		quote = q
		detail = fmt.Sprintf("请核对商品操作，%s%s对应「%s」，稿件写成了「%s」", k.part, k.press, expected, v)
	})
	return
}

func (rules viralProductRules) checkShots(script ViralScript) []viralScriptReviewIssue {
	var issues []viralScriptReviewIssue
	for i, s := range script.Shots {
		for _, field := range []string{s.Visual, s.Voiceover, s.Performance, s.Sound, s.Evidence, s.Overlay, s.Camera, s.Transition, s.Framing} {
			if q, d := rules.conflict(field); d != "" {
				issues = append(issues, viralScriptReviewIssue{Shot: i + 1, Kind: "content", Quote: q, Detail: d})
				break
			}
		}
		if len(issues) == 4 {
			break
		}
	}
	return issues
}
