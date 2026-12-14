package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// The observed reference and the intended film are separate records. Only the
// latter is editable; evidence is never rewritten by a user correction.
type ViralCreativeEvidence struct {
	Video       int     `json:"video"`
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Observation string  `json:"observation"`
	Confidence  string  `json:"confidence"`
}

type ViralCreativeBrief struct {
	Version      int                     `json:"version"`
	Genre        string                  `json:"genre"`
	Era          string                  `json:"era"`
	World        string                  `json:"world"`
	Medium       string                  `json:"medium"`
	VisualStyle  string                  `json:"visualStyle"`
	ArtDirection string                  `json:"artDirection"`
	Characters   string                  `json:"characters"`
	Performance  string                  `json:"performance"`
	Sound        string                  `json:"sound"`
	Preserve     []string                `json:"preserve"`
	Adapt        []string                `json:"adapt"`
	Uncertainty  []string                `json:"uncertainty"`
	Conflicts    []string                `json:"conflicts"`
	Evidence     []ViralCreativeEvidence `json:"evidence,omitempty"`
}

type ViralCreativeReviewPlan struct {
	Inputs *ViralScriptInputs `json:"inputs"`
	Script ViralScript        `json:"script"`
}

func viralStyledMedium(brief *ViralCreativeBrief) bool {
	return brief != nil && brief.Medium != "live-action" && brief.Medium != "unknown"
}

// normalizeViralCreativeBrief absorbs common model translations while keeping
// the persisted contract limited to the canonical medium enum. Unknown values
// stay invalid so a new model label cannot silently change the creative mode.
func normalizeViralCreativeBrief(brief *ViralCreativeBrief) {
	if brief == nil {
		return
	}
	value := strings.ToLower(strings.TrimSpace(brief.Medium))
	switch value {
	case "live-action", "live action", "liveaction", "live_action", "真人", "真人实拍", "真人实拍风格", "实拍", "写实", "写实风格", "写实摄影", "真人摄影", "真实摄影", "真实拍摄", "realistic", "realistic style", "photorealistic":
		brief.Medium = "live-action"
	case "animation-2d", "animation 2d", "animation_2d", "2d", "2d animation", "2d 动画", "二维", "二维动画", "二维动漫", "二维卡通":
		brief.Medium = "animation-2d"
	case "animation-3d", "animation 3d", "animation_3d", "3d", "3d animation", "3d 动画", "三维", "三维动画", "三维动漫":
		brief.Medium = "animation-3d"
	case "stop-motion", "stop motion", "stopmotion", "stop_motion", "定格", "定格动画", "定格摄影", "停格动画", "黏土动画", "粘土动画":
		brief.Medium = "stop-motion"
	case "mixed", "mixed media", "mixed-media", "mixed_media", "混合", "混合媒介", "混合媒体":
		brief.Medium = "mixed"
	case "", "unknown", "未知", "不确定", "无法判断", "无法确认":
		brief.Medium = "unknown"
	}
}

const viralCreativeSchema = `"creativeBrief":{"version":1,"genre":"具体题材，不用商业类型代替；抗战与古装穿越分开","era":"年代、地域","world":"世界规则；写实/幻想边界","medium":"live-action|animation-2d|animation-3d|stop-motion|mixed|unknown","visualStyle":"色调、对比、材质、镜头质感","artDirection":"服装、道具、建筑、布景","characters":"人物关系与动机，不猜真实身份","performance":"表演幅度与动作节奏","sound":"对白口吻、环境声与音乐语言","preserve":["必须保留的特征"],"adapt":["可以改变的元素"],"uncertainty":["不能确认的特征"],"conflicts":["明确互斥且需要用户决定的要求"],"evidence":[{"video":1,"start":0,"end":2,"observation":"此区间实际可见/可听的依据","confidence":"high|medium|low"}]}`

const viralCreativeRule = `创作要求优先级：用户明确修改 > 已确认创作方向 > 有时间依据的参考视频特征 > 所选类型方法 > 通用建议。类型是内容目的，题材/年代是故事世界，medium 是表现媒介，三者不能互相替代。短剧的快捷风格只是叙事起点，不得把抗战改成古装穿越或把动画改成真人。非同款参考只借鉴视觉与叙事机制，不复制人物身份、台词、品牌或具体剧情。逐镜落实服化道、环境、人物关系、声音和保留项；按媒介决定材质和运动方式。类型卡中的灯光、景深、机位、节奏是可选手法，不能覆盖用户或参考。只有确实互斥的时代/商品/媒介要求才列 conflicts，不能擅自加入穿越来圆场。未知特征写 uncertainty，禁止伪造观察依据。`

func validateViralCreativeBrief(brief *ViralCreativeBrief) error {
	if brief == nil {
		return nil
	}
	if brief.Version != 1 {
		return BadAuthRequest("创作方向版本无效，请重新分析")
	}
	switch brief.Medium {
	case "live-action", "animation-2d", "animation-3d", "stop-motion", "mixed", "unknown":
	default:
		return BadAuthRequest("请选择有效的画面媒介")
	}
	for _, value := range []string{brief.Genre, brief.Era, brief.World, brief.VisualStyle, brief.ArtDirection, brief.Characters, brief.Performance, brief.Sound} {
		if utf8.RuneCountInString(value) > 600 {
			return BadAuthRequest("每项创作方向最多 600 字")
		}
	}
	for _, values := range [][]string{brief.Preserve, brief.Adapt, brief.Uncertainty, brief.Conflicts} {
		if len(values) > 12 {
			return BadAuthRequest("每类创作约束最多 12 条")
		}
		for _, value := range values {
			if utf8.RuneCountInString(value) > 600 {
				return BadAuthRequest("每条创作约束最多 600 字")
			}
		}
	}
	if len(brief.Evidence) > 24 {
		return BadAuthRequest("参考依据过多")
	}
	for _, evidence := range brief.Evidence {
		if evidence.Video < 1 || math.IsNaN(evidence.Start) || math.IsNaN(evidence.End) || math.IsInf(evidence.Start, 0) || math.IsInf(evidence.End, 0) || evidence.Start < 0 || evidence.End <= evidence.Start || strings.TrimSpace(evidence.Observation) == "" || utf8.RuneCountInString(evidence.Observation) > 600 {
			return BadAuthRequest("参考依据缺少有效时间段或观察内容")
		}
		if evidence.Confidence != "high" && evidence.Confidence != "medium" && evidence.Confidence != "low" {
			return BadAuthRequest("参考依据置信度无效")
		}
	}
	return nil
}

func validateViralReferenceBrief(brief *ViralCreativeBrief, videos []VideoReplicationVideoAnalysis) error {
	if err := validateViralCreativeBrief(brief); err != nil {
		return err
	}
	switch {
	case brief == nil:
		return BadAuthRequest("模型未返回参考片的题材与画风档案，请重新识别")
	case strings.TrimSpace(brief.Genre) == "" || brief.Medium == "unknown" || strings.TrimSpace(brief.VisualStyle) == "":
		return BadAuthRequest("参考片的题材、画面媒介或视觉风格仍不明确，请选取风格明显的代表片段后重新识别")
	case len(brief.Evidence) == 0:
		return BadAuthRequest("参考片分析缺少带时间的画面依据，请重新识别")
	}
	for _, evidence := range brief.Evidence {
		if evidence.Video > len(videos) || evidence.End > float64(videos[evidence.Video-1].DurationMs)/1000+0.1 {
			return BadAuthRequest("参考视频分析包含超出原片的时间依据，请重新分析")
		}
	}
	return nil
}

func viralCreativeText(brief *ViralCreativeBrief) string {
	if brief == nil {
		return ""
	}
	// Evidence is kept in the planning/review contract; generation needs compact
	// directions, not a second copy of the source video timeline.
	copy := *brief
	copy.Evidence = nil
	raw, _ := json.Marshal(copy)
	return "\n【全片创作方向，各段均继承】" + string(raw) + "\n仅执行已确定的画面；参考中的品牌与人物身份不移入新片。"
}

func viralCreativeMatches(a, b *ViralCreativeBrief) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func viralCreativeReady(brief *ViralCreativeBrief, resolution string) error {
	normalizeViralCreativeBrief(brief)
	if err := validateViralCreativeBrief(brief); err != nil {
		return err
	}
	if brief != nil && len(brief.Conflicts) > 0 && strings.TrimSpace(resolution) == "" {
		return BadAuthRequest("创作要求存在冲突：" + strings.Join(brief.Conflicts, "；") + "。请在创作方向中说明如何处理，再生成脚本")
	}
	return nil
}

func viralCreativeRecognitionPrompt(options *ViralPlanOptions, reference *ViralCreativeBrief) string {
	raw, _ := json.Marshal(map[string]any{"reference": reference, "userDirection": options.CreativeBrief, "userBrief": options.Supplement, "dramaStyle": options.DramaStyle, "videoStyle": options.VideoStyle})
	prompt := "\n在根对象同时输出 " + viralCreativeSchema + "。这是新片的创作方向。" + viralCreativeRule + "\n已分析的参考与用户要求：" + string(raw) + "\n没有参考时 evidence 留空；有参考时只能沿用提供的证据，不编造时间段。历史写实题材与明确现代商品冲突时说明冲突；用户已明确戏中戏、现代拍摄现场或幻想设定时按该设定执行。"
	if options.Mode == "studio" {
		prompt += `
在根对象同时输出 "suggestedConflictResolution"（字符串）。有 conflicts 时，结合上传的商品、人物素材、参考片及用户明确要求，给出一条可直接用于写脚本的处理方案，说明保留与调整的内容。方案必须与新片的题材、年代和画面媒介一致，覆盖列出的冲突，优先保留用户明确指定的设定。涉及武侠、古风、科幻、末日、修仙、抽象、短剧或反转题材时，把商品自然融入剧情转折或破局节点，不要默认在开场第 1 秒就静态展示商品。直接给方案，不复述冲突、不要求用户选择、不凭空加入穿越等剧情。最多 450 字。没有冲突时返回空字符串。`
	}
	return prompt
}

func viralCreativeSegmentAlignment(script ViralScript, start, end int) string {
	if len(script.Alignment) == 0 {
		return ""
	}
	return fmt.Sprintf("\n【参考继承】本段 %d–%d 秒只执行本段镜头，以下对应表用于核对时代、画风和镜头语言，不重演其他时间段：%s", start, end, strings.Join(script.Alignment, "；"))
}
