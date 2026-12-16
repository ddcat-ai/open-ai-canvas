package app

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// One record per active source cut. The editor receives the new performance,
// never a description of the original artwork as a positive drawing instruction.
type replicationFunction struct {
	Cut         int    `json:"cut"`
	Kind        string `json:"kind"`
	Observed    string `json:"observed"`
	Axis        string `json:"axis"`
	Origin      string `json:"origin"`
	Area        string `json:"area"`
	Result      string `json:"result"`
	Interaction string `json:"interaction"`
	Exception   string `json:"exception,omitempty"`
}

const replicationFunctionRequest = `
商品功能核对：segments 每段另写 functions 数组，仅对有真实演示输出的 cut 各写一项，无演示填 []。核实 referenceShots 中每项 productEffect 及关键帧，区分仅亮灯的镜头和已经投出图案的镜头。仅包装、自然阴影、反光、手拿展示不产生新功能。
cuts 中 alreadyLit 表示开箱时已亮，不能在此提前按键。press 为原片按键动作，triggerMs 为原片触发时间。beam 为能看见出射光束，必须在 result 写出光束，光晕不能代替。按原片机位和上传图确认同一出口，不能把按钮当作出口。每一镜的 physical.action、placements.result 和 functions 相互核对，口部出光的正面镜头必须头身正对镜头，出口在嘴部正前方。
按原片出口至接收面中心方向确定机身。projectionView=away 表示从相机前景向远处投射，正前方出光的新品要给背面或后斜视角，口部可被遮挡。toward 为迎向相机，left/right 为向画面左/右。各镜单独确定，不沿用前镜或商品照角度。action、placements 不再写左右朝向，服从 functions。
cuts 中有 requiredKind 的每一镜必须恰好一项，kind 照抄该值。light 只见亮灯或光束，不得提前出现投影图案。projection 才有接收面上的图案，禁止改变接收面、光轴和方向。普通开箱展示不属于屏幕显示 display。每镜只写确定的一个出口，不能在口鼻、额头等位置之间任选。
{"cut":1,"kind":"projection/light/spray/display/motion 选主要一种","observed":"原片发生了什么，有何画面证据","axis":"从当前机位看新品整件朝向与俯仰","origin":"新品可见的作用部位与出口","area":"接收面、位置与覆盖范围","result":"重绘后的具体动态结果","interaction":"原触发时机、动作和人物互动","exception":""}。cut 用本段 cuts 对应编号。每项字段不超过40字。仅见输出时沿用画外来源，不强加实物。原片点亮、持续、熄灭按时序还原。
换同类造型时保留演示。静态新图没拍运行状态不代表功能缺失。以新品结构和原片出口到作用区的轴线推算整件朝向，不能照搬宣传图角度。保留作用区透视、遮挡和受光。按新品资料、人物及动作设计新主题，替换旧图案。投影画面包含原片同等范围和运动，不能只点灯或保留空地板。动物造型须连同身体一起转向，口鼻固定在面部正前方，侧背面按真实遮挡。未观察到的感应互动不得臆造。
只有用户要求取消、明确不同用途无法承接或属于未选物时在 exception 中给出具体依据，并在 result 写实际可行画面。placements.clear 只写旧外观和旧图案，不删除保留的功能和光效。placements.result 和 action 必须与 functions 一致。演示不能作为未经证实的参数、卖点写入口播。`

var replicationEffectLabels = map[string]string{"projection": "投影成像", "light": "点亮", "spray": "喷射", "display": "屏幕显示", "motion": "驱动运动"}

func replicationEffectType(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	// Accept only unambiguous aliases, never guess from a substring.
	switch v {
	case "lighting", "beam", "light_beam", "光束", "发光", "亮灯", "点亮":
		return "light"
	case "投影成像", "投影":
		return "projection"
	case "喷射", "喷雾":
		return "spray"
	case "屏幕显示":
		return "display"
	case "驱动运动":
		return "motion"
	}
	if replicationEffectLabels[v] == "" {
		return ""
	}
	return v
}

// Only use strong, non-negated visual cues for older source analyses with no
// productEffect. A product name such as "投影仪" is not evidence of a projected image.
var replicationProjectedImage = regexp.MustCompile(`投影(?:画面|图案|内容|动画|图像|影像|区)|投(?:射|出|映)[^，。；]{0,20}(?:图案|影像|动画|画面)|(?:地面|地板|墙面|天花板|扇形)[^，。；]{0,6}投影(?:[，。；、]|$)`)
var replicationProjectionGone = regexp.MustCompile(`(?:无|没有|不再|未见|取消|去掉|删除|移除|清除|清空|不做|省去)[^；，。]{0,6}(?:投影|投射|成像)|(?:投影|投射)[^；，。]{0,4}(?:消失|取消|去除)|(?:地面|地板)[^；，。]{0,3}(?:只映|仅有|一片空白)`)
var replicationLightGone = regexp.MustCompile(`(?:无|不再|没有|未见|取消|移除|清除)[^；，。]{0,4}(?:发光|光束|灯光|亮光|光效)`)

var replicationUnformedImage = regexp.MustCompile(`(?:投影(?:画面|图案|图像|影像|内容)?|成像|图案)(?:仍|尚|还|暂)?(?:未|没有|不可|不曾)(?:能|清晰|完全|明显|真正|可辨|可见|出现|形成|成形|成像|显现|显示|投出|辨认|成型)+`)
var replicationActiveBeam = regexp.MustCompile(`(?:镜头|前部|前端|出光口|灯珠|灯区|灯带|按钮|触角尖|触角球|面板|灯罩|指示灯)[^，。；]{0,10}(?:亮起|点亮|发光|发出强?白光|射出[^，。；]{0,4}光束)|(?:强白光|光束)(?:朝|射向|从|照向)`)
var replicationNoBeam = regexp.MustCompile(`(?:并未|尚未|未|没有|不|未见|无)[^，。；]{0,6}(?:发光|亮起|点亮|白光|光束)`)

func replicationSourceEffect(sh VideoReplicationSourceShot) string {
	kind := replicationEffectType(sh.ProductEffect)
	if kind != "" && kind != "projection" {
		return kind
	}
	// A noun can precede its negation ("投影图像尚未清晰成形"). Remove
	// just that observation so a later visible image in the same cut can win.
	display := replicationUnformedImage.ReplaceAllString(sh.ProductDisplay, " ")
	if kind == "projection" && display == sh.ProductDisplay {
		return kind
	}
	for _, loc := range replicationProjectedImage.FindAllStringIndex(display, -1) {
		if !replicationNegatedEffect.MatchString(display[:loc[0]]) && !replicationProjectionGone.MatchString(display[:loc[1]]) {
			return "projection"
		}
	}
	if !replicationHiddenProduct.MatchString(display) && !strings.Contains(display, "示意图") {
		for _, clause := range strings.FieldsFunc(display+"；"+sh.Action+"；"+sh.PersonAction, func(r rune) bool { return strings.ContainsRune("，。；,;", r) }) {
			if !replicationNoBeam.MatchString(clause) && !strings.Contains(clause, "示意图") && (replicationActiveBeam.MatchString(clause) || hasReplicationPress(clause) && strings.Contains(clause, "射出光束")) {
				return "light"
			}
		}
	}
	return ""
}

func replicationProjectionTheme(p VideoReplicationParameters, subject string) string {
	label := p.ProductName + subject
	if strings.Contains(label, "彩虹") && (strings.Contains(label, "小马") || strings.Contains(label, "独角兽")) {
		return "当且仅当原片演示投影成像且新品确为彩虹小马或彩虹独角兽时，无其他指定图案则画彩虹桥，小马沿桥面奔跑，图案留在原投影面，不能新增实体。"
	}
	return ""
}

func replicationFunctionConflict(kind, text string) bool {
	switch kind {
	case "projection":
		return replicationProjectionGone.MatchString(text)
	case "light":
		return replicationLightGone.MatchString(text)
	}
	return false
}

func validateReplicationFunctions(v VideoReplicationVideoAnalysis, segments []videoReplicationAutoSegment, result *VideoReplicationStructure, p VideoReplicationParameters, brief string, profiles ...map[string]any) error {
	var errs []string
	for i := range result.Segments {
		s := &result.Segments[i]
		if s.Index < 1 || s.Index > len(segments) {
			continue
		} // Segmentation is validated separately.
		seg := segments[s.Index-1]
		cuts := replicationCuts(v, seg.StartMs, seg.EndMs)
		addErr := func(c int, reason string) {
			errs = append(errs, fmt.Sprintf("第 %d 段第 %d 镜%s，请重新分析。尚未提交视频生成", s.Index, c, reason))
		}
		seen := map[int]bool{}
		for j := range s.Functions {
			f := &s.Functions[j]
			if f.Cut < 1 || f.Cut > len(cuts) {
				addErr(f.Cut, "超出原片镜头范围")
				continue
			}
			if seen[f.Cut] {
				addErr(f.Cut, "存在互相冲突的多条演示记录")
				continue
			}
			seen[f.Cut] = true
			c := cuts[f.Cut-1]
			kind := replicationEffectType(f.Kind)
			if kind == "" {
				addErr(f.Cut, "未识别出有效的功能演示类型")
				continue
			}
			f.Kind = kind
			if want := c.RequiredKind; want != "" && want != f.Kind {
				addErr(f.Cut, "原片为"+replicationEffectLabels[want]+"，规划写成了"+replicationEffectLabels[f.Kind])
				continue
			}
			badField := false
			for _, value := range []*string{&f.Observed, &f.Axis, &f.Origin, &f.Area, &f.Result, &f.Interaction, &f.Exception} {
				*value = strings.Join(strings.Fields(*value), " ")
				if strings.ContainsAny(*value, "@＠") || utf8.RuneCountInString(*value) > 100 {
					addErr(f.Cut, "的演示内容无效")
					badField = true
					break
				}
			}
			if badField {
				continue
			}
			if f.Observed == "" || f.Observed == "无" || f.Result == "" || f.Result == "无" {
				addErr(f.Cut, "缺少原片证据或新品演示结果")
				continue
			}
			if f.Exception != "" && f.Exception != "无" {
				if c.RequiredKind != "" && brief == "" && (replicationStillOmission.MatchString(f.Exception) || replicationStillOmission.MatchString(s.Match)) {
					addErr(f.Cut, "不能仅因新品图未展示运行状态而取消原片演示")
					continue
				}
				if strings.Contains(f.Exception, "看不清") || strings.Contains(f.Exception, "未展示") || strings.Contains(f.Exception, "无法确认") || strings.Contains(f.Exception, "静态图") || strings.Contains(f.Exception, "未见") || strings.Contains(f.Exception, "用户") && brief == "" {
					addErr(f.Cut, "缺乏取消演示的明确依据")
					continue
				}
				continue
			}
			f.Exception = ""
			if f.Axis == "" || f.Origin == "" || f.Area == "" || f.Interaction == "" || (f.Kind == "projection" && (f.Axis == "无" || f.Origin == "无" || f.Area == "无")) {
				addErr(f.Cut, "缺少朝向、作用部位、作用区或互动")
				continue
			}
			if f.Kind == "projection" && (len(profiles) == 0 || replicationArtwork(profiles[0]) == "") && replicationProjectionTheme(p, result.NewSubject+result.NewProduct) != "" && brief == "" && !strings.Contains(f.Result, "彩虹桥") {
				// Treat an explicit graphic from the user's uploaded material as higher priority.
				if !strings.Contains(f.Result, "按包装") && !strings.Contains(f.Result, "按用户") && !strings.Contains(f.Result, "按素材") {
					f.Result = "彩虹小马沿彩虹桥奔跑，动画贴合原投影面"
				}
			}
			if replicationFunctionConflict(f.Kind, f.Result) {
				addErr(f.Cut, "的演示结果自相矛盾")
				continue
			}
			if f.Kind == "light" && c.RequiredKind == "light" && replicationSourceEffect(VideoReplicationSourceShot{ProductDisplay: f.Result}) == "projection" {
				addErr(f.Cut, "仅亮灯，不能提前出现投影图案")
				continue
			}
			if reason := c.performanceConflict(*s, *f); reason != "" {
				addErr(f.Cut, reason)
				continue
			}
			for _, r := range s.Placements {
				if r.Cut == f.Cut && r.Target == VideoReplicationTypeProduct && replicationFunctionConflict(f.Kind, r.Result) {
					addErr(f.Cut, "的商品定位结果误删功能演示")
					break
				}
			}
		}
		for _, c := range cuts {
			if k := c.RequiredKind; k != "" && !seen[c.Cut] {
				addErr(c.Cut, "缺少原片"+replicationEffectLabels[k]+"的对应演示")
			}
		}
	}
	if len(errs) > 0 {
		return BadAuthRequest(strings.Join(errs, "；"))
	}
	return nil
}

func replicationFunctionPlanConflict(a *VideoReplicationAnalysis, board *VideoReplicationStoryboard) error {
	if a == nil || a.Structure == nil {
		return nil
	}
	for i, s := range a.Structure.Segments {
		if i >= len(board.Shots) {
			break
		}
		sh := board.Shots[i]
		for _, f := range s.Functions {
			if f.Exception != "" {
				continue
			}
			if strings.Contains(f.Origin, "嘴部正前方中央") && replicationBadEmitter.MatchString(sh.Prompt+"；"+replicationTargetAction(sh.Adaptation)) {
				return BadAuthRequest(fmt.Sprintf("第 %d 段口部出光与动作方案的出光位置不符，请重新分析。尚未提交视频生成", i+1))
			}
			if replicationFunctionConflict(f.Kind, sh.Prompt) && !strings.Contains(sh.Prompt, f.Result) {
				return BadAuthRequest(fmt.Sprintf("第 %d 段导演方案误删了%s演示，请重新分析。尚未提交视频生成", i+1, replicationEffectLabels[f.Kind]))
			}
		}
	}
	return nil
}

func (f replicationFunction) direction() string {
	if f.Exception != "" {
		return "按实际用途调整：" + f.Result
	}
	return replicationEffectLabels[f.Kind] + "：" + f.Axis + "，" + f.Origin + "→" + f.Area + "；" + f.Result + "；" + f.Interaction
}

// Reconstruct timing from the selected video, never from generated prose.
// Native submission spans the whole board. Segmented submission starts at zero.
func replicationFunctionTimeline(a *VideoReplicationAnalysis, board *VideoReplicationStoryboard, t videoReplicationTarget) (string, error) {
	if a == nil || len(a.Videos) == 0 || a.Structure == nil {
		return "", nil
	}
	var lines []string
	projection := false
	for i, seg := range a.Structure.Segments {
		if t.shotID != videoReplicationNativeShotID && i != t.index {
			continue
		}
		if i >= len(board.Shots) {
			return "", BadAuthRequest("功能演示与分段不符，请重新分析")
		}
		sh := board.Shots[i]
		cuts := replicationCuts(a.Videos[0], sh.SourceStartMs, sh.SourceEndMs)
		// Saved pre-function plans can still be reached through direct retries.
		// Never replay a known deletion when a source demonstration was detected.
		for _, cut := range cuts {
			if kind := cut.RequiredKind; kind != "" {
				found := false
				for _, f := range seg.Functions {
					if f.Cut == cut.Cut && f.Kind == kind {
						found = true
						break
					}
				}
				if !found {
					return "", BadAuthRequest("旧方案缺少原片" + replicationEffectLabels[kind] + "的对应演示，请重新分析后生成")
				}
			}
		}
		offset := sh.SourceStartMs
		if t.shotID == videoReplicationNativeShotID {
			offset = 0
		}
		for _, f := range seg.Functions {
			if f.Cut < 1 || f.Cut > len(cuts) {
				return "", BadAuthRequest("功能演示与原片切点不符，请重新分析")
			}
			c := cuts[f.Cut-1]
			if f.Exception == "" && replicationFunctionConflict(f.Kind, replicationTargetAction(sh.Adaptation)) {
				return "", BadAuthRequest("动作方案与原片演示冲突，请重新分析后生成")
			}
			projection = projection || (f.Kind == "projection" && f.Exception == "")
			timing := ""
			if c.TriggerMs > 0 && f.Exception == "" {
				timing = fmt.Sprintf("（约%.3f秒触发，之前保持原片状态）", float64(c.TriggerMs-offset)/1000)
			}
			lines = append(lines, fmt.Sprintf("%.3f–%.3f秒 %s%s。", float64(c.Start-offset)/1000, float64(c.End-offset)/1000, f.direction(), timing))
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	if projection {
		if strings.Contains(strings.Join(lines, ""), "嘴部正前方中央") {
			lines = append(lines, "口部投影：机尾、头部、嘴口中心、图案中心须在同一纵轴上。嘴口随整件转动，背面机位保持遮挡。头顶、额角、鬃毛、背部和身体侧面均不发射光束。")
		}
		lines = append(lines, "投影必须成像：整件朝向原受光区，出口与光轴、落点共线，保持原透视、范围、时长及人物遮挡受光。若口鼻处有出光口，口鼻固定于面部正前方，背向镜头时不可见，不得侧移或向镜头偏转。图案留在受光面，不能只亮灯、只留反光或增加实体。")
	}
	return "功能演示（按原时序）：\n" + strings.Join(lines, "\n"), nil
}
