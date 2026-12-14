package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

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

func viralUsageBinding(p VideoReplicationParameters, analysis VideoReplicationAnalysis) string {
	if p.Viral == nil || analysis.Viral == nil {
		return ""
	}
	in := analysis.Viral.Insight
	if p.Viral.Insight != nil {
		in = *p.Viral.Insight
	}
	var steps []string
	for _, s := range in.UsageSteps {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "【可见】") || strings.HasPrefix(s, "【用户】") || (p.Viral.Insight != nil && s != "" && !strings.HasPrefix(s, "【")) {
			steps = append(steps, videoReplicationClipRunes(strings.ReplaceAll(strings.ReplaceAll(s, "@", ""), "＠", ""), 80))
			if len(steps) == 4 {
				break
			}
		}
	}
	if len(steps) == 0 && in.Name == "" && in.Identity == "" && in.Category == "" && len(analysis.Viral.Materials) == 0 {
		return ""
	}
	rule := "\n商品出现时保留实物开口与连接点，按真实接触、承重及重力运动，软材质不可刚性直立，禁止悬浮穿模。"
	if strings.ContainsAny(in.Name+in.Identity+in.Category+strings.Join(steps, ""), "挂钩吊") {
		rule += "仅在确有开口挂钩时，从实物豁口挂入，支撑物在钩内承重，放手后软绳自然下垂摆动，换镜保持挂点；未挂时由手托住或平放。"
	}
	if len(steps) > 0 {
		rule += "仅约束本段涉及的使用动作，不提前出场；原片时间不作成片时间或字幕。操作依据：" + strings.Join(steps, "；")
	}
	return rule
}

// Frames must be explicitly selected from this analysis; arbitrary resource IDs
// cannot be smuggled in as style references. Video clips use the analyzed trim.
func (s *Service) viralGenerationReferenceMedia(ctx context.Context, draft *model.VideoReplicationProject, analysis VideoReplicationAnalysis, assets []model.VideoReplicationAsset, profile *VideoCapabilityConfig, imageCount int, readOnly ...bool) (frames, videos []model.VideoReplicationAsset, binding string, err error) {
	p := videoReplicationParameters(draft)
	usage := viralUsageBinding(p, analysis)
	for _, asset := range assets {
		if asset.Category == model.VideoReplicationAssetReferenceVideo {
			videos = append(videos, asset)
		}
	}
	if len(videos) == 0 {
		return nil, nil, usage, nil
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
		return frames, nil, binding + usage, nil
	}
	if profile == nil || profile.References.MaxVideos < len(videos) || !slices.Contains(profile.Operations, "reference_to_video") {
		return nil, nil, "", BadAuthRequest("当前模型不支持参考视频输入，请在参考分析中选择风格帧，或切换支持视频参考的模型")
	}
	for i := range videos {
		asset := &videos[i]
		limitMs := int64(profile.References.MaxVideoDuration) * 1000
		if limitMs > 0 {
			duration := asset.DurationMs
			if i == 0 && videoReplicationTrimmed(p) {
				duration = p.TrimEndMs - p.TrimStartMs
			}
			if duration > limitMs {
				// The picker tolerates 50 ms of container/frame rounding. Send a real bounded clip.
				if i != 0 || duration-limitMs > 50 {
					return nil, nil, "", BadAuthRequest(fmt.Sprintf("参考视频输入上限为 %d 秒，请裁短后重新分析，或改选风格帧", limitMs/1000))
				}
				p.TrimEndMs = p.TrimStartMs + limitMs
			}
		}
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
					measured, e := probeVideoReplicationFile(ctx, clip)
					if e != nil {
						return e
					}
					if limitMs > 0 && measured.DurationMs > limitMs {
						end -= measured.DurationMs - limitMs + 50
						if end <= p.TrimStartMs {
							return BadAuthRequest("参考视频裁剪范围无效")
						}
						clip, e = trimVideoReplicationFile(ctx, bin, path, p.TrimStartMs, end)
						if e != nil {
							return e
						}
						measured, e = probeVideoReplicationFile(ctx, clip)
						if e != nil {
							return e
						}
					}
					if measured.DurationMs <= 0 || (limitMs > 0 && measured.DurationMs > limitMs) {
						return BadAuthRequest("参考片段实测时长不符合当前模型限制，请缩短片段")
					}
					saved, e := s.saveVideoReplicationFile(draft.UserID, clip, "参考视频片段.mp4", "video", measured.Width, measured.Height, measured.DurationMs, fmt.Sprintf("viral-reference:%s:%d:%d", asset.ResourceID, p.TrimStartMs, end))
					if e == nil {
						asset.ResourceID, asset.DurationMs = saved.ID, measured.DurationMs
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
		binding += fmt.Sprintf("\n@视频%d 中与商品图同款且结构吻合的演示按操作依据复现接合方向、动作次序和受力变化，其他仅作镜头语言参考；以已确认方向为准，商品来自商品图，不复制原片身份、台词、品牌或剧情。", i+1)
	}
	return nil, videos, binding + usage, nil
}
