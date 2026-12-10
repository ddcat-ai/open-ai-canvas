package app

import (
	"context"
	"fmt"
	"slices"

	"yingce/backend/internal/model"
	"yingce/backend/internal/workbench"
)

func viralTaskReferences(images, voices, videos []model.VideoReplicationAsset) []workbench.TaskReference {
	refs := make([]workbench.TaskReference, 0, len(images)+len(voices)+len(videos))
	for _, group := range []struct {
		kind   string
		assets []model.VideoReplicationAsset
	}{{"image", images}, {"audio", voices}, {"video", videos}} {
		for _, asset := range group.assets {
			refs = append(refs, workbench.TaskReference{ResourceID: asset.ResourceID, Kind: group.kind, Role: "reference"})
		}
	}
	return refs
}

// Frames must be explicitly selected from this analysis; arbitrary resource IDs
// cannot be smuggled in as style references. Video clips use the analyzed trim.
func (s *Service) viralGenerationReferenceMedia(ctx context.Context, draft *model.VideoReplicationProject, analysis VideoReplicationAnalysis, assets []model.VideoReplicationAsset, profile *VideoCapabilityConfig, imageCount int, readOnly ...bool) (frames, videos []model.VideoReplicationAsset, binding string, err error) {
	p := videoReplicationParameters(draft)
	for _, asset := range assets {
		if asset.Category == model.VideoReplicationAssetReferenceVideo {
			videos = append(videos, asset)
		}
	}
	if len(videos) == 0 {
		return nil, nil, "", nil
	}
	// Older analyses may have been persisted before model medium aliases were
	// normalized. Normalize at this boundary before enforcing the enum contract.
	normalizeViralCreativeBrief(analysis.Summary.CreativeBrief)
	if err = validateViralReferenceBrief(analysis.Summary.CreativeBrief, analysis.Videos); err != nil {
		return
	}
	if p.Viral.ReferenceDelivery == "frames" {
		selected := p.Viral.ReferenceFrameIDs
		if len(selected) == 0 {
			return nil, nil, "", BadAuthRequest("请在参考视频分析中选择用于生成的风格帧")
		}
		available := map[string]VideoReplicationSourceShot{}
		for _, video := range analysis.Videos {
			for _, shot := range video.Shots {
				if shot.KeyframeResourceID != "" {
					available[shot.KeyframeResourceID] = shot
				}
			}
		}
		seen := map[string]bool{}
		for _, id := range selected {
			shot, ok := available[id]
			if !ok || seen[id] {
				return nil, nil, "", BadAuthRequest("风格帧不属于当前分析或重复，请重新选择")
			}
			seen[id] = true
			frames = append(frames, model.VideoReplicationAsset{ResourceID: id, Category: model.VideoReplicationAssetProductImage})
			binding += fmt.Sprintf("\n@图片%d 是原片 %.1f–%.1f 秒的风格帧，只继承媒介、布景、色彩和服化道；不复制原人物身份、品牌、字幕或旧商品。", imageCount+len(frames), float64(shot.StartMs)/1000, float64(shot.EndMs)/1000)
		}
		return frames, nil, binding, nil
	}
	if profile == nil || profile.References.MaxVideos < len(videos) || !slices.Contains(profile.Operations, "reference_to_video") {
		return nil, nil, "", BadAuthRequest("当前模型不支持参考视频输入，请在参考分析中选择风格帧，或切换支持视频参考的模型")
	}
	for i := range videos {
		asset := &videos[i]
		if i == 0 && videoReplicationTrimmed(p) {
			if len(readOnly) > 0 && readOnly[0] {
				end := p.TrimEndMs
				if end == 0 {
					end = asset.DurationMs
				}
				if end <= p.TrimStartMs || end > asset.DurationMs {
					return nil, nil, "", BadAuthRequest("参考视频裁剪范围已失效，请重新分析")
				}
				asset.DurationMs = end - p.TrimStartMs
			} else {
				err = s.withVideoReplicationResourceFile(draft.UserID, asset.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
					probe, e := probeVideoReplicationFile(ctx, path)
					if e != nil {
						return e
					}
					end := p.TrimEndMs
					if end == 0 {
						end = probe.DurationMs
					}
					if end <= p.TrimStartMs || end > probe.DurationMs {
						return BadAuthRequest("参考视频裁剪范围已失效，请重新分析")
					}
					bin, e := renderFfmpegBinary()
					if e != nil {
						return e
					}
					clip, e := trimVideoReplicationFile(ctx, bin, path, p.TrimStartMs, end)
					if e != nil {
						return e
					}
					saved, e := s.saveVideoReplicationFile(draft.UserID, clip, "参考视频片段.mp4", "video", probe.Width, probe.Height, end-p.TrimStartMs, fmt.Sprintf("viral-reference:%s:%d:%d", asset.ResourceID, p.TrimStartMs, end))
					if e == nil {
						asset.ResourceID, asset.DurationMs = saved.ID, end-p.TrimStartMs
					}
					return e
				})
				if err != nil {
					return nil, nil, "", err
				}
			}
		}
		if profile.References.MaxVideoDuration > 0 && asset.DurationMs > int64(profile.References.MaxVideoDuration)*1000 {
			return nil, nil, "", BadAuthRequest("参考视频超过模型输入时长，请裁短后重新分析，或改选风格帧")
		}
		binding += fmt.Sprintf("\n@视频%d 为题材、画风、表演和镜头语言参考；以已确认方向为准，商品来自商品图，不复制原片身份、台词、品牌或剧情。", i+1)
	}
	return nil, videos, binding, nil
}
