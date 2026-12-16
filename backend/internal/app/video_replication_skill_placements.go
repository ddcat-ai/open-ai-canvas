package app

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// A cut is always derived from the media timeline. The model supplies the
// visible objects and contact points, never the interval or the number of jobs.
type replicationPlacement struct {
	Cut    int    `json:"cut"`
	Target string `json:"target"`
	State  string `json:"state"`
	Count  *int   `json:"count"`
	At     string `json:"at"`
	Clear  string `json:"clear"`
	Result string `json:"result"`
}

type replicationCut struct {
	Cut          int    `json:"cut"`
	Start        int64  `json:"startMs"`
	End          int64  `json:"endMs"`
	RequiredKind string `json:"requiredKind,omitempty"`
	View         string `json:"projectionView,omitempty"`
	SourceView   string `json:"sourceView,omitempty"`
	Beam         bool   `json:"beam,omitempty"`
	Press        bool   `json:"press,omitempty"`
	AlreadyLit   bool   `json:"alreadyLit,omitempty"`
	TriggerMs    int64  `json:"triggerMs,omitempty"`
	display      string
}

func replicationCuts(video VideoReplicationVideoAnalysis, start, end int64) []replicationCut {
	var cuts []replicationCut
	for _, sh := range video.Shots {
		a, b := max(start, sh.StartMs), min(end, sh.EndMs)
		if a < b {
			c := replicationCut{Cut: len(cuts) + 1, Start: a, End: b, RequiredKind: replicationSourceEffect(sh), View: replicationProjectionView(sh), SourceView: replicationView(sh.SourceView), display: sh.ProductDisplay}
			if replicationProjectorDepth(sh, c) {
				c.SourceView = "背面"
			}
			c.observeLight(sh)
			cuts = append(cuts, c)
		}
	}
	if len(cuts) == 0 && end > start {
		cuts = append(cuts, replicationCut{Cut: 1, Start: start, End: end})
	}
	return cuts
}

func replicationPlacementRequest(videoType string) string {
	return fmt.Sprintf(`
每个 segments 项额外返回 placements 数组。对该段 cuts 中每一个 cut，按以下 target 代码分别写一条（不可漏项或重复） %s。
实物数量规则：surface 必须 count=0（举起一个印有商品图的彩盒，实物未露出，仍为0，保留盒面替换位置和结果），absent 必须 count=0。开盒后露出实物用 visible 且 count>=1，若同镜先举盒再开箱，按实物同时露出的峰值计数。
元素格式 {"cut":1,"target":"%s","state":"visible","count":1,"at":"空间位置及接触处","clear":"需要移除的旧痕迹及影响范围","result":"原位替换后的可见状态及结束动作"}。
cut 用本段 cuts 的编号，不跨段累计。state 取 visible（实物或主体露出）、surface（仅有对应包装、图案、镜中映像等）、absent（全镜不见）、unknown（无法确认）。count 写该镜中同时可见的指定实体最大数，不算包装印花或倒影，背景出现按1。只计指定对象，局部遮挡仍算，整镜未露出填0。at、clear、result 各不超过40字，没有写无。多件写清各自方位，出入画和被遮挡时不要把峰值当成恒定数量。不得把新品图数当成目标数。只根据关键帧与原片记录填写，不抄示例。`, strings.Join(videoReplicationTargets(videoType), ", "), videoReplicationTargets(videoType)[0])
}

func replicationPlacementError(segment, cut int, target string) error {
	return BadAuthRequest(fmt.Sprintf("第 %d 段第 %d 镜未能确认%s的位置和数量，请重新分析。尚未提交视频生成", segment, cut, videoReplicationTargetLabel(target)))
}

// A box print can be counted as one object by the second pass. Only reconcile
// that count when the original shot independently excludes a physical product.
var replicationHiddenProduct = regexp.MustCompile(`(?:实物|商品本体|产品本体)[^，。；]{0,14}(?:不可见|未露出|未出现|未展示|未入画)|(?:未见|不见|看不到|无|未露出|未展示)(?:商品|产品)?(?:实物|本体)|仅(?:见|有|展示)?(?:包装平面图案|包装印刷|盒面印花)`)
var replicationPackageArt = regexp.MustCompile(`包装|盒面|盒身|彩盒|印刷|印花|袋面`)
var replicationUnboxing = regexp.MustCompile(`开箱|开盒|打开|掀开|取出|露出实物|实物露出|实物可见|实物现身|实物展示`)

func (c replicationCut) packagePrintOnly(r replicationPlacement) bool {
	return r.Target == VideoReplicationTypeProduct && r.State == "surface" && r.Count != nil && *r.Count == 1 &&
		c.RequiredKind == "" && replicationHiddenProduct.MatchString(c.display) && replicationPackageArt.MatchString(c.display) &&
		replicationPackageArt.MatchString(r.At+r.Clear+r.Result) && !replicationUnboxing.MatchString(c.display+r.At+r.Result)
}

func replicationOrderedPlacements(index int, cuts []replicationCut, targets []string, rows []replicationPlacement) ([]replicationPlacement, error) {
	type key struct {
		cut    int
		target string
	}
	byKey := map[key]replicationPlacement{}
	for _, r := range rows {
		k := key{r.Cut, r.Target}
		if _, exists := byKey[k]; exists || r.Cut < 1 || r.Cut > len(cuts) || !containsString(targets, r.Target) {
			return nil, BadAuthRequest(fmt.Sprintf("第 %d 段镜头定位重复或超出替换范围，请重新分析。尚未提交视频生成", index))
		}
		for _, v := range []*string{&r.At, &r.Clear, &r.Result} {
			*v = strings.Join(strings.Fields(*v), " ")
			if utf8.RuneCountInString(*v) > 100 || strings.ContainsAny(*v, "@＠") {
				return nil, replicationPlacementError(index, r.Cut, r.Target)
			}
		}
		byKey[k] = r
	}
	var out []replicationPlacement
	for _, c := range cuts {
		for _, t := range targets {
			r, ok := byKey[key{c.Cut, t}]
			if c.packagePrintOnly(r) {
				r.Count = new(int)
			}
			if !ok || r.Count == nil || *r.Count < 0 || *r.Count > 9999 ||
				(r.State != "visible" && r.State != "surface" && r.State != "absent") ||
				(r.State == "visible") != (*r.Count > 0) ||
				(r.State != "absent" && (r.At == "" || r.At == "无" || r.Result == "" || r.Result == "无" || strings.Contains(r.At+r.Result, "无法确认"))) {
				return nil, replicationPlacementError(index, c.Cut, t)
			}
			out = append(out, r)
		}
	}
	return out, nil
}

func validateReplicationPlacements(videoType string, v VideoReplicationVideoAnalysis, segments []videoReplicationAutoSegment, structure *VideoReplicationStructure) error {
	targets := videoReplicationTargets(videoType)
	seen := map[string]bool{}
	covered := map[int]bool{}
	for i := range structure.Segments {
		item := &structure.Segments[i]
		if item.Index < 1 || item.Index > len(segments) || covered[item.Index] {
			return BadAuthRequest("替换镜头与原片分段不符，请重新分析。尚未提交视频生成")
		}
		covered[item.Index] = true
		seg := segments[item.Index-1]
		cuts := replicationCuts(v, seg.StartMs, seg.EndMs)
		rows, err := replicationOrderedPlacements(item.Index, cuts, targets, item.Placements)
		if err != nil {
			return err
		}
		item.Placements = rows
		productVisible := false
		for _, r := range rows {
			if r.State != "absent" {
				seen[r.Target] = true
			}
			if r.Target == VideoReplicationTypeProduct && r.State == "visible" {
				productVisible = true
			}
		}
		if containsString(targets, VideoReplicationTypeProduct) && productVisible != (normalizeVideoReplicationPresence(item.Presence) != videoReplicationPresenceNone) && !(item.Packaging && !productVisible) {
			return BadAuthRequest(fmt.Sprintf("第 %d 段的商品露出记录与逐镜数量不一致，请重新分析。尚未提交视频生成", item.Index))
		}
	}
	if len(covered) != len(segments) {
		return BadAuthRequest("未定位全部替换镜头，请重新分析。尚未提交视频生成")
	}
	for _, t := range targets {
		if !seen[t] {
			return BadAuthRequest("未在原片中找到要替换的" + videoReplicationTargetLabel(t) + "，请检查选中的目标。尚未提交视频生成")
		}
	}
	return nil
}

// Old jobs have only ProductSource. They keep their evidence via replicationSourceLocations.
func replicationPlacementTimeline(a *VideoReplicationAnalysis, videoType string, t videoReplicationTarget) (string, error) {
	return replicationPlacedReferences(a, videoType, t, nil)
}

func replicationPlacedReferences(a *VideoReplicationAnalysis, videoType string, t videoReplicationTarget, refs []map[string]string) (string, error) {
	if a == nil || len(a.Videos) == 0 || a.Structure == nil || len(a.Structure.Skills) == 0 || t.sourceEndMs <= t.sourceStartMs {
		return "", nil
	}
	if t.index >= len(a.Structure.Segments) {
		return "", BadAuthRequest("分段已变化，请重新分析原片后再生成")
	}
	cuts := replicationCuts(a.Videos[0], t.sourceStartMs, t.sourceEndMs)
	rows, err := replicationOrderedPlacements(t.index+1, cuts, videoReplicationTargets(videoType), a.Structure.Segments[t.index].Placements)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	last := 0
	for _, r := range rows {
		cut := cuts[r.Cut-1]
		if r.Cut != last {
			c := cuts[r.Cut-1]
			fmt.Fprintf(&b, "\n%.3f–%.3f秒", float64(c.Start-t.sourceStartMs)/1000, float64(c.End-t.sourceStartMs)/1000)
			last = r.Cut
		}
		fmt.Fprintf(&b, " %s", videoReplicationTargetLabel(r.Target))
		switch r.State {
		case "absent":
			b.WriteString("不入画。")
			continue
		case "surface":
			b.WriteString("仅换载体上的对应外观，不新增实体")
		case "visible":
			fmt.Fprintf(&b, "同屏最多%d个，逐个原位接替，出入画与原片同步", *r.Count)
			if r.Target == VideoReplicationTypeProduct {
				b.WriteString(replicationBodyBinding(a, refs, cut, r))
			}
		}
		b.WriteString("（" + r.At + "）")
		keepEffect := false
		if r.Target == VideoReplicationTypeProduct {
			for _, f := range a.Structure.Segments[t.index].Functions {
				if f.Cut == r.Cut && f.Exception == "" {
					keepEffect = true
					break
				}
			}
		}
		if keepEffect && replicationEffectEvidence.MatchString(r.Clear) {
			b.WriteString("，仅换旧外观和旧主题图案，保留演示")
		} else if r.Clear != "" && r.Clear != "无" {
			b.WriteString("，清除" + r.Clear)
		}
		b.WriteString("，完成后" + r.Result + "。")
	}
	return b.String(), nil
}
