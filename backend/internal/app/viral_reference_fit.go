package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"yingce/backend/internal/model"
)

func viralReferenceLayout(plan []map[string]string) string {
	raw, _ := json.Marshal(plan)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func viralMapPromptImages(text string, mapping map[int]string) string {
	return viralImageMention.ReplaceAllStringFunc(text, func(token string) string {
		index, _ := strconv.Atoi(strings.TrimPrefix(token, "@图片"))
		if target := mapping[index]; target != "" {
			return target
		}
		return token
	})
}

func viralFitImageReferences(images []model.VideoReplicationAsset, analysis *ViralPlanAnalysis, maxImages, totalLimit, other int) ([]map[string]string, map[int]string, error) {
	limit := maxImages
	if totalLimit > 0 {
		limit = min(limit, totalLimit-other)
	}
	if limit < 1 {
		return nil, nil, BadAuthRequest("当前模型的素材容量不足以同时保留商品图、参考视频和音色")
	}
	descriptions := map[string]string{}
	if analysis != nil {
		for _, material := range analysis.Materials {
			descriptions[material.ResourceID] = material.Description
		}
	}
	refs := make([]map[string]string, 0, len(images))
	for i, image := range images {
		category := "protected"
		// Only positively identified product angle photos can share a sheet.
		// People, scenes, packaging and unknown materials remain separate.
		description := descriptions[image.ResourceID]
		if i > 0 && image.Category == model.VideoReplicationAssetProductImage && strings.HasPrefix(description, "【商品】") && !strings.Contains(description, "包装") && !strings.Contains(description, "参数") && !strings.Contains(description, "文字") {
			category = model.VideoReplicationAssetProductImage
		}
		refs = append(refs, map[string]string{"resourceId": image.ResourceID, "assetId": image.ID, "category": category, "primary": strconv.FormatBool(i == 0)})
	}
	plan := videoReplicationPackReferences(refs, limit)
	if len(plan) > 0 && plan[0]["referenceCapacityError"] != "" {
		return nil, nil, BadAuthRequest(plan[0]["referenceCapacityError"])
	}
	mapping := map[int]string{}
	for newIndex, ref := range plan {
		for tile, id := range videoReplicationReferenceSources(ref, "ResourceIds") {
			for oldIndex, image := range images {
				if image.ResourceID == id {
					label := fmt.Sprintf("@图片%d", newIndex+1)
					if ref["sheetResourceIds"] != "" {
						label += fmt.Sprintf("的第%d格", tile+1)
					}
					mapping[oldIndex+1] = label
				}
			}
		}
	}
	return plan, mapping, nil
}

func viralRemapScriptImages(script ViralScript, mapping map[int]string) ViralScript {
	// Marshal into a detached execution copy, remapping every textual field
	// including director/product facts without mutating the saved draft.
	raw, _ := json.Marshal(script)
	remapped := viralMapPromptImages(string(raw), mapping)
	var result ViralScript
	if json.Unmarshal([]byte(remapped), &result) == nil {
		return result
	}
	return script
}

func viralRemapExecutionInputs(inputs *ViralScriptInputs, mapping map[int]string) *ViralScriptInputs {
	result := *inputs
	result.ConflictResolution = viralMapPromptImages(inputs.ConflictResolution, mapping)
	if inputs.CreativeBrief != nil {
		data, _ := json.Marshal(inputs.CreativeBrief)
		var brief ViralCreativeBrief
		if json.Unmarshal([]byte(viralMapPromptImages(string(data), mapping)), &brief) == nil {
			result.CreativeBrief = &brief
		}
	}
	return &result
}

func viralReferencePlanImages(plan []map[string]string, original []model.VideoReplicationAsset) []model.VideoReplicationAsset {
	images := make([]model.VideoReplicationAsset, 0, len(plan))
	for _, ref := range plan {
		var image model.VideoReplicationAsset
		ids := videoReplicationReferenceSources(ref, "ResourceIds")
		for _, candidate := range original {
			if len(ids) > 0 && candidate.ResourceID == ids[0] {
				image = candidate
				break
			}
		}
		image.ResourceID = ref["resourceId"]
		images = append(images, image)
	}
	return images
}
