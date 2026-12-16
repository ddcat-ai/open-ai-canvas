package app

import (
	"regexp"
	"strings"
)

// Only infer depth from the original scene, before the product photo is attached.
var replicationIntoScene = regexp.MustCompile(`(?:前景|画面下缘|画面底部)[^。；]{0,30}(?:中后景|中远景|中景|远处|纵深|深处)|(?:机身|玩具|商品)(?:背向|背对)镜头`)

// A button on the left side and a finger moving left are not camera poses.
// Require an explicit subject or camera cue for left/right directions.
var replicationProfilePose = regexp.MustCompile(`(?:从)?(?:左|右)?(?:侧视图?|侧面照|侧拍|侧面视角|侧面展示)|(?:瓶身|罐身|盒身|杯身|壶身|包身|袋身|鞋身|椅身|机身|整件|本体|主体|实物|产品|玩具|商品|小马|身体)?(?:左|右)?(?:侧身|侧面?|侧脸)(?:朝向?|面对|面向|正对|对着?)(?:相机|镜头|操作者|观众)|(?:头部?|身体|瓶身|罐身|盒身|杯身|壶身|包身|袋身|鞋身|椅身|机身|整件|本体|主体|实物|产品|玩具|正面|小马|口鼻|嘴部|吻部|商品)(?:朝向?|面向)(?:画面)?(?:左|右)(?:前方|侧|方)?|(?:^|[，。；、 ])(?:朝向?|面向)(?:画面)?(?:左|右)(?:前方|侧|方)?`)
var replicationObliquePose = regexp.MustCompile(`(?:瓶身|罐身|盒身|杯身|壶身|包身|袋身|鞋身|椅身|机身|整件|本体|主体|实物|产品|玩具|商品|小马)?(?:略|从|呈|以)?(?:左|右)?斜前(?:方|面)?(?:(?:朝向?|面对|面向|正对|对着?)(?:相机|镜头|操作者|观众)|视角|机位|展示|拍摄)|(?:瓶身|罐身|盒身|杯身|壶身|包身|袋身|鞋身|椅身|机身|整件|本体|主体|实物|产品|玩具|商品|小马)(?:略|从|呈|以)?(?:左|右)?斜前(?:方|面)?`)
var replicationRearPose = regexp.MustCompile(`(?:背向|背对|背部朝向?|背面朝向?)(?:相机|镜头)`)
var replicationSinglePose = regexp.MustCompile(`^(?:保持|呈|展示|露出)?(?:左|右)?(?:侧面|侧身|斜前|侧脸|侧身姿态)$`)

func replicationProductAppearance(s string) string {
	return strings.Trim(strings.ReplaceAll(replicationProfilePose.ReplaceAllStringFunc(s, func(token string) string {
		return token[:len(token)-len(strings.TrimLeft(token, "，。；、 "))]
	}), "，，", "，"), " ，、,")
}
func replicationProjectionView(sh VideoReplicationSourceShot) string {
	if replicationSourceEffect(sh) != "projection" {
		return ""
	}
	switch sh.ProjectionView {
	case "away", "toward", "left", "right":
		return sh.ProjectionView
	}
	if replicationIntoScene.MatchString(sh.Composition) || replicationIntoScene.MatchString(sh.ProductDisplay) {
		return "away"
	}
	return ""
}

func replicationMouthProjector(s *VideoReplicationStructure, profile map[string]any, name string) bool {
	text := name + s.NewSubject + s.NewProduct
	for _, key := range []string{"category", "details", "appearance", "structure", "controls", "orientation", "evidence"} {
		v, _ := profile[key].(string)
		text += v
	}
	return strings.Contains(text, "彩虹小马") || strings.Contains(text, "独角兽") && (strings.Contains(text, "喇叭口") || replicationMouthPart.MatchString(text)) ||
		strings.Contains(text, "嘴部投影") || strings.Contains(text, "嘴前") && strings.Contains(text, "出光口") || replicationMouthPart.MatchString(text)
}

const replicationMouthOrigin = "唯一出光口固定在嘴部正前方中央，光沿口鼻中轴射出"

// Use the receiving surface to orient the entire product, not just its head.
func alignReplicationProjectors(v VideoReplicationVideoAnalysis, segments []videoReplicationAutoSegment, s *VideoReplicationStructure, profile map[string]any, name string) {
	mouth := replicationMouthProjector(s, profile, name)
	for i := range s.Segments {
		seg := &s.Segments[i]
		if seg.Index < 1 || seg.Index > len(segments) {
			continue
		}
		span := segments[seg.Index-1]
		cuts := replicationCuts(v, span.StartMs, span.EndMs)
		for j := range seg.Functions {
			f := &seg.Functions[j]
			if f.Cut < 1 || f.Cut > len(cuts) || replicationEffectType(f.Kind) != "projection" || (f.Exception != "" && f.Exception != "无") {
				continue
			}
			c := cuts[f.Cut-1]
			if c.RequiredKind != "" && c.RequiredKind != "projection" {
				continue
			}
			if !mouth && !strings.Contains(f.Origin, "嘴部") && !strings.Contains(f.Origin, "口鼻") {
				continue
			}
			if f.Axis == "" || f.Origin == "" || f.Area == "" || f.Axis == "无" || f.Area == "无" || f.Origin == "无" {
				continue
			}
			f.Origin = replicationMouthOrigin
			switch c.View {
			case "away":
				f.Axis = "整件背向镜头，尾部近、头部远，头身一起朝画面纵深对准原投影区中心，口部被挡时光束从头前方展开"
			case "toward":
				f.Axis = "整件正面朝向镜头一侧，头身与投影中心同向，嘴部居中"
			case "left", "right":
				side := "左"
				if c.View == "right" {
					side = "右"
				}
				f.Axis = "整件朝画面" + side + "侧的原投影中心，头和身体同向"
			default:
				// Keep the frame-based pose if no independent depth observation exists.
				if replicationProfilePose.MatchString(f.Axis) {
					f.Axis = "按原片出口与受光区中心连线摆放整件，头身与光轴同向，按机位自然遮挡"
				}
			}
			if c.View == "away" {
				f.Result = replicationProductAppearance(f.Result)
				for k := range seg.Placements {
					r := &seg.Placements[k]
					if r.Cut == f.Cut && r.Target == VideoReplicationTypeProduct && r.State == "visible" {
						r.Result = replicationProductAppearance(r.Result)
					}
				}
			}
		}
	}
}
