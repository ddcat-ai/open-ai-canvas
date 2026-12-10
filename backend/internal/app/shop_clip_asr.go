package app

import (
	"context"
	"net/url"
	"os"
	"strings"
	"time"
)

const shopClipWhisperEnv = "CANVAS_SHOP_CLIP_WHISPER_BASE_URL"

// A dedicated clip recognizer must not change replication's existing ASR mode.
func (s *Service) shopClipTranscriberFor(userID string) (videoReplicationTranscriber, string) {
	if baseURL := strings.TrimSpace(os.Getenv(shopClipWhisperEnv)); baseURL != "" {
		parsed, err := url.Parse(baseURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, "剪辑专用语音识别地址无效，请配置 HTTP 或 HTTPS 服务地址"
		}
		return func(ctx context.Context, wavPath string) ([]timelineTranscriptionSegment, string, error) {
			started := time.Now()
			segments, language, err := newWhisperClient(baseURL).transcribe(ctx, wavPath, "")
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
