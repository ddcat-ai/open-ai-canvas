package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
	"yingce/backend/internal/model"
)

func videoReplicationPreparedReferences(videoType string, params VideoReplicationParameters, assets []model.VideoReplicationAsset, mentions []VideoReplicationMention) ([]map[string]string, error) {
	referenceParams, err := videoReplicationProductLockReferenceParams(videoType, params, assets)
	if err != nil {
		return nil, err
	}
	refs := videoReplicationReferences(videoType, referenceParams, assets, mentions)
	return refs, videoReplicationValidateReferences(videoType, assets, refs)
}

// Reserve the original clip and uploaded/generated voice before allocating images.
func videoReplicationImageSlots(params VideoReplicationParameters, assets []model.VideoReplicationAsset) int {
	limit := params.MaxReferenceImages
	if params.MaxReferenceTotal <= 0 {
		return limit
	}
	reserved := 0
	if videoReplicationEditMode(params) {
		reserved++
	}
	if params.GenerateAudio && params.AudioMode != "mute" && params.MaxReferenceAudios > 0 {
		reserved += max(1, len(videoReplicationVoiceAudios(assets, videoReplicationMaxVoiceAudios)))
	}
	return min(limit, max(0, params.MaxReferenceTotal-reserved))
}

func videoReplicationReferenceSources(ref map[string]string, key string) []string {
	var ids []string
	if json.Unmarshal([]byte(ref["sheet"+key]), &ids) == nil && len(ids) > 0 {
		return ids
	}
	if id := ref[strings.ToLower(key[:1])+key[1:len(key)-1]]; id != "" {
		return []string{id}
	}
	return nil
}

// Only combine additional views of the same subject category. Primary identity,
// product facts/packaging, and unrelated categories remain separate references.
func videoReplicationPackReferences(refs []map[string]string, limit int) []map[string]string {
	out := append([]map[string]string(nil), refs...)
	// 即使历史素材没有标记主图，也保留排序后的第一张作为独立的主体参考。
	anchor := make(map[string]bool)
	for _, ref := range out {
		if ref["primary"] == "true" {
			anchor[ref["category"]] = true
		}
	}
	for i, ref := range out {
		category := ref["category"]
		if !anchor[category] && (category == model.VideoReplicationAssetProductImage || category == model.VideoReplicationAssetApparelImage) {
			anchor[category] = true
			copyRef := make(map[string]string, len(ref)+1)
			for k, v := range ref {
				copyRef[k] = v
			}
			copyRef["primary"] = "true"
			out[i] = copyRef
		}
	}
	for len(out) > limit && limit > 0 {
		merged := false
		for i := len(out) - 1; i >= 0 && !merged; i-- {
			category := out[i]["category"]
			if out[i]["primary"] == "true" || (category != model.VideoReplicationAssetProductImage && category != model.VideoReplicationAssetApparelImage) {
				continue
			}
			for j := i - 1; j >= 0; j-- {
				if out[j]["category"] != category || out[j]["primary"] == "true" {
					continue
				}
				resourceIDs := append(videoReplicationReferenceSources(out[j], "ResourceIds"), videoReplicationReferenceSources(out[i], "ResourceIds")...)
				if len(resourceIDs) > 4 {
					continue
				}
				assetIDs := append(videoReplicationReferenceSources(out[j], "AssetIds"), videoReplicationReferenceSources(out[i], "AssetIds")...)
				copyRef := map[string]string{}
				for key, value := range out[j] {
					copyRef[key] = value
				}
				rawResources, _ := json.Marshal(resourceIDs)
				rawAssets, _ := json.Marshal(assetIDs)
				copyRef["sheetResourceIds"], copyRef["sheetAssetIds"] = string(rawResources), string(rawAssets)
				copyRef["label"] = "同一替换对象的补充角度资料图"
				out[j] = copyRef
				out = append(out[:i], out[i+1:]...)
				merged = true
				break
			}
		}
		if !merged {
			break
		}
	}
	if len(out) > limit && len(out) > 0 {
		copyRef := map[string]string{}
		for k, v := range out[0] {
			copyRef[k] = v
		}
		copyRef["referenceCapacityError"] = fmt.Sprintf("当前模型参考图名额不足：扣除原片和音色后可使用 %d 张图片，保留全部人物、主图、包装和细节至少需要 %d 张；请更换支持更多素材的模型", limit, len(out))
		out[0] = copyRef
	}
	return out
}

func (s *Service) materializeVideoReplicationReferenceSheets(userID string, refs []map[string]string) ([]map[string]string, error) {
	out := make([]map[string]string, len(refs))
	for i, ref := range refs {
		copyRef := map[string]string{}
		for key, value := range ref {
			copyRef[key] = value
		}
		out[i] = copyRef
		if ref["sheetResourceIds"] == "" {
			continue
		}
		ids := videoReplicationReferenceSources(ref, "ResourceIds")
		identity := "video-replication-reference-sheet:v1:" + ref["category"] + ":" + strings.Join(ids, ",")
		cached, cacheErr := s.resourceForUploadKey(userID, normalizedResourceUploadKey([]string{identity}))
		if cacheErr != nil {
			return nil, cacheErr
		}
		if cached != nil {
			if cached.Status != model.ResourceStatusReady {
				return nil, resourceUploadInProgress()
			}
			copyRef["resourceId"] = cached.ID
			continue
		}
		const tile = 1024
		width, height := tile*2, tile*((len(ids)+1)/2)
		sheet := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		for panel, id := range ids {
			err := s.withVideoReplicationResourceFile(userID, id, videoReplicationMaxImageBytes, func(resource *model.Resource, path string) error {
				if resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
					return BadAuthRequest("补充角度图不可用，请重新上传")
				}
				f, err := os.Open(path)
				if err != nil {
					return err
				}
				defer f.Close()
				config, _, err := image.DecodeConfig(f)
				if err != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > 100_000_000 {
					return BadAuthRequest("补充角度图尺寸无效或过大")
				}
				if int64(config.Width)*int64(config.Height) > 24_000_000 {
					// Keep common 48 MP uploads intact; decode only a bounded local
					// derivative in the API process instead of allocating a 48 MP RGBA.
					if err := f.Close(); err != nil {
						return err
					}
					bin, err := renderFfmpegBinary()
					if err != nil {
						return err
					}
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel()
					preview := filepath.Join(filepath.Dir(path), "reference-preview.jpg")
					command := exec.CommandContext(ctx, bin, "-nostdin", "-loglevel", "error", "-threads", "1", "-i", path, "-vf", "scale=2048:2048:force_original_aspect_ratio=decrease", "-frames:v", "1", "-threads", "1", "-q:v", "2", "-y", preview)
					if output, err := command.CombinedOutput(); err != nil {
						return fmt.Errorf("角度图缩放失败：%s", clipText(strings.TrimSpace(string(output)), 200))
					}
					f, err = os.Open(preview)
					if err != nil {
						return err
					}
					defer f.Close()
					config, _, err = image.DecodeConfig(f)
					if err != nil {
						return err
					}
				}
				if _, err := f.Seek(0, 0); err != nil {
					return err
				}
				img, _, err := image.Decode(f)
				if err != nil {
					return err
				}
				w, h := config.Width, config.Height
				if w > tile-32 || h > tile-64 {
					if w*(tile-64) > h*(tile-32) {
						h, w = h*(tile-32)/w, tile-32
					} else {
						w, h = w*(tile-64)/h, tile-64
					}
				}
				x, y := panel%2*tile+(tile-w)/2, panel/2*tile+48+(tile-64-h)/2
				xdraw.CatmullRom.Scale(sheet, image.Rect(x, y, x+max(w, 1), y+max(h, 1)), img, img.Bounds(), draw.Over, nil)
				drawer := font.Drawer{Dst: sheet, Src: image.NewUniform(color.Black), Face: basicfont.Face7x13, Dot: fixed.P(panel%2*tile+20, panel/2*tile+28)}
				drawer.DrawString(fmt.Sprintf("REFERENCE VIEW %d", panel+1))
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		dir, err := os.MkdirTemp("", "yingce-reference-sheet-")
		if err != nil {
			return nil, err
		}
		path := filepath.Join(dir, "reference-views.png")
		f, err := os.Create(path)
		if err == nil {
			err = png.Encode(f, sheet)
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
		}
		if err != nil {
			os.RemoveAll(dir)
			return nil, err
		}
		resource, err := s.saveVideoReplicationFile(userID, path, "补充角度资料.png", "image", width, height, 0, identity)
		os.RemoveAll(dir)
		if err != nil {
			return nil, err
		}
		copyRef["resourceId"] = resource.ID
	}
	return out, nil
}

func videoReplicationReferenceSheetRule(refs []map[string]string) string {
	parts := []string{}
	for i, ref := range refs {
		if ref["sheetResourceIds"] != "" {
			parts = append(parts, fmt.Sprintf("@图片%d 是同一替换对象的补充角度资料，按格内 REFERENCE VIEW 编号识别不同视角；合并理解外形和细节，只还原原片对应的一件对象，不生成拼图、边框、编号或多件复制品。", i+1))
		}
	}
	return strings.Join(parts, "\n")
}
