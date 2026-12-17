package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"os"
	"strings"
	"time"
)

const shopClipWhisperEnv = "CANVAS_SHOP_CLIP_WHISPER_BASE_URL"

var (
	errClipASRRequest    = errors.New("剪辑语音识别请求失败，请检查音轨或联系管理员检查 ASR 渠道")
	errClipASRTimestamps = errors.New("语音识别模型未返回有效的分段时间戳，请联系管理员更换 ASR 模型")
)

// A dedicated clip recognizer must not change replication's existing ASR mode.
func (s *Service) shopClipTranscriberFor(userID string, hotwords ...string) (videoReplicationTranscriber, string) {
	cfg, err := s.shopClipASRSetting()
	if err != nil {
		return nil, "剪辑语音识别配置读取失败，请联系管理员"
	}
	if cfg == nil {
		return s.inheritedShopClipTranscriber(userID, hotwords...)
	}
	provider, err := s.shopClipASRProvider(userID, cfg.ChannelModelID)
	if err != nil {
		return nil, "已选的剪辑语音识别模型不可用，请联系管理员检查模型和渠道权限"
	}
	return s.shopClipModelTranscriber(provider, cfg.Language, hotwords), ""
}

func (s *Service) shopClipModelTranscriber(provider providerConfig, language string, hotwords []string) videoReplicationTranscriber {
	if language == "auto" {
		language = ""
	}
	return func(ctx context.Context, wavPath string) ([]timelineTranscriptionSegment, string, error) {
		if provider.InterfaceType == qianwenASRProtocol {
			segments, err := s.transcribeClipQianwen(ctx, provider, wavPath, language, hotwords)
			return segments, "", err
		}
		raw, err := s.transcribeASRModel(ctx, provider, wavPath, language)
		if err != nil {
			return nil, "", errClipASRRequest
		}
		return decodeShopClipASR(raw)
	}
}

// 起点为 0 是有效时间。必须与未提供起点区分，不能把整段纯文本当作精确字幕。
func decodeShopClipASR(raw []byte) ([]timelineTranscriptionSegment, string, error) {
	var result struct {
		Language string `json:"language"`
		Segments []struct {
			Start *float64 `json:"start"`
			End   *float64 `json:"end"`
			Text  string   `json:"text"`
		} `json:"segments"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Segments == nil {
		return nil, "", errClipASRTimestamps
	}
	segments := make([]timelineTranscriptionSegment, 0, len(result.Segments))
	for _, seg := range result.Segments {
		if strings.TrimSpace(seg.Text) == "" {
			continue
		}
		if seg.Start == nil || seg.End == nil || *seg.Start < 0 || *seg.End <= *seg.Start {
			return nil, "", errClipASRTimestamps
		}
		segments = append(segments, timelineTranscriptionSegment{
			StartMs: int64(math.Round(*seg.Start * 1000)), EndMs: int64(math.Round(*seg.End * 1000)), Text: strings.TrimSpace(seg.Text),
		})
	}
	return segments, result.Language, nil
}

func (s *Service) inheritedShopClipTranscriber(userID string, hotwords ...string) (videoReplicationTranscriber, string) {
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
		return nil, "请在智能剪辑设置中选择带时间戳的 ASR 模型，视频理解听写不能用于精确字幕"
	}
	if setting.asrModelMode() {
		provider, err := s.resolveVideoReplicationProvider(userID, setting.ASR.Model, "")
		if err != nil {
			return nil, "已有语音识别模型不可用，请联系管理员检查模型和渠道权限"
		}
		cm, err := s.repo.ChannelModelByKey(provider.ChannelID, provider.ChannelModelKey)
		if err != nil || !s.shopClipASRSupported(cm) {
			return nil, "请在智能剪辑设置中选择支持分段时间戳的 ASR 模型"
		}
		return s.shopClipModelTranscriber(provider, setting.ASR.Language, hotwords), ""
	}
	if strings.TrimSpace(os.Getenv(whisperLangEnv)) == "" {
		return nil, "请在智能剪辑设置中选择带时间戳的 ASR 模型"
	}
	return s.videoReplicationServerTranscriber()
}
