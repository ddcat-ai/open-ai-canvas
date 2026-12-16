package app

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

// The generic parser may alias an unknown list to a missing list.
// Quality evidence must come from the exact field for that check.
type replicationReviewResponse struct {
	Targets   []replicationSkillReview     `json:"targets"`
	Functions []replicationFunctionFinding `json:"functions"`
	Physical  []replicationPhysicalFinding `json:"physical"`
}

func (r *replicationReviewResponse) UnmarshalJSON(b []byte) error {
	type wire replicationReviewResponse
	var value wire
	if err := json.Unmarshal(b, &value); err != nil {
		return err
	}
	*r = replicationReviewResponse(value)
	return nil
}

// One row per visible product cut in the current batch. Numbering is tied to
// the actual paired frames, including for clips stretched after editing.
type replicationPhysicalSample struct {
	Cells     []int  `json:"cells"`
	Expect    string `json:"expect"`
	Output    bool   `json:"output"`
	Source    string `json:"source,omitempty"`
	View      string `json:"view,omitempty"`
	Focus     string `json:"focus,omitempty"`
	BodyCells []int  `json:"bodyCells,omitempty"`
}

type replicationPhysicalFinding struct {
	Cell   int                      `json:"cell"`
	Checks []string                 `json:"checks"`
	Source string                   `json:"source"`
	View   string                   `json:"view"`
	Turn   []replicationTurnFrame   `json:"turn,omitempty"`
	Bodies []replicationBodyFinding `json:"bodies,omitempty"`
}

type replicationTurnFrame struct {
	Cell   int    `json:"cell"`
	Source string `json:"source"`
	View   string `json:"view"`
}

func (s replicationPhysicalSample) turning() bool {
	return s.Source == "转动" && s.View == "转动"
}

func replicationPhysicalSamples(targets []string, a *VideoReplicationAnalysis, b *VideoReplicationStoryboard, w replicationReviewWindow, span, duration int64) []replicationPhysicalSample {
	if !containsString(targets, VideoReplicationTypeProduct) || a == nil || a.Structure == nil || len(a.Videos) == 0 || b == nil || span <= 0 || duration <= 0 {
		return nil
	}
	var samples []replicationPhysicalSample
	for i, seg := range a.Structure.Segments {
		if i >= len(b.Shots) {
			break
		}
		sh := b.Shots[i]
		cuts := replicationCuts(a.Videos[0], sh.SourceStartMs, sh.SourceEndMs)
		for _, p := range seg.Placements {
			if p.Target != VideoReplicationTypeProduct || p.State != "visible" || p.Cut < 1 || p.Cut > len(cuts) {
				continue
			}
			c := cuts[p.Cut-1]
			s := replicationPhysicalSample{Output: c.RequiredKind != ""}
			for k := 0; k < w.Count*9; k++ {
				t := int64(replicationPairSample(w, k)*1000+0.5) * span / duration
				if c.Start <= t && t < c.End {
					s.Cells = append(s.Cells, k+1)
				}
			}
			if len(s.Cells) == 0 {
				continue
			} // checkReplicationCutCoverage rejects unsampled cuts.
			for _, f := range seg.Functions {
				if f.Cut == p.Cut {
					s.Output = f.Exception == ""
					break
				}
			}
			// An older saved storyboard may have placement records without plans.
			s.Expect = videoReplicationClipRunes(p.At+"，"+p.Result, 90)
			for _, plan := range seg.Physical {
				if plan.Cut != p.Cut {
					continue
				}
				s.Source, s.View = replicationView(plan.SourceView), replicationView(plan.View)
				parts := []string{plan.Support, plan.Parts, plan.Action, plan.Effect}
				for n, part := range parts {
					parts[n] = videoReplicationClipRunes(strings.TrimSpace(part), 36)
				}
				s.Expect = strings.Join(parts, "；")
				break
			}
			s.focusBodies(c, p)
			samples = append(samples, s)
		}
	}
	return samples
}

func replicationPhysicalReviewPrompt(samples []replicationPhysicalSample) string {
	if len(samples) == 0 {
		return ""
	}
	data, _ := json.Marshal(samples)
	var turn string
	for _, sample := range samples {
		if len(sample.BodyCells) > 0 {
			turn += replicationBodyPrompt
			break
		}
	}
	for _, sample := range samples {
		if sample.turning() {
			turn += `。仅预期 source、view 均为转动的组，另在该组 physical 项内给 turn 数组，按时间列出最早和最晚可辨实物朝向的两格，有中间转折或偏差也列出。每格格式 {"cell":组内格号,"source":"原片该格可见面","view":"成片同格可见面"}。两边独立观察，逐格写具体方向，不写转动。跨格应能看到朝向变化。主项 source、view 写代表格实际朝向。不要把正常转动中的单格朝向当成偏差。盒面印花、倒影不算实物。转向相反或一直未转填X，无法核实填?`
			break
		}
	}
	return "\n核对实物镜头 " + string(data) + turn + `。cells 为本批成片格从1连续编号，预期仅供对照。逐格比原片、成片及上传图。顶层另给 physical 数组，依次每组一项 {"cell":组内实际有实物的一格编号,"source":"原片实际可见面","view":"成片实际可见面","checks":["P具体观察",...]}。source 和 view 独立按本镜实际观察选 正面/背面/左侧/右侧/斜前/斜后/俯视/仰视/转动/局部/对称/多向/不确定，不照抄预期。异常优先选发生格，否则选实物清晰格，观察动作需结合组内前后格。每项严格六条，顺序为①方位与可见面②支撑承重或握持接触及遮挡③部件位置、形变和开合状态④人物互动与操作过程或静置状态⑤对照新品图的形态结构细节⑥功能发出部位及作用落点。按品类观察实际部位，多件逐件对照，任一件错误即偏差。每条以P符合、X偏差或?不确定开头，接3至16字画面证据，不写空泛结论。仅 output=false 且无功能演示时第六条可填 "-"。穿插、悬空、扭曲、反向、装错部件和出口错位均填X。包装印花与反射不能证明实物。`
}

// No extra call or extra sheets. Leave headroom for short observations in
// dense windows; ecommerceMultimodalJSON applies the model's output ceiling.
func replicationReviewTokens(base, targets int, samples []replicationPhysicalSample, functions []replicationFunctionSample) int {
	if len(samples) == 0 {
		return base
	}
	budget := targets*860 + len(samples)*138 + len(functions)*90
	for _, s := range samples {
		budget += len(s.BodyCells) * 54
		if s.turning() {
			budget += 110
		}
	}
	for _, f := range functions {
		budget += len(f.AxisCells) * 104
	}
	return max(base, min(12288, budget))
}

func replicationPhysicalEvidence(text string, pass bool) bool {
	if utf8.RuneCountInString(text) < 3 {
		return false
	}
	lower := strings.ToLower(text)
	switch lower {
	case "none", "null", "n/a", "正常的", "符合要求", "没有问题", "未发现异常", "与原片一致", "与素材一致", "具体观察", "画面证据":
		return false
	}
	for _, bad := range []string{"unknown", "unclear", "未知", "不确定", "不明确", "看不清", "无法确认", "无法判断", "不清楚", "未核实", "难以判断", "不适用", "?", "？"} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	if pass && (strings.Contains(text, "看不到") || strings.Contains(text, "不可见")) {
		return false
	}
	return true
}

// A sheet's '1' also includes flat prints and reflections (0/0C).
// Only a positive count of matched physical instances may certify this cut.
func replicationPhysicalCell(r *replicationTargetReport, groups []string, w replicationReviewWindow, cell int) bool {
	if !replicationConfirmedCell(r, w, cell) || (cell-1)/9 >= len(groups) {
		return false
	}
	row := strings.Fields(groups[(cell-1)/9])
	if len(row) != 9 || !strings.HasSuffix(row[(cell-1)%9], "P") {
		return false
	}
	code, _ := replicationPairVerdict(row[(cell-1)%9])
	return code == '1'
}

func replicationTurnFace(v string) string {
	switch v = replicationView(v); v {
	case "正面", "背面", "左侧", "右侧", "斜前", "斜后", "俯视", "仰视":
		return v
	}
	return ""
}

// "转动" describes a trajectory, not a possible pose in any one frame.
// Require independent paired views from distinct moments of that trajectory.
func checkReplicationTurn(r *replicationTargetReport, groups []string, w replicationReviewWindow, s replicationPhysicalSample, obs replicationPhysicalFinding) {
	previous, first, changed := 0, "", false
	report := func(cell int, source, view string) {
		at := replicationPairSample(w, cell-1)
		r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: "转动时商品朝向偏差，原片" + source + "，成片" + view})
	}
	src, dst := replicationTurnFace(obs.Source), replicationTurnFace(obs.View)
	if src == "" || dst == "" {
		if obs.Source != "转动" || obs.View != "转动" {
			r.Compared = false
		}
	} else if src != dst {
		report(obs.Cell, src, dst)
	}
	for _, frame := range obs.Turn {
		if frame.Cell <= previous || !slices.Contains(s.Cells, frame.Cell) || !replicationPhysicalCell(r, groups, w, frame.Cell) {
			r.Compared = false
			continue
		}
		previous = frame.Cell
		source, view := replicationTurnFace(frame.Source), replicationTurnFace(frame.View)
		if source == "" || view == "" {
			r.Compared = false
			continue
		}
		if frame.Cell == obs.Cell && src != "" && (src != source || dst != view) {
			r.Compared = false
		}
		if source != view && !(frame.Cell == obs.Cell && src == source && dst == view) {
			report(frame.Cell, source, view)
		}
		if first == "" {
			first = source
		} else if first != source {
			changed = true
		}
	}
	if !changed {
		r.Compared = false
	}
}

func checkReplicationPhysicalFindings(r *replicationTargetReport, pairs json.RawMessage, w replicationReviewWindow, samples []replicationPhysicalSample, findings []replicationPhysicalFinding) {
	if r.Target != VideoReplicationTypeProduct || len(samples) == 0 {
		return
	}
	var groups []string
	if len(samples) != len(findings) || json.Unmarshal(pairs, &groups) != nil || len(groups) != w.Count {
		r.Compared = false
	}
	labels := [...]string{"商品朝向", "支撑或握持", "部件状态", "操作与互动", "商品结构", "功能作用位置"}
	for i, obs := range findings {
		if i >= len(samples) {
			break
		}
		s := samples[i]
		checkReplicationBodies(r, groups, w, s, obs.Bodies)
		cell := obs.Cell - 1
		if cell < 0 || cell >= w.Count*9 || !slices.Contains(s.Cells, obs.Cell) {
			r.Compared = false
			continue
		}
		if !replicationPhysicalCell(r, groups, w, obs.Cell) {
			r.Compared = false
		}
		if len(obs.Checks) != len(labels) {
			r.Compared = false
		}
		if s.turning() {
			checkReplicationTurn(r, groups, w, s, obs)
		} else if s.Source != "" && s.View != "" {
			source, view := replicationView(obs.Source), replicationView(obs.View)
			if source == "" || view == "" || source != s.Source {
				r.Compared = false
			} else if view != s.View {
				at := replicationPairSample(w, cell)
				r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: "商品朝向偏差，原片" + source + "，预期" + s.View + "，成片" + view})
			}
		}
		for j, value := range obs.Checks {
			if j >= len(labels) {
				break
			}
			value = strings.TrimSpace(value)
			if j == 5 && !s.Output && value == "-" {
				continue
			}
			if len(value) < 2 || value[0] != 'P' && value[0] != 'X' {
				r.Compared = false
				continue
			}
			text := strings.TrimSpace(value[1:])
			if !replicationPhysicalEvidence(text, value[0] == 'P') {
				r.Compared = false
				continue
			}
			if value[0] == 'X' {
				at := replicationPairSample(w, cell)
				r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: labels[j] + "偏差，" + videoReplicationClipRunes(text, 64)})
			}
		}
	}
}
