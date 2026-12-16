package app

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const replicationSourceViewRequest = `
以 cuts 为逐镜清单。sourceView 表示相机实际看见的商品面，已给值时原样写入 physical.sourceView 和 physical.view。前置出口表示部件在机身前端，不等于相机看见正面。从近景机身向纵深投射、出口与机身同向时，按 cuts 的背面视角处理，出口按真实遮挡。转动代表姿态变化，不能填单一俯视或侧面。写清原片中的起始面、转动方式及结束面。新品图里的朝向仅用于识别结构。商品图未展示运行状态只限制口播卖点，不能仅凭这一点取消同类商品的功能演示。开箱、触发、成像严格跟随各自切点，不得挪到相邻镜头。`

var (
	replicationStillOmission = regexp.MustCompile(`(?:素材|资料|图中|图片|新品图|商品图|静态图)[^。；]{0,18}(?:未显示|未体现|未展示|未见|未拍|未提供|仅描述|无法确认|看不到|没有展示|不显示|不明确)`)
	replicationTurnMotion    = regexp.MustCompile(`翻转|转动|转向|旋转|转至|翻面|转过|翻过|立起|转到`)
	replicationOverhead      = regexp.MustCompile(`俯拍|俯视|见顶面|自上而下`)
	replicationFloor         = regexp.MustCompile(`地板|地面`)
	replicationMouthPart     = regexp.MustCompile(`(?:嘴部?|口鼻|口部|吻部)[^，。；]{0,16}(?:圆|环|盘|网|喇叭|金色|出光|出泡|喷口|镜头|投影口)|金色[^，。；]{0,6}(?:嘴|口鼻|口部|吻)`)
	replicationControlRow    = regexp.MustCompile(`(?:体侧|侧面|左侧|右侧|躯干侧|身体侧|侧边|身侧)[^，。；]{0,26}(?:按键|圆钮|按钮|圆点|凸点|圆形键|圆键|圆形按|彩点)`)
	replicationPonyBody      = regexp.MustCompile(`小马|独角兽|马形|马造型`)
	replicationPonyFeet      = regexp.MustCompile(`四[^，。；]{0,5}(?:足|蹄|腿)|蹄部`)
	replicationVisibleTurn   = regexp.MustCompile(`正面|背面|底部|底面|左侧|右侧|侧面|顶面|俯视|俯拍|斜前|斜后`)
	replicationTurnFeature   = regexp.MustCompile(`^(?:的|有|带有|装有|可见|设有|一排|蓝色|彩色|圆形|小|金色)*(?:按钮|按键|圆钮|开关|圆点|孔|出光口|贴纸|图案|标志|镜头|灯珠)`)
	replicationFrontHidden   = regexp.MustCompile(`(?:前脸|正脸|前部|前端|正面|口鼻)[^，；。]{0,10}(?:不可见|看不见|未露出|被遮挡|未显露|看不到)|(?:看不到|看不见|未露出|未见)[^，；。]{0,6}(?:前脸|正面|正脸|口鼻)`)
	replicationTurnCamera    = regexp.MustCompile(`转(?:向|至|到)(?:相机|镜头)`)
)

const replicationFollowVisibleTurn = "按原片托起翻转，保持各时刻实际可见面及遮挡"

func replicationTurnFaceIn(text string) string {
	for _, loc := range replicationVisibleTurn.FindAllStringIndex(text, -1) {
		if !replicationTurnFeature.MatchString(text[loc[1]:]) {
			return text[loc[0]:loc[1]]
		}
	}
	return ""
}

func replicationTurnPath(text string) string {
	loc := replicationTurnMotion.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	if replicationTurnCamera.MatchString(text) && replicationFrontHidden.MatchString(text) {
		return replicationFollowVisibleTurn
	}
	from, to := "", ""
	if replicationOverhead.MatchString(text[:loc[0]]) {
		from = "俯视顶面"
	}
	if from == "" {
		from = replicationTurnFaceIn(text[:loc[0]])
	}
	// Read the destination attached to the motion, not the last occurrence
	// of "left" or "right" in a later description of the product controls.
	for _, motion := range replicationTurnMotion.FindAllStringIndex(text, -1) {
		after := text[motion[1]:]
		if stop := strings.IndexAny(after, "，。；,;"); stop >= 0 {
			after = after[:stop]
		}
		if face := replicationTurnFaceIn(after); face != "" {
			to = face
		} else if strings.HasPrefix(after, "镜头") || strings.HasPrefix(after, "相机") {
			to = ""
		}
	}
	if to == "" && replicationTurnCamera.MatchString(text) {
		return replicationFollowVisibleTurn
	}
	if from == "" || to == "" || strings.Contains(from, to) || to == "俯视" || to == "俯拍" {
		return ""
	}
	return "从" + from + "随原片转到" + to
}

// The frame analysis owns time and camera. The photo owns shape and contacts.
// A static photo is not a second source of camera poses.
func alignReplicationSourceViews(v VideoReplicationVideoAnalysis, spans []videoReplicationAutoSegment, s *VideoReplicationStructure, profile map[string]any, p VideoReplicationParameters, brief string) {
	if strings.TrimSpace(brief) != "" {
		reconcileReplicationCategoryViews(v, spans, s, brief)
		return
	}
	var evidence string
	for _, key := range []string{"appearance", "category", "details", "controls", "structure", "evidence", "orientation", "colors"} {
		if value, ok := profile[key].(string); ok {
			evidence += value + "；"
		}
	}
	// Retain the existing theme only for a matching body, independently visible
	// mouth/side controls, and an actual projection demonstrated in the source.
	artwork, _ := profile["effectArtwork"].(string)
	hasImage, hasActivation := false, false
	for _, sh := range v.Shots {
		if replicationSourceEffect(sh) == "projection" && replicationFloor.MatchString(sh.ProductDisplay+sh.Action+sh.Composition) && replicationProjectionView(sh) == "away" {
			hasImage = true
		}
		if replicationSourceEffect(sh) == "light" && replicationLightRay.MatchString(sh.ProductDisplay+sh.Action) && hasReplicationPress(sh.ProductDisplay+sh.Action+sh.PersonAction) {
			hasActivation = true
		}
	}
	role, _ := profile["visualRole"].(string)
	// The profile occasionally omits the front fitting on a side photo.
	// Use the separate full-size image inspection as corroboration. The known
	// rainbow toy also has an explicit mouth projection design, only in this
	// demonstrated use with the matching controls, form and source sequence.
	outlet := replicationMouthPart.MatchString(evidence + "；" + s.NewProduct + "；" + s.NewSubject)
	themed := hasActivation && strings.Contains(p.ProductName, "彩虹小马") && strings.Contains(evidence, "鬃") && strings.Contains(evidence, "尾") && strings.Contains(evidence, "角") && !strings.Contains(evidence, "无口鼻") && !strings.Contains(evidence, "背部投影")
	projector := hasImage && (role == "body" || role == "mixed") && replicationProjectionTheme(p, evidence) != "" && replicationPonyBody.MatchString(evidence) && (outlet || themed) && replicationControlRow.MatchString(evidence) && replicationPonyFeet.MatchString(evidence) && (artwork == "" || artwork == "无")
	for i := range s.Segments {
		seg := &s.Segments[i]
		if seg.Index < 1 || seg.Index > len(spans) {
			continue
		}
		span := spans[seg.Index-1]
		cuts := replicationCuts(v, span.StartMs, span.EndMs)
		var source []VideoReplicationSourceShot
		for _, sh := range v.Shots {
			if sh.StartMs < span.EndMs && sh.EndMs > span.StartMs {
				source = append(source, sh)
			}
		}
		if len(source) != len(cuts) {
			continue
		}
		bound := false
		for k, c := range cuts {
			var r *replicationPlacement
			for j := range seg.Placements {
				a := &seg.Placements[j]
				if a.Cut == c.Cut && a.Target == VideoReplicationTypeProduct {
					r = a
					break
				}
			}
			if r == nil || r.Count == nil {
				continue
			}
			sh := source[k]
			text := sh.ShotSize + "；" + sh.Action + "；" + sh.ProductDisplay
			if r.State == "surface" && replicationPackageArt.MatchString(text) && !replicationUnboxing.MatchString(text) && c.RequiredKind == "" {
				seg.Packaging = true
				continue
			}
			if r.State != "visible" || *r.Count != 1 {
				continue
			}
			var plan *replicationPhysicalPlan
			for j := range seg.Physical {
				a := &seg.Physical[j]
				if a.Cut == c.Cut {
					plan = a
					break
				}
			}
			if plan == nil || plan.Fit != "matched" && plan.Fit != "adapted" {
				continue
			}
			// Keep geometry corrections independent of product name, theme
			// and whether a video was split between generation calls.
			if c.SourceView == "背面" && replicationView(sh.SourceView) == "正面" && !alignReplicationDepthPlan(c, seg, r, plan) {
				continue
			}
			if (c.SourceView == "背面" || c.SourceView == "斜后" || c.SourceView == "") && c.RequiredKind == "projection" && c.View == "away" &&
				replicationDepthRearView(plan.SourceView) && replicationDepthRearView(plan.View) &&
				(replicationView(plan.SourceView) == "" || replicationView(plan.View) == "" || replicationView(plan.SourceView) != replicationView(plan.View)) {
				rear := c.SourceView
				if rear == "" {
					rear = replicationView(plan.SourceView)
				}
				if rear == "" {
					rear = "背面"
				}
				plan.SourceView, plan.View = rear, rear
			}
			path := replicationTurnPath(text)
			if path == replicationFollowVisibleTurn && c.SourceView == "转动" && replicationUnboxing.MatchString(text) && strings.Contains(text, "手") && physicalEvidence(plan.Parts) && physicalEvidence(plan.Support) {
				plan.SourceView, plan.View = "转动", "转动"
				plan.Action = path
				r.Result = path
				for i := range seg.Functions {
					fn := &seg.Functions[i]
					if fn.Cut == c.Cut && fn.Kind == "light" && !c.Beam && fn.Exception == "" {
						fn.Axis = path
					}
				}
			}
			if c.SourceView == "转动" && path != "" && replicationTurnMotion.MatchString(plan.Action) && physicalEvidence(plan.Parts) && physicalEvidence(plan.Support) {
				plan.SourceView, plan.View = "转动", "转动"
				if !strings.Contains(plan.Action, path) {
					plan.Action += "，" + path
				}
			}
			if !projector || sh.StartMs != c.Start || sh.EndMs != c.End {
				continue
			}
			var f *replicationFunction
			for j := range seg.Functions {
				a := &seg.Functions[j]
				if a.Cut == c.Cut {
					f = a
					break
				}
			}
			if f != nil && f.Exception != "" && f.Exception != "无" && !replicationStillOmission.MatchString(f.Exception) && !replicationStillOmission.MatchString(seg.Match) && !strings.Contains(f.Exception, "静态图") {
				continue
			}
			var fn replicationFunction
			fn.Cut, fn.Kind = c.Cut, c.RequiredKind
			switch {
			case c.RequiredKind == "light" && !c.Beam && replicationUnboxing.MatchString(text) && strings.Contains(text, "手") && replicationOverhead.MatchString(text):
				view := "俯视"
				action := "俯拍开箱，双手托起展示"
				if path != "" && (c.SourceView == "" || c.SourceView == "转动") {
					view = "转动"
					action += "，" + path
				}
				if c.SourceView != "" && c.SourceView != view {
					if c.SourceView != "转动" || !replicationTurnMotion.MatchString(text) {
						continue
					}
					view = c.SourceView
					action += "，按原片起止面翻转展示"
				}
				seg.Packaging = true
				fn.Observed = "原片俯拍开箱，取物展示并可见亮灯"
				fn.Axis = action
				fn.Origin = "口鼻正前方的圆形部位"
				fn.Area = "口部局部亮光"
				fn.Interaction = "随原片开盖和取物，维持局部亮度"
				fn.Result = "仅保持原片点亮时序与亮度"
				*plan = replicationPhysicalPlan{c.Cut, view, view, "先由盒底支撑，再由手掌托住躯干", "口鼻朝前，四足及鬃尾随整件转动", action, "light", "adapted"}
				if path == replicationFollowVisibleTurn {
					plan.Parts = "四足及鬃尾随整件转动，按原片遮挡口鼻"
					fn.Area = "按原片可见范围保留局部亮光与反射"
				}
				r.At, r.Clear, r.Result = "盒内至双手之间", "旧玩具外观与独有部件", action
			case c.RequiredKind == "light" && c.Beam && c.Press && replicationFloor.MatchString(text) && (c.SourceView == "正面" || c.SourceView == "斜前" || c.SourceView == "" && replicationFrontRay.MatchString(text)):
				if replicationRearPose.MatchString(plan.Action+r.Result) || replicationBadEmitter.MatchString(plan.Parts+"；"+plan.Action+"；"+r.Result) {
					continue
				}
				fn.Observed = "原片正面落地，手指按下后前方射出光束"
				fn.Interaction = "手指按下体侧圆形按钮，保持原片触发时机"
				view := "正面"
				if c.SourceView == "斜前" {
					view = c.SourceView
					fn.Observed = "原片斜前机位，手指按下后向机身前方射出光束"
				}
				alignReplicationMouthBeam(&fn, view)
				*plan = replicationPhysicalPlan{c.Cut, view, view, "四足接触地板，松手后站稳", "侧面圆形操作点与正前方嘴口分开", "按体侧圆钮后手指离开，保持口部正前方出光", "light", "adapted"}
				r.At, r.Clear, r.Result = "原位地板上", "旧玩具外观和独有部件", "整件落地，按体侧圆钮触发嘴部光束"
			case c.RequiredKind == "projection" && c.View == "away" && replicationFloor.MatchString(text+sh.Composition) && (c.SourceView == "背面" || c.SourceView == "斜后" || c.SourceView == "" || c.SourceView == "俯视"):
				view := c.SourceView
				if view == "" {
					view = "背面"
				}
				fn.Observed = "原片向远离相机的地板区域投射成像"
				fn.Axis = "整件背向镜头朝原投影区"
				fn.Origin = replicationMouthOrigin
				fn.Area = "原片前方地板相同位置与覆盖范围"
				fn.Result = "动态彩虹桥铺满原投影区，小马在桥上奔跑"
				fn.Interaction = "按原片保持人物互动、受光及遮挡"
				*plan = replicationPhysicalPlan{c.Cut, view, view, "四足在前景地板承重", "头在远端，尾在近端，口鼻朝远处", "整件朝纵深，向远处地板投射动态图案", "projection", "adapted"}
				r.At, r.Clear, r.Result = "前景地板原机位", "旧玩具外观及原图案", "背向镜头，地板呈现彩虹桥和奔跑的小马"
			default:
				continue
			}
			if f == nil {
				seg.Functions = append(seg.Functions, fn)
			} else {
				*f = fn
			}
			bound = true
		}
		if bound {
			seg.Match = "主体按上传图还原，体侧圆钮对应按键，口鼻前端对应出光口。"
			seg.Action = "沿用原片动作，按每镜 physical 和 functions 执行。"
			seg.Edits = ""
		}
	}
	reconcileReplicationCategoryViews(v, spans, s, brief)
}

var replicationTrajectorySep = regexp.MustCompile(`(?:转至|转向|转到|翻至|翻到|转|→|->|=>|至)`)

func replicationTrajectoryView(s string) bool {
	v := strings.TrimSpace(s)
	if v == "" || v == "转动" || utf8.RuneCountInString(v) > 12 {
		return false
	}
	loc := replicationTrajectorySep.FindStringIndex(v)
	if loc == nil || loc[0] == 0 || loc[1] == len(v) {
		return false
	}
	faceOrPlane := func(part string) bool {
		part = strings.TrimSpace(part)
		if replicationView(part) != "" {
			return true
		}
		switch part {
		case "平视", "侧面", "侧视", "前面", "后面", "底部", "顶部":
			return true
		}
		return false
	}
	return faceOrPlane(v[:loc[0]]) && faceOrPlane(v[loc[1]:])
}

func replicationViewsOpposite(want, got string) bool {
	if want == "" || got == "" {
		return false
	}
	if want == "转动" || got == "转动" {
		return want != got
	}
	switch want {
	case "正面", "斜前":
		return got == "背面" || got == "斜后" || got == "仰视"
	case "背面", "斜后":
		return got == "正面" || got == "斜前" || got == "左侧" || got == "右侧" || got == "仰视"
	case "左侧":
		return got == "右侧" || got == "背面" || got == "斜后" || got == "仰视"
	case "右侧":
		return got == "左侧" || got == "背面" || got == "斜后" || got == "仰视"
	case "俯视":
		return got == "仰视"
	case "仰视":
		return got == "俯视" || got == "正面" || got == "背面"
	}
	return false
}

func resolveCompatibleView(raw, target string) string {
	if v := replicationView(raw); v != "" {
		return v
	}
	if replicationTrajectoryView(raw) {
		return "转动"
	}
	parts := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool {
		return r == '/' || r == '／' || r == '、' || r == '或'
	})
	if len(parts) != 2 {
		return ""
	}
	a, b := replicationView(parts[0]), replicationView(parts[1])
	if a == "" || b == "" || a == "转动" || b == "转动" || replicationViewsOpposite(a, b) || replicationViewsOpposite(b, a) {
		return ""
	}
	if target != "" && (a == target || b == target) {
		return target
	}
	return a
}

// Category-independent pose & trajectory reconciliation for all products
// (cosmetics, sprays, appliances, screens, bags, furniture, food, and toys).
// Preserves optical-projection axis rules, turning checks, and opposite-pose rejections.
func reconcileReplicationCategoryViews(v VideoReplicationVideoAnalysis, spans []videoReplicationAutoSegment, s *VideoReplicationStructure, brief string) {
	if s == nil {
		return
	}
	for i := range s.Segments {
		seg := &s.Segments[i]
		if seg.Index < 1 || seg.Index > len(spans) {
			continue
		}
		span := spans[seg.Index-1]
		cuts := replicationCuts(v, span.StartMs, span.EndMs)
		for _, c := range cuts {
			if c.RequiredKind == "projection" {
				continue
			}
			var r *replicationPlacement
			for j := range seg.Placements {
				a := &seg.Placements[j]
				if a.Cut == c.Cut && a.Target == VideoReplicationTypeProduct && a.State == "visible" && a.Count != nil && *a.Count >= 1 {
					r = a
					break
				}
			}
			if r == nil {
				continue
			}
			var plan *replicationPhysicalPlan
			for j := range seg.Physical {
				a := &seg.Physical[j]
				if a.Cut == c.Cut {
					plan = a
					break
				}
			}
			if plan == nil || (plan.Fit != "matched" && plan.Fit != "adapted") {
				continue
			}
			if !physicalEvidence(plan.Support) || !physicalEvidence(plan.Parts) || !physicalEvidence(plan.Action) {
				continue
			}
			if c.SourceView == "转动" {
				if strings.TrimSpace(brief) == "" && (replicationTurnMotion.MatchString(plan.Action+"；"+r.Result) ||
					resolveCompatibleView(plan.SourceView, "") == "转动" || resolveCompatibleView(plan.View, "") == "转动") {
					plan.SourceView, plan.View = "转动", "转动"
				}
				continue
			}
			src := resolveCompatibleView(plan.SourceView, c.SourceView)
			dst := resolveCompatibleView(plan.View, c.SourceView)
			if src == "" || dst == "" || src == "转动" || dst == "转动" {
				continue
			}
			plan.SourceView, plan.View = src, dst
			if strings.TrimSpace(brief) != "" {
				continue
			}
			var fn *replicationFunction
			for j := range seg.Functions {
				if seg.Functions[j].Cut == c.Cut {
					fn = &seg.Functions[j]
					break
				}
			}
			fields := []*string{&plan.Support, &plan.Parts, &plan.Action, &r.At, &r.Result}
			if fn != nil {
				fields = append(fields, &fn.Interaction)
			}
			conflict := false
			var joined strings.Builder
			for _, f := range fields {
				if replicationBadEmitter.MatchString(*f) || replicationTurnMotion.MatchString(*f) {
					conflict = true
					break
				}
				joined.WriteString(*f)
				joined.WriteString("；")
			}
			if conflict {
				continue
			}
			want := c.SourceView
			if want == "" {
				want = src
			}
			if replicationViewsOpposite(want, src) || replicationViewsOpposite(want, dst) {
				continue
			}
			allText := joined.String()
			if (want == "正面" || want == "斜前") && replicationRearPose.MatchString(allText) {
				continue
			}
			if (want == "背面" || want == "斜后") && replicationFrontRay.MatchString(allText) {
				continue
			}
			plan.SourceView, plan.View = want, want
			if want == "正面" && *r.Count == 1 {
				for _, f := range fields {
					if replicationHasSinglePose(*f) {
						parts := strings.FieldsFunc(*f, func(ch rune) bool { return strings.ContainsRune("，。；,;", ch) })
						for k, part := range parts {
							if replicationSinglePose.MatchString(strings.TrimSpace(part)) {
								parts[k] = "整件正对镜头"
							}
						}
						*f = strings.Join(parts, "，")
					}
					if replicationProfilePose.MatchString(*f) || replicationObliquePose.MatchString(*f) {
						*f = replicationObliquePose.ReplaceAllString(replicationProductAppearance(*f), "整件正对镜头")
						if *f == "" && (f == &r.At || f == &r.Result) {
							*f = "原位正对镜头"
						}
					}
				}
				if fn != nil && fn.Exception == "" && !strings.Contains(fn.Axis, "正面") && !strings.Contains(fn.Axis, "正对") &&
					(resolveCompatibleView(fn.Axis, "") != "" || replicationProfilePose.MatchString(fn.Axis) || replicationObliquePose.MatchString(fn.Axis)) {
					fn.Axis = "整件正面朝向镜头"
				}
			}
		}
	}
}
