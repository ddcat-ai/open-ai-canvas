package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/protocol"
)

const videoDataURIPrefix = "data:video/mp4;base64,"

// The wire limit counts the complete Base64 string, rather than the source file.
func videoInlineRawBudget(encodedLimit int64, mimeType string) int64 {
	prefix := int64(len("data:" + mimeType + ";base64,"))
	if encodedLimit <= prefix {
		return 0
	}
	return (encodedLimit - prefix) / 4 * 3
}

func videoInputTransport(capability protocol.MediaInputCapability, configured string) (string, error) {
	switch configured {
	case "url":
		if !slices.Contains(capability.Transports, "url") {
			return "", BadAuthRequest("当前协议不支持视频 URL 输入，请调整模型的视频发送方式")
		}
		return "url", nil
	case "base64":
		if !slices.Contains(capability.Transports, "data-uri") {
			return "", BadAuthRequest("当前协议不支持 Base64 视频输入，请调整模型的视频发送方式")
		}
		return "data-uri", nil
	case "":
		if slices.Contains(capability.Transports, "data-uri") {
			return "data-uri", nil
		}
		if slices.Contains(capability.Transports, "url") {
			return "url", nil
		}
	}
	return "", BadAuthRequest("当前协议没有可用的视频输入方式")
}

func (s *Service) videoReplicationInputBudget(cfg ecommerceProviderConfig, count int) (protocol.MediaInputCapability, string, int64, error) {
	if cfg.TextProvider == nil {
		return protocol.MediaInputCapability{}, "", 0, BadAuthRequest("视频理解模型未配置")
	}
	cap, err := s.nativeVideoInputCapability(*cfg.TextProvider, true)
	if err != nil {
		return cap, "", 0, err
	}
	modelLimits := cfg.TextProvider.CapabilityConfig.Text.References
	if count <= 0 || count > modelLimits.MaxVideos || (cap.MaxCount > 0 && count > cap.MaxCount) {
		return cap, "", 0, BadAuthRequest("参考视频数量超过模型或协议限制，请减少参考视频")
	}
	transport, err := videoInputTransport(cap, cfg.TextProvider.mediaTransport.Video)
	if err != nil {
		return cap, "", 0, err
	}
	budget := videoReplicationVisionTotalBytes / int64(count)
	for _, limit := range []int64{cap.MaxBytes, modelLimits.MaxVideoBytes} {
		if limit > 0 {
			budget = min(budget, limit)
		}
	}
	if transport == "data-uri" && cap.MaxEncodedBytes > 0 {
		budget = min(budget, videoInlineRawBudget(cap.MaxEncodedBytes, "video/mp4"))
	}
	if budget <= 0 {
		return cap, transport, 0, BadAuthRequest("视频内联大小上限不足，请调整协议配置或改用视频 URL")
	}
	return cap, transport, budget, nil
}

func (s *Service) prepareVideoReplicationVisionInput(ctx context.Context, cfg ecommerceProviderConfig, userID, projectID, identity, ffmpegBin, source string, probe videoReplicationProbe, count int) (string, error) {
	cap, transport, budget, err := s.videoReplicationInputBudget(cfg, count)
	if err != nil {
		return "", err
	}
	if cap.MaxDurationSeconds > 0 && probe.DurationMs > int64(cap.MaxDurationSeconds)*1000 {
		return "", BadAuthRequest("参考视频时长超过协议限制，请选择更短的视频")
	}
	fullVideo, err := prepareVideoReplicationVisionVideo(ctx, ffmpegBin, source, probe, budget)
	if err != nil {
		return "", err
	}
	if transport == "data-uri" {
		if cap.MaxEncodedBytes > 0 && int64(len(fullVideo)) > cap.MaxEncodedBytes {
			return "", BadAuthRequest("完整视频编码后超过协议限制，请减少参考视频或改用视频 URL")
		}
		return fullVideo, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(fullVideo, videoDataURIPrefix))
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "yingce-video-url-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "full-video.mp4")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		return "", err
	}
	resource, err := s.saveVideoReplicationFile(userID, path, "完整视频分析副本.mp4", "video", probe.Width, probe.Height, probe.DurationMs, "video-understanding:"+projectID+":"+identity)
	if err != nil {
		return "", err
	}
	return s.providerResourceURL(resource, time.Time{})
}

func (s *Service) textVideoHydrationPolicy(input canvasGenerationInput, policy providerMediaHydrationPolicy) (providerMediaHydrationPolicy, error) {
	metadata, ok := s.protocolMetadata(input.Config.InterfaceType)
	cap, supports := metadata.InputMedia["video"]
	if !ok || !metadata.Enabled || !supports || len(cap.Transports) == 0 {
		return policy, BadAuthRequest("当前协议未声明完整视频输入能力")
	}
	if cap.MaxCount > 0 && len(input.ReferenceVideos) > cap.MaxCount {
		return policy, BadAuthRequest("参考视频数量超过协议限制")
	}
	mode := input.Config.mediaTransport.Video
	if mode == "" {
		if slices.Contains(cap.Transports, "url") {
			mode = "url"
		} else {
			mode = "base64"
		}
	}
	transport, err := videoInputTransport(cap, mode)
	if err != nil {
		return policy, err
	}
	policy.requireURL, policy.preferURL, policy.forceBase64 = transport == "url", transport == "url", transport == "data-uri"
	policy.explicitTransport = mode
	limit := cap.MaxBytes
	if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
		modelLimit := input.Config.CapabilityConfig.Text.References.MaxVideoBytes
		if modelLimit > 0 && (limit == 0 || modelLimit < limit) {
			limit = modelLimit
		}
	}
	if transport == "data-uri" && cap.MaxEncodedBytes > 0 {
		encodedBudget := videoInlineRawBudget(cap.MaxEncodedBytes, "video/mp4")
		if encodedBudget <= 0 {
			return policy, BadAuthRequest("协议视频编码上限不足")
		}
		if limit == 0 || encodedBudget < limit {
			limit = encodedBudget
		}
	}
	if limit > 0 {
		policy.maxBytes = limit
	}
	if cap.MaxDurationSeconds > 0 {
		policy.maxDurationMs = int64(cap.MaxDurationSeconds) * 1000
	}
	return policy, nil
}

func validateProtocolTextInput(ctx context.Context, input canvasGenerationInput) error {
	if input.Mode != "text" {
		return nil
	}
	adapter, ok := protocolAdapterForContext(ctx, input.Config.InterfaceType)
	if !ok {
		if len(input.ReferenceVideos) > 0 {
			return BadAuthRequest("视频理解协议未安装或未启用")
		}
		return nil
	}
	if err := protocol.ValidateTextMediaInputs(protocolRequestFromInput(input), adapter.Metadata().InputMedia, adapter.Metadata().ID); err != nil {
		return BadAuthRequest(fmt.Sprintf("参考素材不符合协议能力：%s", err.Error()))
	}
	return nil
}
