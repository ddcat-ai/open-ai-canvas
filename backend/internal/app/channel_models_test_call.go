// 管理端「测试模型」：按能力构造最小测试请求并真实调用一次上游。

package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

func (s *Service) TestAdminChannelModel(ctx context.Context, actor *model.User, channelID string, req ChannelModelRequest) (*AdminChannelModelTestResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	channel, err := s.adminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	release, err := selectModelRelease(s.protocolRegistry(), req.Protocol, req.ProtocolRelease)
	if err != nil {
		return nil, err
	}
	modelKey, providerModelKey, capability, protocol, err := normalizeChannelModelContractWithRegistry(release.Registry, channel, req)
	if err != nil {
		return nil, err
	}
	profile, err := NormalizeModelCapabilityConfigForModel(capability, string(protocol), providerModelKey, req.CapabilityConfig, release.Registry)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(channel.BaseURL) == "" || strings.TrimSpace(channel.APIKey) == "" {
		return nil, BadAuthRequest("请先在渠道中配置 Base URL 和 API Key")
	}
	if _, err := ValidateOutboundURLWithProxy(channel.BaseURL, channel.ProxyURL); err != nil {
		return nil, err
	}
	headers, err := ParseOutboundHeadersJSON(channel.HeadersJSON)
	if err != nil {
		return nil, err
	}

	prompt := map[string]string{
		"text":  "Reply with OK.",
		"image": "A simple gray circle on a white background.",
		"video": "A static gray circle on a white background.",
		"audio": "Model test.",
	}[capability]
	input := canvasGenerationInput{
		Mode:   capability,
		Prompt: prompt,
		Config: providerConfig{
			ChannelID:          channel.ID,
			APIFormat:          channel.APIFormat,
			InterfaceType:      string(protocol),
			BaseURL:            channel.BaseURL,
			APIKey:             channel.APIKey,
			SecretKey:          channel.SecretKey,
			Headers:            headers,
			Model:              providerModelKey,
			ChannelModelKey:    modelKey,
			CapabilityConfig:   profile,
			Count:              "1",
			VideoGenerateAudio: "false",
			VideoWatermark:     "false",
			AudioVoice:         "alloy",
			AudioFormat:        "mp3",
			AudioSpeed:         "1",
		},
		Metadata: map[string]interface{}{},
	}
	var videoSeconds int
	switch capability {
	case "image":
		imageProfile := profile.Image
		input.ImageCapability = imageProfile
		input.Config.Size, input.Config.Quality = imageTestDefaults(imageProfile)
		if imageProfile.Parameters != nil {
			input.Config.ImageParameters = imageParameterDefaults(imageProfile.Parameters)
		}
		if imageProfile.Resolution.Supported {
			input.Config.ImageResolution = imageProfile.Resolution.Default
		}
		if err := applyImageParameterValues(&input.Config, imageProfile); err != nil {
			return nil, err
		}
	case "video":
		input.VideoCapability = profile.Video
		input.Config.Size, input.Config.VQuality = profile.Video.DefaultRatio, videoTestResolution(profile.Video)
		if videoDurationSupported(profile.Video) {
			videoSeconds = profile.Video.Duration.Default
			input.Config.VideoSeconds = strconv.Itoa(videoSeconds)
		}
	}

	// 测试复用真实生成协议、运行时并发和熔断策略，但不创建用户任务或计费订单。
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	testCtx = context.WithValue(testCtx, providerAnalyticsKey{}, providerAnalyticsContext{
		Service: s, Billing: s.taskBilling(), UserID: actor.ID, ChannelID: channel.ID, Capability: capability,
		Operation: "admin_model_test", Model: modelKey, VideoSeconds: videoSeconds, ProxyURL: channel.ProxyURL,
	})
	testCtx = withProtocolRegistry(testCtx, release.Registry)
	startedAt := time.Now()
	if isAudioTranscriptionProtocol(protocol) {
		probeBytes, probeName, probeMime := normalizeAudioForTranscription(testCtx, buildSilentWAVProbe(), "probe.wav", "audio/wav")
		_, err = s.callUpstreamAudioTranscription(testCtx, &sttUpstreamTarget{
			ChannelID: channel.ID,
			BaseURL:   strings.TrimSpace(channel.BaseURL),
			APIKey:    strings.TrimSpace(channel.APIKey),
			ProxyURL:  strings.TrimSpace(channel.ProxyURL),
			Headers:   headers,
			Model:     providerModelKey,
		}, probeBytes, probeName, probeMime, "", "")
	} else {
		switch capability {
		case "text":
			_, err = runTextTask(testCtx, input)
		case "image":
			_, err = runImageTask(testCtx, input)
		case "video":
			_, err = runVideoTask(testCtx, input)
		case "audio":
			_, err = runAudioTask(testCtx, input)
		}
	}
	// 分离式回查协议提交成功后返回“继续等待”，正式任务由调度器回查。测试不创建任务，
	// 上游已收单就证明地址、密钥、模型名和参数可用，不能当成连接失败。
	if capability == "video" || capability == "image" {
		var pending providerStatePendingError
		if errors.As(err, &pending) && pending.Detached {
			err = nil
		}
	}
	// 分离式回查协议提交成功后返回“继续等待”，正式任务由调度器回查。测试不创建任务，
	// 上游已收单就证明地址、密钥、模型名和参数可用，不能当成连接失败。
	var pending providerStatePendingError
	if errors.As(err, &pending) && pending.Detached {
		err = nil
	}
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		return nil, WrapAppError(status, "模型测试失败："+providerUserFacingErrorMessage(err), err)
	}
	return &AdminChannelModelTestResult{DurationMs: time.Since(startedAt).Milliseconds()}, nil
}

// videoTestResolution 选能力配置里最低的分辨率：测试会真实计费，只需验证能否提交。
// 有无法比较的标签（如区分横竖的 768p竖）时保持模型默认值。
func videoTestResolution(profile *VideoCapabilityConfig) string {
	lowest, lowestPixels := profile.DefaultResolution, 0
	for _, resolution := range profile.Resolutions {
		pixels := workflowVideoResolutionPixels(resolution)
		if pixels == 0 {
			return profile.DefaultResolution
		}
		if lowestPixels == 0 || pixels < lowestPixels {
			lowest, lowestPixels = resolution, pixels
		}
	}
	return lowest
}

func imageTestDefaults(profile *ImageCapabilityConfig) (string, string) {
	size := ""
	if profile.Size.Parameter != "none" {
		size = strings.TrimSpace(profile.Size.Default)
	}
	quality := ""
	if profile.Quality.Supported {
		quality = strings.TrimSpace(profile.Quality.Default)
	}
	return size, quality
}
