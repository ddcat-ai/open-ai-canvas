// 生成输入媒体的准备：把画布上的资源引用转换成供应商可读取的形式（签名 URL 或 data URL）。
//
// 供应商能读取公网地址时优先给签名 URL；不能时才内联为 data URL，避免请求体过大。
// 看图（imageOnly）必然内联，超过模型的单张图片上限时先压缩，见 text_model_image_compression.go。

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type compressedReferenceURLCacheEntry struct {
	ObjectKey string
	MIMEType  string
	Bytes     int64
	Width     int
	Height    int
}

var compressedReferenceURLCache sync.Map

func (s *Service) hydrateGenerationMedia(userID string, input *canvasGenerationInput, policy providerMediaHydrationPolicy) error {
	settings, err := input.parsedSettings()
	if err != nil {
		return fmt.Errorf("读取生成媒体 metadata 失败：%w", err)
	}
	groups := [][]providerMedia{input.ReferenceImages, input.ReferenceVideos, input.ReferenceAudios}
	for groupIndex, group := range groups {
		mediaPolicy := policy
		// 识图规划与 Agent 看图都发送归属校验后的实际像素，避免供应商无法读取签名 URL。
		// 视频、音频及其他普通生成任务保留原来的协议策略。
		inlineVision := input.Mode == "text" && ((input.AgentRequests != nil && input.AgentRequests.Canonical != nil) || settings.Edit == "layer-planning")
		if groupIndex == 0 && inlineVision {
			mediaPolicy = providerMediaHydrationPolicy{imageOnly: true}
			if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
				limits := input.Config.CapabilityConfig.Text.References
				if len(group) > limits.MaxImages {
					return errors.New("参考图片数量超过当前模型限制")
				}
				mediaPolicy.maxBytes = limits.MaxImageBytes
			}
		}
		// Agent vision uses its own inline-pixel contract; ordinary generation follows admin policy.
		if !inlineVision && len(group) > 0 {
			mode := []string{input.Config.mediaTransport.Image, input.Config.mediaTransport.Video, input.Config.mediaTransport.Audio}[groupIndex]
			var err error
			mediaPolicy, err = referenceMediaPolicy(mediaPolicy, mode, input.Mask != nil && groupIndex == 0)
			if err != nil {
				return err
			}
			// 普通文本对话带图时，如果原图超过模型单图上限（例如对象存储里的 25MB+ 无损 PNG），
			// 不能把超限公网 URL 直接交给上游，而应读取并自动压缩发送副本到模型上限以内（保留原图不动）。
			if groupIndex == 0 && input.Mode == "text" && input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
				limits := input.Config.CapabilityConfig.Text.References
				if limits.MaxImageBytes > 0 {
					mediaPolicy.maxBytes = limits.MaxImageBytes
					if mediaPolicy.explicitTransport != "url" && !mediaPolicy.requireURL {
						mediaPolicy.compressOversizedImage = true
					}
				}
			}
			// 生图参考图超过模型单图上限（例如 25MB+ 8K 设计稿交给 20MB 上限的 Nano Banana 3）时，
			// 在无蒙版且不强制 URL 交付的场景下自动压缩发送副本（4K 级清晰度，保留原图不动）。
			if groupIndex == 0 && input.Mode == "image" && input.Mask == nil && input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Image != nil {
				limits := input.Config.CapabilityConfig.Image.References
				if limits.MaxImageBytes > 0 {
					mediaPolicy.maxBytes = limits.MaxImageBytes
					if mediaPolicy.explicitTransport != "url" && !mediaPolicy.requireURL {
						mediaPolicy.compressOversizedImage = true
						mediaPolicy.compressMaxEdge = imageModelReferenceMaxEdge
						mediaPolicy.compressQuality = imageModelReferenceQualityProbe
					}
				}
			}
			// 视频参考图超过模型单图上限（例如 20+ MiB 高分图交给 20 MiB 上限的 HappyWan/Seedance）时，
			// 自动压一份 4K 级 <= 上限的副本上传对象存储并交付其公网 URL，保留原图不动。
			if groupIndex == 0 && input.Mode == "video" && input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Video != nil {
				limits := input.Config.CapabilityConfig.Video.References
				if limits.MaxImageBytes > 0 {
					mediaPolicy.maxBytes = limits.MaxImageBytes
					mediaPolicy.compressOversizedImage = true
					mediaPolicy.compressOversizedToURL = mediaPolicy.requireURL || mediaPolicy.preferURL
					mediaPolicy.compressMaxEdge = imageModelReferenceMaxEdge
					mediaPolicy.compressQuality = imageModelReferenceQualityProbe
				}
			}
		}
		for index := range group {
			if err := s.hydrateProviderMedia(userID, &group[index], mediaPolicy); err != nil {
				return err
			}
		}
	}
	if input.Mask != nil {
		return s.hydrateProviderMedia(userID, input.Mask, policy)
	}
	return nil
}

func (s *Service) hydrateProviderMedia(userID string, media *providerMedia, policy providerMediaHydrationPolicy) error {
	if !strings.HasPrefix(media.StorageKey, "resource:") {
		if policy.explicitTransport == "url" {
			value := strings.TrimSpace(media.URL)
			if value == "" || strings.HasPrefix(value, "data:") {
				return errors.New("URL 模式需要已上传素材或公网地址，请先把素材上传到画布")
			}
			if _, err := ValidateOutboundURL(value); err != nil {
				return err
			}
			media.URL = value
			media.DataURL = ""
			return nil
		}
		if policy.forceBase64 {
			if !strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
				return errors.New("Base64 模式需要已上传素材或内嵌数据，请先把外部链接素材上传到画布")
			}
			media.URL = ""
			return nil
		}
		if policy.requireURL && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
			return errors.New("当前 JSON 视频协议的参考素材不能使用内嵌数据，请先上传到对象存储或提供公网素材地址")
		}
		if policy.compressOversizedImage && policy.maxBytes > 0 && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
			media.DataURL = compressImageDataURL(media.DataURL, policy.maxBytes, policy.compressMaxEdge, policy.compressQuality)
		}
		return nil
	}
	resourceID := strings.TrimPrefix(media.StorageKey, "resource:")
	resource, err := s.resourceForUserOrOfficial(userID, resourceID)
	if err != nil {
		return fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	if resource.Status != "ready" {
		return errors.New("任务参考资源尚未上传完成")
	}
	if policy.imageOnly && !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") {
		return errors.New("看图资源不是图片")
	}
	compressOversized := policy.compressOversizedImage &&
		policy.maxBytes > 0 &&
		strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") &&
		resource.Size > policy.maxBytes
	compressToObjectURL := compressOversized && policy.compressOversizedToURL && resourceUsesObjectStorage(resource)
	if compressOversized && policy.compressOversizedToURL && !resourceUsesObjectStorage(resource) {
		// 非对象存储资源无法生成压缩副本的公网 URL，退回原超限校验。
		compressOversized = false
	}
	compressionInputCap := textModelImageCompressionMaxInput
	if !policy.imageOnly && policy.compressMaxEdge > textModelImageMaxEdge {
		compressionInputCap = mediaReferenceCompressionMaxInput
	}
	if policy.imageOnly || compressOversized {
		// 模型声明的单张图片上限不再是准入理由：超限图会在下面被压回上限以内；
		// 只有"上限本身就把硬顶当目标"的模型才在读取前拒绝（见 textModelImageRejectable）。
		if textModelImageRejectable(policy.maxBytes) && resource.Size > compressionInputCap {
			if policy.imageOnly {
				return errors.New(textModelImageOversizedMessage())
			}
			return errors.New("参考图片文件超过当前模型大小限制")
		}
	} else if policy.maxBytes > 0 && resource.Size > policy.maxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	if compressToObjectURL {
		cacheKey := fmt.Sprintf("%s|%s|%d", resource.Provider, resource.ObjectKey, policy.maxBytes)
		if cached, ok := compressedReferenceURLCache.Load(cacheKey); ok {
			entry := cached.(compressedReferenceURLCacheEntry)
			copyRes := *resource
			copyRes.ObjectKey = entry.ObjectKey
			copyRes.MimeType = entry.MIMEType
			copyRes.Size = entry.Bytes
			copyRes.Width = entry.Width
			copyRes.Height = entry.Height
			if signedURL, signErr := s.providerResourceURL(&copyRes, time.Time{}); signErr == nil {
				media.URL = signedURL
				media.DataURL = ""
				media.MimeType = entry.MIMEType
				media.Bytes = entry.Bytes
				media.Width = entry.Width
				media.Height = entry.Height
				media.DurationMs = resource.DurationMs
				return nil
			}
		}
	}
	// 看图必然内联真实像素，不走签名 URL：URL 交付会让上游自己取回原始字节，
	// 压缩与缓存全部失效，模型声明的单图上限也随之形同虚设。
	// 正常调用方（hydrateGenerationMedia）已经用 imageOnly 覆盖了 preferURL，
	// 这条守卫是给直接传组合策略的调用方兜底，并把"必须读字节"变成显式契约。
	if policy.imageOnly && policy.preferURL && resourceUsesObjectStorage(resource) {
		return errTextModelImageLimitNeedsPixels
	}
	useObjectURL := !compressOversized && (policy.requireURL || (policy.preferURL && resourceUsesObjectStorage(resource)))
	if useObjectURL {
		signedURL, err := s.providerResourceURL(resource, time.Time{})
		if err != nil {
			return fmt.Errorf("生成参考素材地址失败：%w", err)
		}
		media.URL = signedURL
		media.DataURL = ""
		media.MimeType = firstNonEmpty(media.MimeType, resource.MimeType)
		media.Bytes = resource.Size
		media.Width = resource.Width
		media.Height = resource.Height
		media.DurationMs = resource.DurationMs
		return nil
	}
	// Agent 看图以归属校验后的资源文件为准，不能让附带的内嵌内容替换真实图片。
	if !policy.imageOnly && !compressOversized && !policy.forceBase64 && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
		return nil
	}
	stream, err := s.openResourceRange(resource.UserID, resource, "")
	if err != nil {
		return fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	body := stream.Body
	defer body.Close()
	runtimePolicy, err := s.RuntimePolicy()
	if err != nil {
		return err
	}
	resourceLimit := megabytes(runtimePolicy.Resource.ResourceUploadMB)
	if !policy.imageOnly && !compressOversized && policy.maxBytes > 0 {
		resourceLimit = min(resourceLimit, policy.maxBytes)
	}
	if policy.imageOnly || compressOversized {
		// 看图的模型上限在压缩之后才核：读取口径只受解码内存硬顶约束，
		// 否则超过模型上限的原图会在读完之前就被截断，压缩根本没机会执行。
		resourceLimit = min(resourceLimit, compressionInputCap)
	}
	data, err := io.ReadAll(io.LimitReader(body, resourceLimit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > resourceLimit {
		return fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
	}
	if (policy.imageOnly || compressOversized) && len(data) == 0 {
		return errors.New("看图资源内容为空")
	}
	mimeType := normalizedMediaMimeType(firstNonEmpty(media.MimeType, resource.MimeType), data)
	width, height := resource.Width, resource.Height
	if policy.imageOnly || compressOversized {
		// 按渠道模型声明的单张图片上限决定：没超就不压缩，超了才压回上限以内。
		compressed := compressImageForLimit(data, mimeType, policy.maxBytes, policy.compressMaxEdge, policy.compressQuality)
		if compressed.Compressed {
			data, mimeType = compressed.Data, compressed.MIME
			width, height = compressed.Width, compressed.Height
		}
		// 压缩够不到模型上限（认不出的编码、或上限小到无法达到）时仍按原有口径拒绝。
		if policy.maxBytes > 0 && int64(len(data)) > policy.maxBytes {
			return errors.New("参考图片文件超过当前模型大小限制")
		}
	}
	if compressToObjectURL {
		setting, setErr := s.ossSettingForResource(resource.UserID, resource)
		if setErr != nil {
			return fmt.Errorf("解析参考图压缩副本存储位置失败：%w", setErr)
		}
		compressedKey := compressedReferenceObjectKey(resource.ObjectKey, policy.maxBytes, mimeType)
		uploadCtx, cancelUpload := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancelUpload()
		if _, upErr := storage.PutOSSObjectContext(uploadCtx, s.storageSettingWithRuntimePolicy(setting), compressedKey, mimeType, int64(len(data)), bytes.NewReader(data)); upErr != nil {
			return fmt.Errorf("上传压缩参考图副本失败：%w", upErr)
		}
		copyRes := *resource
		copyRes.ObjectKey = compressedKey
		copyRes.MimeType = mimeType
		copyRes.Size = int64(len(data))
		copyRes.Width = width
		copyRes.Height = height
		signedURL, signErr := s.providerResourceURL(&copyRes, time.Time{})
		if signErr != nil {
			return fmt.Errorf("生成压缩参考图地址失败：%w", signErr)
		}
		cacheKey := fmt.Sprintf("%s|%s|%d", resource.Provider, resource.ObjectKey, policy.maxBytes)
		compressedReferenceURLCache.Store(cacheKey, compressedReferenceURLCacheEntry{
			ObjectKey: compressedKey,
			MIMEType:  mimeType,
			Bytes:     int64(len(data)),
			Width:     width,
			Height:    height,
		})
		media.URL = signedURL
		media.DataURL = ""
		media.MimeType = mimeType
		media.Bytes = int64(len(data))
		media.Width = width
		media.Height = height
		media.DurationMs = resource.DurationMs
		return nil
	}
	media.DataURL = dataURL(mimeType, data)
	if policy.imageOnly || compressOversized || policy.forceBase64 {
		media.URL = ""
	}
	media.MimeType = mimeType
	media.Bytes = int64(len(data))
	media.Width = width
	media.Height = height
	media.DurationMs = resource.DurationMs
	return nil
}

func compressedReferenceObjectKey(objectKey string, maxBytes int64, mimeType string) string {
	ext := ".jpg"
	if strings.EqualFold(mimeType, "image/png") {
		ext = ".png"
	}
	limitMB := max(int64(1), maxBytes/(1<<20))
	return fmt.Sprintf("%s.ref-%dmb-v1%s", strings.TrimLeft(objectKey, "/"), limitMB, ext)
}

func resourceUsesObjectStorage(resource *model.Resource) bool {
	if resource == nil {
		return false
	}
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	return provider != "" && provider != "local"
}

func normalizedMediaMimeType(declared string, data []byte) string {
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if declared != "" && declared != "application/octet-stream" {
		return declared
	}
	detected := strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	return defaultString(detected, "application/octet-stream")
}
