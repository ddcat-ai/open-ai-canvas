package app

import (
	"regexp"
	"slices"
	"strings"
)

// Identify the actual object separately from its packaging and the artwork
// it emits. Reuse the paired sheets, without another provider request.
type replicationBodyFinding struct {
	Cell     int    `json:"cell"`
	State    string `json:"state"`
	Evidence string `json:"evidence"`
}

const replicationBodyPrompt = `。有 bodyCells 的组必须在对应 physical 项内增加 bodies 数组，逐个指定格返回 {"cell":格号,"state":"N/R/C/E/O/X/? 选一","evidence":"位置及真实机身的朝向、轮廓或独有部件，20字内"}。focus 仅提示检查区域，先查原片同格的实物位置，再看成片该处与周边，不能照抄预期。N=每件实物均是新品且位置正确，必须给可辨认的立体特征，与 pairs 的 P 一致。R=仍是原商品或混有旧部件，哪怕局部或只剩小前景也报告，pairs 同步写 R 或 A。仅盒面图案等载体已换写 C，对应 0/0C。双方均无目标写 E，对应 0/0E。即使出口亮起，机身偏向侧面或出光方向错也写 O。明确漏换、误换或增加实体写 X。无法辨认写 ?。不可用投影、亮灯、包装图片或上一格新品证明本格机身已换。每格先辨实物，再判断功能及朝向。
逐格追踪前景底边和角落到末帧。即使背景投影正确，旧外壳回变或新旧机身叠在一起仍写 R。对照新品上传图，在相同可见面下比较长宽高和部件间距，扣除透视缩短与遮挡，明显压扁、拉长或比例失真写 X，写出实际变形部位。反光不算出光点。`

var replicationBodySurfaceOnly = regexp.MustCompile(`(?:仅|只)(?:有|见|展示|可见)?(?:印刷|包装|投影|图案|反射|倒影|光束|灯光)|(?:包装|盒面|盒上|彩盒)(?:上|的)?(?:印刷|印着|印有|印花|图案)|(?:地板|墙面|地面)(?:上|的)?(?:投影|图案)`)

var (
	replicationResidualShell = regexp.MustCompile(`(?:仍|还|又|残留|保留|可见|混有|回变|变回|露出|出现|带有|叠有|剩下|底边|角落|前景).{0,8}(?:旧外壳|旧壳|旧机身|旧商品|旧实物|旧部件|旧玩具|原商品|原机身|原外壳|原玩具)|(?:旧外壳|旧壳|旧机身|旧商品|旧实物|旧部件|旧玩具|原商品|原机身|原外壳|原玩具).{0,6}(?:残留|仍在|露出|出现|回变|重现|可见|还在)|新旧.{0,4}(?:并存|同框|混合|叠在一起)`)
	replicationDistortedBody = regexp.MustCompile(`压扁|压瘪|横向拉伸|纵向压缩|比例(?:明显)?(?:失真|失调|异常)|(?:身体|机身|轮廓|产品|商品|躯干|瓶身|头部|实物)(?:被|明显|整体|横向|纵向){0,3}(?:拉长|变扁|变宽|变形|拉伸)`)
)

// A positive state cannot erase an explicit defect in the same observation.
// Keep the actual frame and evidence for the internal review.
func replicationBodyConflict(text string) string {
	for _, clause := range replicationReviewClauses.Split(text, -1) {
		if replicationReviewDenial.MatchString(clause) || strings.Contains(clause, "已移除") || strings.Contains(clause, "已清除") || strings.Contains(clause, "已替换") {
			continue
		}
		switch {
		case replicationResidualShell.MatchString(clause):
			return "旧实物残留"
		case replicationDistortedBody.MatchString(clause):
			return "实物比例偏差"
		}
	}
	return ""
}

func (s *replicationPhysicalSample) focusBodies(c replicationCut, p replicationPlacement) {
	if len(s.Cells) == 0 {
		return
	}
	switch {
	case strings.Contains(c.display, "开箱") || strings.Contains(c.display, "开盒") || strings.Contains(c.display+p.At, "内托") || strings.Contains(c.display+p.At, "盒内") || strings.Contains(c.display+p.At, "内衬") || strings.Contains(c.display, "取出"):
		s.Focus = "开箱时盒内及手中"
	case c.RequiredKind == "projection" || strings.Contains(c.display+p.At, "前景") || strings.Contains(c.display+p.At, "底边") || strings.Contains(c.display+p.At, "片尾"):
		s.Focus = "前景及边缘小实物"
	case c.Beam:
		s.Focus = "出光机身"
	default:
		return
	}
	// Include the frame just after the opening transition. The first frame
	// alone may still show a closed lid or an occluding hand.
	n := len(s.Cells)
	for _, i := range []int{0, min(1, n-1), n / 2, max(n-3, n/2), n - 1} {
		if !slices.Contains(s.BodyCells, s.Cells[i]) {
			s.BodyCells = append(s.BodyCells, s.Cells[i])
		}
	}
}

func checkReplicationBodies(r *replicationTargetReport, groups []string, w replicationReviewWindow, s replicationPhysicalSample, findings []replicationBodyFinding) {
	if len(s.BodyCells) == 0 {
		return
	}
	required := map[int]bool{}
	for _, c := range s.BodyCells {
		required[c] = true
	}
	matched := false
	for _, o := range findings {
		if !required[o.Cell] || o.Cell < 1 || o.Cell > w.Count*9 {
			r.Compared = false
			continue
		}
		delete(required, o.Cell)
		ev := strings.TrimSpace(o.Evidence)
		if label := replicationBodyConflict(ev); label != "" && (o.State == "N" || o.State == "C" || o.State == "E") {
			at := replicationPairSample(w, o.Cell-1)
			r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: s.Focus + label + "，" + videoReplicationClipRunes(ev, 60)})
			continue
		}
		if !replicationPhysicalEvidence(ev, o.State == "N") {
			r.Compared = false
			continue
		}
		switch o.State {
		case "N":
			if !replicationPhysicalCell(r, groups, w, o.Cell) || replicationBodySurfaceOnly.MatchString(ev) {
				r.Compared = false
				continue
			}
			matched = true
		case "E", "C":
			idx := (o.Cell - 1) / 9
			if idx >= len(groups) {
				r.Compared = false
				continue
			}
			row := strings.Fields(groups[idx])
			if len(row) != 9 || row[(o.Cell-1)%9] != "0/0"+o.State {
				r.Compared = false
			}
		case "R", "X", "O":
			at := replicationPairSample(w, o.Cell-1)
			label := "实物替换偏差"
			if o.State == "R" {
				label = "旧实物残留"
			} else if o.State == "O" {
				label = "朝向或出光方向偏差"
			}
			r.Issues = append(r.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: s.Focus + label + "，" + videoReplicationClipRunes(ev, 60)})
		default:
			r.Compared = false
		}
	}
	if len(required) > 0 || !matched {
		r.Compared = false
	}
}
