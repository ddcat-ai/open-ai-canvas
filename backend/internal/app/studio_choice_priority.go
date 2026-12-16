package app

import (
	"fmt"
	"strings"
)

const studioChoicePriority = "【全品类创作约束】以用户明确选定的模板、Hook、创意、风格、技能和本次要求为准，自动匹配、模板示例、联网案例及品类经验只能补空白。保持商品事实和指定时长。换品类只改变真实使用动作、受众处境和卖点证据，不得擅自改题材。已选Hook落实在首帧与前三秒，创意决定事件，风格贯穿角色服化道、场景布光、运镜、音色表演和配乐拟音，技能落实到具体步骤。模板定结构，创意定事件，风格定视听。跨品类只迁移拍法，示例商品、秒数和口播不得覆盖实物、时长、静音或纯展示设置。文案、图片或多方案技能只提取适合本片的一个可执行方案，不拍报告。只有剧情形式才要求戏剧冲突与角色，科普看问题与证据，测评看操作与结果，纯展示看细节和变化。\n"

func studioDirection(p VideoReplicationParameters) string {
	if !viralStudioFlow(p) {
		return ""
	}
	v := p.Viral
	var fields []string
	for _, x := range [][2]string{{"内容类型", v.ContentType}, {"拍摄方式", v.FilmingMethod}, {"视频风格", v.VideoStyle}, {"产品出场", normalizeViralProductEntryPace(v.ProductEntryPace)}} {
		if val := strings.TrimSpace(x[1]); val != "" && val != "智能匹配" && val != "不限定" && val != "auto" {
			fields = append(fields, x[0]+"="+val)
		}
	}
	if len(fields) == 0 && v.StudioChoices == (viralStudioChoices{}) {
		return ""
	}
	return studioChoicePriority + strings.Join(fields, "，")
}

func studioSelectedRhythm(p VideoReplicationParameters) string {
	return studioTimePlan(p) + studioRhythmForChoices(p)
}

func studioTimePlan(p VideoReplicationParameters) string {
	n := p.TargetSeconds
	if n < 10 {
		return fmt.Sprintf("全片%d秒，只拍一个动作和它的直接结果，结束前给出答案。", n)
	}
	a, b, c := max(4, n/5), max(6, n*3/5), n-max(2, n/10)
	if n == 30 {
		a, b, c = 6, 18, 27
	}
	intro := "自动出场时让商品或可识别的关键部件在第二拍结束前参与解决问题。"
	if p.Viral != nil && normalizeViralProductEntryPace(p.Viral.ProductEntryPace) != "" {
		intro = "指定亮相时间优先，前段只铺设相应需求，围绕亮相点重排实操时间。"
	}
	return fmt.Sprintf("【成片时钟】全片%d秒，0–3秒给出与购买动机直接相关的异样或结果，3–%d秒点明需求，%d–%d秒完整看清关键动作与物件变化，%d–%d秒由使用结果回答开头，%d–%d秒收在选择或记忆动作。%s这些是叙事预算，非强制切镜点。全片只讲一项主要理由，不在末秒新增功能、人物或下一集悬念。每个动作留足现实耗时，长片增加新的可见证据，短片删支线，不快放台词。分段生成保持接触位置、姿势、物件状态，不重复片头片尾。", n, a, a, b, b, c, c, n, intro)
}

func studioRhythmForChoices(p VideoReplicationParameters) string {
	v := p.Viral
	if studioDirection(p) == "" {
		return studioCommerceRhythm(p.TargetSeconds, p.GenerateAudio && !v.DisplayOnly, v.ProductEntryPace)
	}
	rule := fmt.Sprintf("总长%d秒。0–%d秒按选定Hook给出具体变化，约每%d秒呈现一个新动作、信息或后果。最后%d秒回应开头，保留商品的实际使用价值。", p.TargetSeconds, min(3, p.TargetSeconds), max(2, min(5, p.TargetSeconds/7)), min(4, max(1, p.TargetSeconds/10)))
	if !p.GenerateAudio || v.DisplayOnly {
		rule += "无口播，用画面完成表达。"
	}
	return rule + "短剧用真实使用改变人物选择，拿掉商品仍能解决矛盾就重写。非剧情按所选形式演示，禁止强加人物和误会。按所选出场时间安排第一次亮相。"
}

// Preserve all five catalog selections without copying long skill manuals into review.
func compactStudioChoices(c viralStudioChoices, context string) string {
	var selected []string
	for _, p := range [][2]string{{"模板", c.Template}, {"Hook", c.Hook}, {"创意", c.Creative}, {"风格", c.Style}, {"技能", c.Skill}} {
		if p[1] == "" {
			continue
		}
		marker := p[0] + " [" + p[1] + "] "
		_, rest, ok := strings.Cut(context, marker)
		if !ok {
			continue
		}
		label, guidance, _ := strings.Cut(rest, "\n")
		line, _, _ := strings.Cut(guidance, "\n")
		if p[0] == "技能" {
			if _, task, found := strings.Cut(guidance, "\n\n技能任务："); found {
				seed, _, _ := strings.Cut(task, "\n")
				line = seed + " " + line
			}
		}
		selected = append(selected, marker+label+" "+videoReplicationClipRunes(line, 160))
	}
	return strings.Join(selected, "\n")
}

func viralReviewDirection(o *ViralPlanOptions) map[string]any {
	return map[string]any{"choices": o.StudioChoices, "guidance": o.reviewChoices, "contentType": o.ContentType, "filmingMethod": o.FilmingMethod, "videoStyle": o.VideoStyle, "displayOnly": o.DisplayOnly, "productEntryPace": o.ProductEntryPace}
}
