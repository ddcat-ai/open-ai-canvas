package app

import (
	"encoding/json"
	"regexp"
	"strings"
)

// The same before/after sheets must independently show the performance,
// even when the replacement counts and body appearance are correct.
type replicationFunctionSample struct {
	origin    string // planned outlet only, not the action or the artwork
	Cells     []int  `json:"cells"`
	Expect    string `json:"expect"`
	AxisCells []int  `json:"axisCells,omitempty"`
	Beam      bool   `json:"beam,omitempty"`
	Front     bool   `json:"front,omitempty"`
	Press     bool   `json:"press,omitempty"`
	TriggerMs int64  `json:"triggerMs,omitempty"`
}

type replicationFunctionFinding struct {
	Cell     int                          `json:"cell"`
	Status   string                       `json:"status"`
	Evidence string                       `json:"evidence"`
	Axis     []replicationAxisObservation `json:"axis,omitempty"`
}

type replicationAxisObservation struct {
	Cell     int    `json:"cell"`
	Source   string `json:"source"`
	Body     string `json:"body"`
	Origin   string `json:"origin"`
	Landing  string `json:"landing"`
	Evidence string `json:"evidence"`
}

const replicationAlternativeEmitter = `(?:胸口|胸部|胸前|胸腹|腹部|肚子|身体|躯干|底座|额头|头顶|鬃毛|背部|侧面|下巴|颈部|喉部)`

var (
	replicationReviewClauses       = regexp.MustCompile(`[，,。；;、\n]|但是|但|而|却|并且`)
	replicationReviewDenial        = regexp.MustCompile(`未|没|无|非|不是|不从|不在|不由|不发|不射|不出光|并不|不存在|否认|排除|疑似|可能|似乎|难辨|无法|不确定|看不清|不明确`)
	replicationReviewMouth         = regexp.MustCompile(`嘴部|口鼻|嘴口|口部|吻部|嘴前|嘴巴`)
	replicationReviewWrongEmission = regexp.MustCompile(
		`(?:` + replicationAlternativeEmitter + `|机身)(?:的|处|中心|中央|直接|向前|另|也|开始|明显|再|孔|位置|前方){0,4}(?:出光|发射|射出|发出光束|投射|喷出光|发出光柱)` +
			`|(?:(?:光束|光柱|投影)(?:实际|直接)?(?:来自|从|自|由|起自|始于|源于)|(?:出光点|光源|束根|起点)(?:实际|直接|明显)?(?:是|位于|来自|从|自|在|由|偏到|移到|偏至))(?:玩具|小马|机身|的){0,3}` + replicationAlternativeEmitter)
	replicationReviewOffset   = regexp.MustCompile(`(?:嘴部|口鼻|嘴口|口部|吻部|嘴巴|出光口|光束起点|束根|光轴)(?:明显|向左|向右|位置|发生|整体|向下|向上|相对|前端|中心|与口鼻|与嘴部){0,4}(?:错位|移位|偏移|偏离|侧移|偏到|偏向|偏左|偏右|偏上|偏下|脱离)|(?:出光点|光束|起点|束根|光轴)(?:明显)?(?:偏离|脱离|偏出)(?:嘴部|口鼻|嘴口|口部)`)
	replicationReviewEmission = regexp.MustCompile(`光束|光柱|出光点|射出|发射|投射|投出|光线|光轴|束根|投影起点`)
	replicationReviewDisputed = regexp.MustCompile(`(?:光束|光柱|出光点|起点)(?:并)?(?:并非|未|没|不是|不)(?:来自|在|从|由|位于)(?:嘴部|口鼻|口部)|(?:嘴部|口鼻|口部)(?:无|没有|未见|未)(?:出光|光束|发光|射出)`)
	replicationReviewPassive  = regexp.MustCompile(`反光|反射|倒影|高光|受光|映亮|照亮|光晕|亮斑`)
)

// A negated alternative ("并非从胸口射出") and passive spill are not
// evidence for a second emitter. Inspect contrasting clauses separately.
func replicationMouthOutlet(origin string) bool {
	for _, clause := range replicationReviewClauses.Split(origin, -1) {
		if replicationReviewMouth.MatchString(clause) && !replicationReviewDenial.MatchString(clause) {
			return true
		}
	}
	return false
}

func replicationEmitterEvidence(text string) (bool, string) {
	proven := false
	for _, clause := range replicationReviewClauses.Split(text, -1) {
		if replicationReviewDenial.MatchString(clause) {
			continue
		}
		if replicationReviewOffset.MatchString(clause) {
			return false, "嘴部或出光口错位"
		}
		if replicationReviewWrongEmission.MatchString(clause) {
			return false, "光束出光点偏离嘴部"
		}
		if replicationReviewPassive.MatchString(clause) {
			continue
		}
		if replicationReviewMouth.MatchString(clause) && replicationReviewEmission.MatchString(clause) {
			proven = true
		}
	}
	return proven, ""
}

// Numbering follows the actual review sheets, not the shot's nominal time.
func replicationProjectionCells(s replicationFunctionSample) []int {
	if s.Beam {
		return s.AxisCells
	}
	origin := s.origin
	if origin == "" {
		origin, _, _ = strings.Cut(s.Expect, "→")
	}
	if !strings.HasPrefix(s.Expect, "投影成像") || !replicationMouthOutlet(origin) {
		return nil
	}
	if len(s.Cells) <= 3 {
		return s.Cells
	}
	return []int{s.Cells[0], s.Cells[len(s.Cells)/2], s.Cells[len(s.Cells)-1]}
}

// A switch-on cut can start with several seconds of an unlit product. Only
// require a beam after the trigger, using the same source clock as the cuts.
func replicationSampleFunction(f replicationFunction, c replicationCut, w replicationReviewWindow, span, duration int64) (replicationFunctionSample, bool) {
	s := replicationFunctionSample{Expect: f.direction(), origin: f.Origin}
	if f.Kind == "light" && !c.AlreadyLit && replicationMouthOutlet(f.Origin) {
		s.Beam = c.Beam
		// Older saved analyses may lack a source effect. A known pre-trigger
		// slice never inherits the later beam just because the plan mentions it.
		if c.RequiredKind == "" {
			for _, clause := range strings.FieldsFunc(f.Result, func(r rune) bool { return strings.ContainsRune("，。；,;", r) }) {
				if strings.Contains(clause, "光束") && !replicationNoBeam.MatchString(clause) {
					s.Beam = true
					break
				}
			}
		}
		if s.Beam {
			s.Front, s.TriggerMs = c.SourceView == "正面", c.TriggerMs
			s.Press = c.Press && !c.AlreadyLit && (c.TriggerMs == 0 || c.TriggerMs >= max(c.Start, w.Start*span/duration) && c.TriggerMs < min(c.End, w.End*span/duration))
		}
	}
	for j := 0; j < w.Count*9; j++ {
		at := int64(replicationPairSample(w, j)*1000+0.5) * span / duration
		if at >= c.Start && at < c.End && at >= s.TriggerMs {
			s.Cells = append(s.Cells, j+1)
		}
	}
	if len(s.Cells) == 0 {
		// A window entirely before activation has nothing to certify. If the
		// active interval ends between samples, it must remain unverified.
		return s, s.Beam && c.End > w.Start*span/duration && c.End <= w.End*span/duration && s.TriggerMs < c.End
	}
	if s.Beam && s.TriggerMs > 0 {
		// Avoid switch transients and the transition to the next cut.
		s.AxisCells = []int{s.Cells[len(s.Cells)/2]}
	} else {
		s.AxisCells = replicationProjectionCells(s)
	}
	return s, true
}

func replicationFunctionSamples(a *VideoReplicationAnalysis, b *VideoReplicationStoryboard, w replicationReviewWindow, span, duration int64) []replicationFunctionSample {
	if a == nil || a.Structure == nil || len(a.Videos) == 0 || b == nil || span <= 0 || duration <= 0 {
		return nil
	}
	var expected []replicationFunctionSample
	for i, s := range a.Structure.Segments {
		if i >= len(b.Shots) || len(s.Functions) == 0 {
			continue
		}
		sh := b.Shots[i]
		cuts := replicationCuts(a.Videos[0], sh.SourceStartMs, sh.SourceEndMs)
		for _, f := range s.Functions {
			if f.Cut < 1 || f.Cut > len(cuts) || f.Exception != "" {
				continue
			}
			if candidate, include := replicationSampleFunction(f, cuts[f.Cut-1], w, span, duration); include {
				expected = append(expected, candidate)
			}
		}
	}
	return expected
}

func replicationFunctionReviewPrompt(samples []replicationFunctionSample) string {
	if len(samples) == 0 {
		return ""
	}
	data, _ := json.Marshal(samples)
	prompt := "\n逐项核对以下商品演示：" + string(data) + "。cells 为本批所有成片格从1开始连续编号，先比原片同格，再看成片前后格。JSON 顶层在 targets 旁另给 functions 数组，每项按以上顺序返回 {\"cell\":所在组给出的一个代表格编号,\"status\":\"ok/缺失/方向错误/主题不符/不确定 选一\",\"evidence\":\"该格可见的出口朝向、作用区域和画面内容\"}。每项检查所有所列格，优先报告有问题的格。原片有投影时只亮灯、地板空白均为缺失，不能看见新品就判通过。看不清填不确定。"
	hasAxis, hasBeam := false, false
	for _, s := range samples {
		hasAxis = hasAxis || len(s.AxisCells) > 0
		hasBeam = hasBeam || s.Beam
	}
	if hasAxis || hasBeam {
		prompt += `
有 axisCells 的功能必须另带 axis 数组，每个指定格各一条，格式 {"cell":格号,"source":"原片投射方向","body":"成片机身朝向","origin":"成片实际出光部位","landing":"成片光束或落点相对机身方向","evidence":"该格口鼻位置、光束起点与受光面具体关系，40字内"}。
source、body、landing 分别观察，按镜头坐标选 远离镜头/朝向镜头/左/右/左远/右远/左近/右近/不确定。body 根据头尾及嘴鼻相对机身判断，不能根据投影反推。origin 选 口部/胸口/腹部/身体/鬃毛/头顶/角/侧面/背部/其他/无光/不确定。沿受光区反追实际光束起点，口鼻被遮挡且无法确认时填不确定。即使主题正确，侧身朝左却投向远处、从背部、鬃毛或头顶出光、嘴部移位或方向偏离原片均为方向错误。禁止复述预期充当证据。
仅对指定口部出光的组，逐格核实光束最窄起点紧贴口鼻正前方，按侧背面遮挡和头身转动判断。光从胸口、腹部或底座射出、出现第二束或出口漂移均报方向错误。胸口只有反光、受光或光晕不能判为出光。证据分句写明光束来源和反光部位，不能用亮度猜出口。`
	}
	if hasBeam {
		prompt += `
beam=true 是点亮阶段。press=true 时结合前后格核对按键动作与出光顺序，不要求持续发光镜头重复按键。触发前未亮属正常，成片提前出光、漏掉原片可见的按键动作或只有灯珠亮而缺少原片光束均报偏差。triggerMs 为原片触发毫秒，给出时 cells 已限在触发后。没有 axisCells 时从原片确有光束的格中选代表格，axis 仅写该代表格一条。不要求投影成像，landing 按光束射出方向判断。front=true 须核实正面机身和光束是否都朝向镜头。evidence 明确描述嘴部与光束的可见关系。无可核实格填不确定，cells 为空时 cell 填0。`
	}
	return prompt
}

func replicationAxisDirection(v string) bool {
	switch v {
	case "远离镜头", "朝向镜头", "左", "右", "左远", "右远", "左近", "右近":
		return true
	}
	return false
}

func replicationConfirmedCell(r *replicationTargetReport, w replicationReviewWindow, c int) bool {
	return c >= 1 && c <= w.Count*9 && len(r.Sheets) == w.Count && len(r.Sheets[(c-1)/9]) == 9 && r.Sheets[(c-1)/9][(c-1)%9] == '1'
}

// Never use an overall "ok" to fill gaps or override contradictory geometry.
func checkReplicationAxis(r *replicationTargetReport, w replicationReviewWindow, sample replicationFunctionSample, obs replicationFunctionFinding) {
	cells := replicationProjectionCells(sample)
	label := "投影"
	if sample.Beam {
		label = "光束"
		if !replicationPhysicalEvidence(strings.TrimSpace(obs.Evidence), true) {
			r.Compared = false
		}
		if len(cells) == 0 {
			// With no reliable trigger timestamp use the source-lit cell the
			// reviewer selected, never the first frame by default.
			cells = []int{obs.Cell}
		}
	}
	if len(cells) == 0 {
		return
	}
	if _, conflict := replicationEmitterEvidence(obs.Evidence); conflict != "" {
		at := replicationPairSample(w, obs.Cell-1)
		r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: conflict + "，" + videoReplicationClipRunes(obs.Evidence, 64)})
	} else if replicationReviewDisputed.MatchString(obs.Evidence) {
		r.Compared = false
	}
	required := make(map[int]bool, len(cells))
	for _, c := range cells {
		required[c] = true
	}
	for _, o := range obs.Axis {
		if !required[o.Cell] {
			r.Compared = false
			continue
		}
		delete(required, o.Cell)
		ev := strings.TrimSpace(o.Evidence)
		if !replicationConfirmedCell(r, w, o.Cell) || ev == "" || ev == "无" || strings.Contains(ev, "不确定") || strings.Contains(ev, "看不清") || strings.Contains(ev, "无法确认") {
			r.Compared = false
		}
		problem := ""
		switch o.Origin {
		case "口部":
			proven, conflict := replicationEmitterEvidence(ev)
			if conflict != "" {
				problem = conflict
			} else if !proven || !replicationPhysicalEvidence(ev, true) || replicationReviewDisputed.MatchString(ev) {
				r.Compared = false
			}
		case "胸口", "胸部", "胸前", "腹部", "身体", "机身", "躯干", "底座", "下巴", "颈部", "鬃毛", "头顶", "角", "侧面", "背部", "其他":
			problem = label + "未从嘴部发出，出光点为" + o.Origin
		case "无光":
			problem = label + "缺失"
		default:
			r.Compared = false
		}
		if !replicationAxisDirection(o.Source) || !replicationAxisDirection(o.Body) || !replicationAxisDirection(o.Landing) {
			r.Compared = false
		} else if problem == "" && (o.Body != o.Landing || o.Source != o.Body) {
			problem = label + "方向错误，原片投向" + o.Source + "，成片机身朝向" + o.Body + "，落点在" + o.Landing
		} else if problem == "" && sample.Front && o.Body != "朝向镜头" {
			problem = "正面光束方向错误，成片机身朝向" + o.Body
		}
		if problem != "" {
			at := replicationPairSample(w, o.Cell-1)
			r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: problem + "，" + ev})
		}
	}
	if len(required) > 0 {
		r.Compared = false
	}
}

func checkReplicationFunctionFindings(r *replicationTargetReport, w replicationReviewWindow, expected []replicationFunctionSample, findings []replicationFunctionFinding) {
	if r.Target != VideoReplicationTypeProduct || len(expected) == 0 {
		return
	}
	if len(findings) != len(expected) {
		r.Compared = false
	}
	for i, obs := range findings {
		if i >= len(expected) {
			break
		}
		aligned := false
		for _, c := range expected[i].Cells {
			if obs.Cell == c {
				aligned = true
				break
			}
		}
		if !aligned || strings.TrimSpace(obs.Evidence) == "" {
			r.Compared = false
			continue
		}
		switch obs.Status {
		case "ok":
			checkReplicationAxis(r, w, expected[i], obs)
			if !replicationConfirmedCell(r, w, obs.Cell) {
				r.Compared = false
			}
		case "缺失", "方向错误", "主题不符":
			at := replicationPairSample(w, obs.Cell-1)
			r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: "功能演示" + obs.Status + "：" + obs.Evidence})
		default:
			r.Compared = false
		}
	}
}
