package app

import (
	"context"
	"errors"
	"time"

	"yingce/backend/internal/outbound"
)

const shopClipWhisperEnv = "CANVAS_SHOP_CLIP_WHISPER_BASE_URL"

// A dedicated clip recognizer must not change replication's existing ASR mode.
func (s *Service) shopClipTranscriberFor(userID string) (videoReplicationTranscriber, string) {
	cfg, err := s.shopClipWhisper()
	if err != nil {
		return nil, "剪辑语音识别配置读取失败，请联系管理员"
	}
	if cfg.Source != "none" {
		baseURL, err := cfg.endpoint()
		if err != nil {
			return nil, err.Error()
		}
		client := whisperClient{baseURL: baseURL, http: outbound.CustomRelayHTTPClient(20 * time.Minute)}
		if cfg.Language == "auto" || cfg.Language == "zh" {
			client.prompt = "以下是普通话的简体中文字幕。"
		}
		return func(ctx context.Context, wavPath string) ([]timelineTranscriptionSegment, string, error) {
			started := time.Now()
			segments, language, err := client.transcribe(ctx, wavPath, cfg.Language)
			// The upstream may echo its URL, an audio filename or response body.
			if err != nil {
				err = errors.New("剪辑语音识别失败，请检查音轨或在后台测试 Whisper 服务")
			}
			s.logSelfHostedVideoReplicationASR(ctx, started, err)
			return segments, language, err
		}, ""
	}
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return nil, err.Error()
	}
	if setting.asrVisionMode() {
		return nil, "请配置剪辑专用语音识别服务或带时间戳的 ASR 模型；视频理解听写不能用于精确字幕"
	}
	return s.videoReplicationTranscriberFor(userID)
}
