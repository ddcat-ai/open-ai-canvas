package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func validateViralDramaStyle(options *ViralPlanOptions, submitting bool) error {
	if options == nil {
		return nil
	}
	if options.Format != viraldirector.DramaCommerceFormat {
		if options.DramaStyle != "" {
			return BadAuthRequest("剧情风格仅用于短剧带货，请重新选择创作类型")
		}
		return nil
	}
	if options.DramaStyle == "" || options.DramaStyle == "reference" || options.DramaStyle == "custom" {
		return nil // Genre can be resolved from the reference or an explicit brief.
	}
	if _, ok := viraldirector.FindDramaStyle(options.DramaStyle); !ok {
		return BadAuthRequest("请先选择一种短剧带货剧情风格")
	}
	return nil
}

func validateViralDramaAssets(options *ViralPlanOptions, assets []model.VideoReplicationAsset) error {
	if options == nil || options.Format != viraldirector.DramaCommerceFormat {
		return nil
	}
	if options.DramaStyle == "reference" {
		for _, asset := range assets {
			if asset.Category == model.VideoReplicationAssetReferenceVideo {
				return nil
			}
		}
		return BadAuthRequest("请添加用于识别题材和画风的参考视频，或改用自定题材")
	}
	if options.DramaStyle == "custom" && options.Supplement == "" && (options.CreativeBrief == nil || options.CreativeBrief.Genre == "") {
		return BadAuthRequest("请在创作要求中写明题材，例如抗战、民国谍战或科幻")
	}
	return nil
}

// Send the actual form choices as data, including during visual recognition.
// This separates story style from videoStyle (lighting/texture).
func viralDramaBrief(params VideoReplicationParameters) map[string]any {
	if params.Viral == nil || params.Viral.Format != viraldirector.DramaCommerceFormat {
		return nil
	}
	styleID, styleLabel := viralDramaStyleLabel(params.Viral.DramaStyle)
	return map[string]any{
		"创作类型": "短剧带货", "剧情风格ID": styleID, "剧情风格": styleLabel,
		"商品名称": params.ProductName, "视频模型": firstNonEmpty(params.ModelLabel, params.Model),
		"目标时长秒": params.TargetSeconds, "画面比例": params.Ratio, "清晰度": params.Resolution,
		"生成声音": params.GenerateAudio, "策划参数": params.Viral,
	}
}

// Keep the two non-preset entry points explicit in every planning and
// generation request. An empty label makes "reference" look unfinished and
// lets the model invent a preset such as 古装穿越.
func viralDramaStyleLabel(id string) (string, string) {
	switch id {
	case "reference":
		return id, "从参考识别"
	case "custom":
		return id, "自定题材"
	}
	style, ok := viraldirector.FindDramaStyle(id)
	if !ok {
		return id, ""
	}
	return style.ID, style.Label
}

func (s *Service) viralDramaRecognitionContext(params VideoReplicationParameters) string {
	brief := viralDramaBrief(params)
	if brief == nil {
		return ""
	}
	raw, _ := json.Marshal(brief)
	return "\n【短剧带货需求数据】\n" + string(raw) +
		"\n按用户要求与参考确定题材，快捷风格只约束叙事机制，不得替换年代或画风。先独立识别商品事实与模特形象，再在 insight.scenarios 给出 3 条适合该商品的短剧情节建议，每条包含人物关系、冲突与商品介入动作；建议不当成图片事实。商品名称仅用于确认主体，不证明功效。" +
		videoScriptKnowledgeSystem(s.videoScriptKnowledgeFor(params, params.Viral.Format))
}

func viralDramaBatchMatches(inputs *ViralScriptInputs, options *ViralPlanOptions) bool {
	if options == nil {
		return inputs == nil || inputs.Format != viraldirector.DramaCommerceFormat
	}
	if options.Format != viraldirector.DramaCommerceFormat && (inputs == nil || inputs.Format != viraldirector.DramaCommerceFormat) {
		return true
	}
	return inputs != nil && inputs.Format == options.Format && inputs.DramaStyle == options.DramaStyle
}

func viralDramaDeliveryInstructions(inputs *ViralScriptInputs) string {
	if inputs == nil || inputs.Format != viraldirector.DramaCommerceFormat {
		return ""
	}
	if inputs.DramaStyle == "reference" {
		return "\n短剧带货，剧情风格为「从参考识别」：严格执行已确认创作方向中的题材、年代、媒介、视觉风格、服化道与人物关系；参考片只提供叙事机制和镜头语言，不得擅自改成古装、穿越或其他未确认题材。商品外观来自参考图，模特身份跨镜头一致；不增加新情节或把对话改为广告播报。" + viraldirector.DramaCommerceExecution()
	}
	style, ok := viraldirector.FindDramaStyle(inputs.DramaStyle)
	if !ok {
		if inputs.DramaStyle == "custom" {
			return "\n短剧带货，剧情题材按已确认创作方向执行：严格落实题材、年代、媒介、视觉风格、服化道与人物关系；商品外观来自参考图，模特身份跨镜头一致；不增加新情节或把对话改为广告播报。" + viraldirector.DramaCommerceExecution()
		}
		return viraldirector.DramaCommerceExecution()
	}
	return "\n短剧带货，剧情风格「" + style.Label + "」。严格执行本段已策划的角色关系、冲突与商品动作，商品外观来自参考图，模特身份跨镜头一致；不增加新情节或把对话改为广告播报。" + viraldirector.DramaCommerceExecution()
}

// Compile saved character references against the actual provider image order
// for every segment, including segments that begin after the opening shot.
func viralDramaIdentityBindings(inputs *ViralScriptInputs, materials []ViralMaterialAnalysis, images []model.VideoReplicationAsset) string {
	if inputs == nil || inputs.Format != viraldirector.DramaCommerceFormat {
		return ""
	}
	descriptions := make(map[string]string, len(materials))
	for _, material := range materials {
		descriptions[material.ResourceID] = material.Description
	}
	lines := []string{"以下人物身份在全片及所有生成片段中固定；只执行本段镜头，不重演其他片段。"}
	for index, image := range images {
		description := strings.TrimSpace(descriptions[image.ResourceID])
		tagEnd := strings.Index(description, "】")
		if tagEnd < 0 || !strings.Contains(description[:tagEnd], "人物") {
			continue
		}
		lines = append(lines, fmt.Sprintf("角色参考 @图片%d：%s。以该图锁定脸型、五官比例、发际线和辨识点；保持同一角色，禁止与其他角色换脸。衣服、鞋、发型及配饰沿用参考，只有剧本明确的状态变化可以更新造型，脸保持不变。", index+1, videoReplicationClipRunes(description, 400)))
	}
	return "\n\n## 全片人物与造型连续性\n" + strings.Join(lines, "\n")
}
