package app

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/model"
)

const replicationStaleMaterials = "商品素材或裁剪区间已变化，请重新分析。尚未提交视频生成"

func replicationPhysicalRequired(videoType string, p VideoReplicationParameters) bool {
	return videoReplicationWorkspace(p) == "video" && replacementRequired(videoType, p) && videoReplicationHasTarget(videoType, VideoReplicationTypeProduct)
}

func checkReplicationPhysicalSubmission(project *model.VideoReplicationProject, p VideoReplicationParameters, board *VideoReplicationStoryboard, assets []model.VideoReplicationAsset) error {
	if !replicationPhysicalRequired(project.VideoType, p) {
		return nil
	}
	a := videoReplicationSavedAnalysis(project)
	if a == nil || a.Structure == nil || len(a.Videos) == 0 || len(a.Videos[0].Shots) == 0 || board == nil || len(board.Shots) == 0 || len(a.Structure.Segments) != len(board.Shots) || len(a.Structure.Skills) == 0 {
		return BadAuthRequest("当前方案缺少逐镜商品结构记录，请重新分析。尚未提交视频生成")
	}
	if !replicationProfilesComplete(a, assets) || a.MediaDigest != videoReplicationAnalysisDigest(assets, p) {
		return BadAuthRequest(replicationStaleMaterials)
	}
	v := a.Videos[0]
	segments := make([]videoReplicationAutoSegment, len(board.Shots))
	var end int64
	for i, sh := range board.Shots {
		if sh.SourceStartMs != end || sh.SourceEndMs <= end || a.Structure.Segments[i].Index != i+1 {
			return BadAuthRequest("商品分镜未与原片逐段对齐，请重新分析。尚未提交视频生成")
		}
		segments[i] = videoReplicationAutoSegment{Index: i + 1, StartMs: end, EndMs: sh.SourceEndMs}
		end = sh.SourceEndMs
	}
	if end != v.DurationMs {
		return BadAuthRequest("商品分镜未覆盖原片时长，请重新分析。尚未提交视频生成")
	}
	if err := validateReplicationPlacements(project.VideoType, v, segments, a.Structure); err != nil {
		return err
	}
	if err := validateReplicationFunctions(v, segments, a.Structure, p, project.Prompt, replicationFunctionProfile(a)); err != nil {
		return err
	}
	if err := validatePhysicalPlan(v, segments, a.Structure); err != nil {
		return err
	}
	return replicationFunctionPlanConflict(a, board)
}

// One plan per visible product cut. Keep this independent of categories:
// a folding chair, a compact mirror and a laptop can all have a hinge.
type replicationPhysicalPlan struct {
	Cut        int    `json:"cut"`
	SourceView string `json:"sourceView"`
	View       string `json:"view"`
	Support    string `json:"support"`
	Parts      string `json:"parts"`
	Action     string `json:"action"`
	Effect     string `json:"effect"`
	Fit        string `json:"fit"`
}

const replicationPhysicalRequest = `
每段增加 physical 数组，对 placements 中每个 product 且 visible 的 cut 各写一条，纯包装、倒影及未出镜不写。先看原片，再独立确认上传实物的品类及结构。根据物体实际使用方式分析，无需猜具体型号。多件分别说明，不合并实物。
{"cut":1,"sourceView":"原片机位看到的单一方位面","view":"新品在该原片机位呈现的同一方位面（与sourceView一致）","support":"具体承重点或接触位置和遮挡变化","parts":"对应新品图的真实部件、相对位置与活动方式","action":"按新品结构重现动作及结束状态","effect":"有功能写对应 functions.kind，无演示或已确认取消写 none","fit":"matched 或 adapted 或 unknown"}
sourceView、view 均只能从 正面/背面/左侧/右侧/斜前/斜后/俯视/仰视/转动/局部/对称/多向 选一个标准词（禁写斜杠组合或X转Y）。以原片相机机位为准，绝不照搬静态商品图机位；cuts 已给出 sourceView 时，physical.sourceView 与 physical.view 均原样填写该值，新品按键/喷口/把手在不同侧面时只改写手指或人物触达部位，不扭转机身机位。转动镜头 sourceView、view 均填 转动，在 action 写清始末方向；多向在 action 写清各件朝向。support、parts、action 各写具体观察，建议各 12–30 字。静止时写真实支撑和保持状态，不添加不存在的交互。
同类结构与动作可直接承接写 matched。结构不同但有可核实的替代动作写 adapted，说明对应关系。原片没有的功能不得新增。功能方向按整件朝向、真实出口和作用区域独立核对。关键部位、用途、实物身份无法核实或多张图冲突时写 unknown，禁止猜测。
按实际受力和动作选择规则，可同时适用。落地或固定物看底座、支脚、安装面与承重，坐卧要有人体接触和合理尺度。开合或折叠沿实物铰链、导轨、旋盖、卡扣，固定部分不跟随移动。手持与穿戴核对抓握点、左右、松手及遮挡。食品、柔性物、液体关注切分、形变、剩余量、开口与流向。电器、喷射和玩具关注控制部位、输出方向及作用范围。其他实物按可观察的几何、材质、接触与状态变化判断。`

func replicationView(s string) string {
	switch v := strings.TrimSpace(s); v {
	case "正面", "背面", "左侧", "右侧", "斜前", "斜后", "俯视", "仰视", "转动", "局部", "对称", "多向":
		return v
	case "左侧面", "左侧视":
		return "左侧"
	case "右侧面", "右侧视":
		return "右侧"
	case "正前方", "正视", "正脸", "平视正面", "正前面":
		return "正面"
	case "后方", "后视", "背视", "背后面", "后背面":
		return "背面"
	case "斜前方", "左斜前", "右斜前", "左侧斜前", "右侧斜前":
		return "斜前"
	case "斜后方", "左斜后", "右斜后", "左侧斜后", "右侧斜后":
		return "斜后"
	case "俯拍", "顶视", "顶面", "俯视顶面":
		return "俯视"
	case "仰拍", "底视", "底面", "仰视底面":
		return "仰视"
	case "局部特写", "细节", "微距", "特写":
		return "局部"
	case "多角度", "多方向", "多视角", "多方位":
		return "多向"
	case "左右对称", "对称面", "中心对称", "圆周对称":
		return "对称"
	}
	return ""
}

func physicalEvidence(text string) bool {
	n := utf8.RuneCountInString(text)
	if n < 3 || n > 160 || strings.ContainsAny(text, "@＠") {
		return false
	}
	for _, v := range []string{"无法确认", "不确定", "看不清", "无法判断", "照原片", "未知", "待确认", "同上", "unknown", "不适用", "未提供", "无法识别"} {
		if strings.Contains(strings.ToLower(text), v) {
			return false
		}
	}
	return true
}

func validatePhysicalSegment(s *VideoReplicationStructureSegment, cuts []replicationCut) error {
	var errs []string
	addErr := func(cut int, detail string) {
		errs = append(errs, fmt.Sprintf("第 %d 段第 %d 镜%s，请核对素材后重新分析。尚未提交视频生成", s.Index, cut, detail))
	}
	rows := map[int]replicationPhysicalPlan{}
	for _, p := range s.Physical {
		if p.Cut < 1 || p.Cut > len(cuts) || rows[p.Cut].Cut > 0 {
			addErr(p.Cut, "商品结构记录重复或超出原片范围")
			continue
		}
		rows[p.Cut] = p
	}
	var ordered []replicationPhysicalPlan
	for _, placement := range s.Placements {
		if placement.Target != VideoReplicationTypeProduct || placement.State != "visible" {
			continue
		}
		n := placement.Cut
		p, ok := rows[n]
		if !ok || n < 1 || n > len(cuts) {
			addErr(n, "缺少商品结构记录")
			continue
		}
		delete(rows, n)
		if p.Fit != "matched" && p.Fit != "adapted" {
			addErr(n, "未能确认新商品结构能承接原片动作")
			continue
		}
		c := cuts[n-1]
		p.SourceView, p.View = replicationView(p.SourceView), replicationView(p.View)
		if c.SourceView == "转动" && (p.SourceView != "转动" || p.View != "转动") {
			addErr(n, "原片中商品有转动，未确认新品的起止朝向")
			continue
		}
		if p.View == "" || p.SourceView == "" || c.SourceView != "" && p.SourceView != c.SourceView {
			addErr(n, "商品可见面与原片记录不符")
			continue
		}
		if p.SourceView != p.View && p.SourceView != "对称" && p.View != "对称" {
			addErr(n, "新品朝向与原片机位不一致")
			continue
		}
		badField := false
		for _, f := range []*string{&p.Support, &p.Parts, &p.Action} {
			*f = strings.Join(strings.Fields(*f), " ")
			if !physicalEvidence(*f) {
				addErr(n, "未能核实商品的支撑、部件或动作")
				badField = true
				break
			}
		}
		if badField {
			continue
		}
		want := "none"
		var fn *replicationFunction
		for j := range s.Functions {
			if s.Functions[j].Cut == n {
				fn = &s.Functions[j]
				if fn.Exception == "" {
					want = fn.Kind
				}
				break
			}
		}
		if kind := replicationEffectType(p.Effect); kind != "" {
			p.Effect = kind
		}
		if fn != nil && fn.Exception != "" && p.Effect != "" && (p.Effect == fn.Kind || replicationEffectType(p.Effect) != "") {
			p.Effect = "none"
		}
		if p.Effect != want || (fn == nil && c.RequiredKind != "") {
			addErr(n, "商品功能与演示记录矛盾")
			continue
		}
		if want != "none" && (replicationFunctionConflict(want, p.Action) || !replicationEndpointEvidence(fn.Origin) || !replicationEndpointEvidence(fn.Area)) {
			addErr(n, "商品功能缺少明确作用部位和作用区域")
			continue
		}
		if want == "projection" && strings.Contains(fn.Origin, "嘴部正前方中央") {
			switch c.View {
			case "away":
				if p.View == "正面" || p.View == "左侧" || p.View == "右侧" || p.View == "斜前" {
					addErr(n, "机身应背向镜头并对准原投影位置")
					continue
				}
			case "toward":
				if p.View == "背面" || p.View == "斜后" {
					addErr(n, "机身朝向与受光区相反")
					continue
				}
			}
		}
		ordered = append(ordered, p)
	}
	for n := 1; n <= len(cuts); n++ {
		if _, exists := rows[n]; exists {
			addErr(n, "没有实物却安排了实物动作")
			delete(rows, n)
		}
	}
	for n := range rows {
		addErr(n, "没有实物却安排了实物动作")
	}
	if len(errs) > 0 {
		return BadAuthRequest(strings.Join(errs, "；"))
	}
	s.Physical = ordered
	return nil
}

func validatePhysicalPlan(v VideoReplicationVideoAnalysis, segments []videoReplicationAutoSegment, s *VideoReplicationStructure) error {
	var errs []string
	for i := range s.Segments {
		item := &s.Segments[i]
		if item.Index < 1 || item.Index > len(segments) {
			return BadAuthRequest("商品结构与分段不符，请重新分析")
		}
		span := segments[item.Index-1]
		if err := validatePhysicalSegment(item, replicationCuts(v, span.StartMs, span.EndMs)); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return BadAuthRequest(strings.Join(errs, "；"))
	}
	return nil
}

// Re-validate stored plans before reserving a single paid run. Use the
// source cut boundaries even for a native, single-call generation.
func replicationPhysicalTimeline(a *VideoReplicationAnalysis, b *VideoReplicationStoryboard, t videoReplicationTarget) (string, error) {
	if a == nil || len(a.Videos) == 0 || a.Structure == nil || b == nil || len(a.Structure.Segments) == 0 || len(b.Shots) != len(a.Structure.Segments) {
		return "", BadAuthRequest("旧方案缺少逐镜商品结构记录，请重新分析。尚未提交视频生成")
	}
	var lines []string
	for i, seg := range a.Structure.Segments {
		if t.shotID != videoReplicationNativeShotID && t.index != i {
			continue
		}
		sh := b.Shots[i]
		cuts := replicationCuts(a.Videos[0], sh.SourceStartMs, sh.SourceEndMs)
		if seg.Index != i+1 || len(cuts) == 0 || len(seg.Placements) == 0 {
			return "", BadAuthRequest("商品与原片镜头未对齐，请重新分析。尚未提交视频生成")
		}
		if err := validatePhysicalSegment(&seg, cuts); err != nil {
			return "", err
		}
		offset := sh.SourceStartMs
		if t.shotID == videoReplicationNativeShotID {
			offset = 0
		}
		for _, p := range seg.Physical {
			c := cuts[p.Cut-1]
			lines = append(lines, fmt.Sprintf("%.3f–%.3f秒 %s，%s，%s，%s。", float64(c.Start-offset)/1000, float64(c.End-offset)/1000, p.View, p.Support, p.Parts, p.Action))
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return "商品结构与接触（按原片机位）：\n" + strings.Join(lines, "\n"), nil
}
