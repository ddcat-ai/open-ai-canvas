package app

import (
	"regexp"
	"strings"
)

var (
	replicationDepthEmitter  = regexp.MustCompile(`(?:前置|前端|前部|正前方|前脸|机身正面)(?:的|圆形|中央){0,3}(?:投影镜头|镜头|透镜|投影口|出光口|光源)[^，。；]{0,14}(?:向前|朝前|前方|远处|纵深)[^，。；]{0,6}(?:投射|投出|射出|发射|投影|照射)|(?:前置|前端|前部)(?:镜头|透镜|出光口)[^，。；]{0,8}(?:投射|射出|发射)[^，。；]{0,6}(?:前方|远处|纵深)`)
	replicationDepthBase     = regexp.MustCompile(`(?:投影仪|投影机|机身|设备|玩具|商品|投影灯)[^，。；]{0,12}(?:前景|画面底部|画面下缘|近景)|(?:前景|画面底部|画面下缘|近景)[^，。；]{0,12}(?:投影仪|投影机|机身|设备|玩具|商品|投影灯)`)
	replicationDepthImage    = regexp.MustCompile(`(?:投影画面|投影图案|动画|图像|投射|投影区|光束|光斑)[^，。；]{0,16}(?:中景|中远景|远处|后景|远端|纵深)|(?:中景|中远景|远处|后景|远端|纵深)[^，。；]{0,16}(?:投影画面|投影图案|动画|图像|投影区|光束|光斑)`)
	replicationDifferentAxis = regexp.MustCompile(`(?:后置|侧置|顶部|顶置|侧面|后部|背部|底部)(?:的)?(?:出光口|发光口|镜头|投影口|投射口|发光|出光|射出)|(?:出光口|投影口|光束|投影镜头|投射口|光轴)(?:从|在|位于|朝向?|向|偏向?|射向)(?:机身|画面)?(?:侧面|背部|后方|顶部|左|右|镜头|相机)|(?:朝向?|面向|投向|射向|投射至|投射到)(?:画面)?(?:左侧|右侧|左方|右方|相机|镜头)|反射镜|折射镜|折返|反向投射|可旋转镜头|独立光轴|侧投|侧向投射|横向投射|转动机身|机身转动|背部投影|光束来自背部`)
)

// A front-mounted lens can be hidden by the rear of a projector. Correct
// the face label only when all three independent cues in the original shot
// agree. Never infer camera geometry from replacement prompts or stills.
func replicationProjectorDepth(sh VideoReplicationSourceShot, c replicationCut) bool {
	if c.RequiredKind != "projection" || c.View != "away" || c.SourceView != "正面" || sh.ProjectionView != "away" {
		return false
	}
	observations := strings.Join([]string{sh.ProductDisplay, sh.Action, sh.Composition}, "；")
	if replicationDifferentAxis.MatchString(observations) || replicationFrontRay.MatchString(observations) || replicationBadEmitter.MatchString(observations) || replicationHiddenProduct.MatchString(observations) || replicationTurnMotion.MatchString(sh.ProductDisplay) {
		return false
	}
	return replicationDepthEmitter.MatchString(observations) && replicationDepthBase.MatchString(observations) && replicationDepthImage.MatchString(observations)
}

func replicationDepthRearView(label string) bool {
	parts := strings.FieldsFunc(strings.TrimSpace(label), func(r rune) bool {
		return r == '/' || r == '／' || r == '、' || r == '或' || r == ',' || r == '，'
	})
	if len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		v := strings.TrimSpace(part)
		if v != "背面" && v != "斜后" {
			return false
		}
	}
	return true
}

func alignReplicationDepthPlan(c replicationCut, seg *VideoReplicationStructureSegment, r *replicationPlacement, p *replicationPhysicalPlan) bool {
	if c.View != "away" || c.RequiredKind != "projection" {
		return false
	}
	for _, label := range []string{p.SourceView, p.View} {
		trimmed := strings.TrimSpace(label)
		if trimmed != "正面" && !replicationDepthRearView(trimmed) {
			return false
		}
	}
	evidence := strings.Join([]string{p.Parts, p.Support, p.Action, r.At, r.Result}, "；")
	for _, f := range seg.Functions {
		if f.Cut == c.Cut {
			evidence += "；" + strings.Join([]string{f.Axis, f.Origin, f.Area, f.Result}, "；")
		}
	}
	if replicationDifferentAxis.MatchString(evidence) || replicationBadEmitter.MatchString(evidence) || replicationFrontRay.MatchString(evidence) || replicationProfilePose.MatchString(evidence) {
		return false
	}
	p.SourceView, p.View = "背面", "背面"
	return true
}
