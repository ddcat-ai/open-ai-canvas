package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// 语音识别「视频理解模型听写」方式（ASR mode=vision）：平台没有接入 /audio/transcriptions 转写模型、服务器也没有 whisper 时，
// 已声明音频输入的协议直接听写独立音轨，Qwen Omni 复用按用户选择裁剪后保留原声的视频。

const videoReplicationASRModeVision = "vision"

func (setting VideoReplicationSetting) asrVisionMode() bool {
	return setting.ASR != nil && setting.ASR.Mode == videoReplicationASRModeVision
}

// videoReplicationVisionTranscriber 返回用视频理解模型听写的转写函数；渠道不可用时返回原因。
func (s *Service) videoReplicationVisionTranscriber(userID, language string) (videoReplicationTranscriber, string) {
	cfg, err := s.videoReplicationTextConfig(userID, true)
	if err != nil {
		return nil, "视频理解模型不可用，无法听写台词：" + err.Error()
	}
	return s.replicationDictation(cfg, language, "", "", 0)
}

func (s *Service) replicationDictation(cfg ecommerceProviderConfig, language, projectID, video string, duration int64) (videoReplicationTranscriber, string) {
	omni := cfg.TextProvider != nil && qwenOmniChatVideo(*cfg.TextProvider)
	if !omni {
		if cfg.TextProvider == nil {
			return nil, "视频理解渠道未配置，无法听写台词"
		}
		metadata, available := s.protocolMetadata(cfg.TextProvider.InterfaceType)
		audioCapability, supportsAudio := metadata.InputMedia["audio"]
		if !available || !supportsAudio || !slices.Contains(audioCapability.Transports, "data-uri") {
			return nil, "当前协议未声明内联音频输入能力，请更新协议或改用语音识别模型、whisper 服务"
		}
	}
	cfg.TextTimeout = 4 * time.Minute
	return func(ctx context.Context, wavPath string) ([]timelineTranscriptionSegment, string, error) {
		durationMs := duration
		var audio string
		var err error
		if omni {
			if !strings.HasPrefix(video, "data:video/mp4;base64,") || durationMs <= 0 {
				return nil, "", fmt.Errorf("听写缺少带原声的参考视频，请重新分析")
			}
		} else {
			audio, durationMs, err = videoReplicationASRAudio(ctx, wavPath)
			if err != nil {
				return nil, "", err
			}
		}
		system := "你是专业的中文语音听写员。只听写音轨里人说出的话，逐字记录，不改写、不总结、不翻译；背景音乐的歌词和无意义的语气声不算。输出严格 JSON。"
		hint := ""
		if language = strings.TrimSpace(language); language != "" {
			hint = "音频语言：" + language + "。"
		}
		prompt := fmt.Sprintf(`%s音轨总长 %.1f 秒。请按时间顺序把每一整句话听写出来，给出该句开始和结束的秒数（保留 1 位小数，不超过总长）。
输出 JSON：{"language":"zh/en 等语言代码","segments":[{"start":0.5,"end":3.2,"text":"这一句的原话"}]}
没有人声时 segments 为空数组。`, hint, float64(durationMs)/1000)
		var result struct {
			Language string `json:"language"`
			Segments []struct {
				Start float64 `json:"start"`
				End   float64 `json:"end"`
				Text  string  `json:"text"`
			} `json:"segments"`
		}
		if omni {
			err = s.videoReplicationChatJSON(ctx, cfg, "asr", projectID, system+"不要朗读画面字幕或商品文字。", prompt, nil, []string{video}, &result)
		} else {
			callCtx, cancel := context.WithTimeout(ctx, cfg.TextTimeout)
			defer cancel()
			provider := *cfg.TextProvider
			provider.SystemPrompt = system
			callCtx, meter := s.meterVideoReplicationCall(callCtx, "asr", "text", &provider, 1)
			input := canvasGenerationInput{Mode: "text", Prompt: prompt, Config: provider, TextOptions: canvasTextOptions{ThinkingLevel: cfg.TextThinkingLevel}, ReferenceAudios: []providerMedia{{DataURL: "data:audio/mpeg;base64," + audio, MimeType: "audio/mpeg", DurationMs: durationMs}}}
			response, callErr := runTextTask(withProtocolRegistry(callCtx, s.protocolRegistry()), input)
			s.settleVideoReplicationMeter(meter)
			err = callErr
			if err == nil {
				err = ecommerceParseJSON(stringValue(response["text"]), &result)
			}
		}
		if err != nil {
			return nil, "", err
		}
		segments := make([]timelineTranscriptionSegment, 0, len(result.Segments))
		for _, item := range result.Segments {
			segments = append(segments, timelineTranscriptionSegment{StartMs: int64(math.Round(item.Start * 1000)), EndMs: int64(math.Round(item.End * 1000)), Text: item.Text})
		}
		return normalizeVideoReplicationDictation(segments, durationMs), strings.TrimSpace(result.Language), nil
	}, ""
}

// normalizeVideoReplicationDictation 清理模型听写结果：去掉空句，时间限制在音轨范围内，结束不早于开始，按开始时间排序。
func normalizeVideoReplicationDictation(segments []timelineTranscriptionSegment, durationMs int64) []timelineTranscriptionSegment {
	out := make([]timelineTranscriptionSegment, 0, len(segments))
	for _, segment := range segments {
		text := strings.TrimSpace(segment.Text)
		if text == "" {
			continue
		}
		start, end := max(0, segment.StartMs), max(0, segment.EndMs)
		if durationMs > 0 {
			start, end = min(start, durationMs), min(end, durationMs)
		}
		if end <= start {
			end = start + 1000
			if durationMs > 0 && end > durationMs {
				end = durationMs
				start = max(0, min(start, end-1))
			}
		}
		out = append(out, timelineTranscriptionSegment{StartMs: start, EndMs: end, Text: text})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartMs < out[j].StartMs })
	return out
}

// videoReplicationASRAudio 把转写用的 16 kHz wav 压成 mp3（体积约为 wav 的 1/5），返回 base64 与时长。
func videoReplicationASRAudio(ctx context.Context, wavPath string) (string, int64, error) {
	info, err := os.Stat(wavPath)
	if err != nil {
		return "", 0, err
	}
	// 16 kHz 单声道 16 位 wav：去掉 44 字节文件头后每秒 32000 字节。
	durationMs := max(0, info.Size()-44) * 1000 / 32000
	audio, err := encodeVideoReplicationAudio(ctx, wavPath)
	return audio, durationMs, err
}

func encodeVideoReplicationAudio(ctx context.Context, path string) (string, error) {
	ffmpegBin, err := renderFfmpegBinary()
	if err != nil {
		return "", err
	}
	output := filepath.Join(filepath.Dir(path), "inline-audio.mp3")
	defer os.Remove(output)
	if raw, err := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", path, "-vn", "-ac", "1", "-ar", "16000", "-b:a", "48k", output).CombinedOutput(); err != nil {
		return "", fmt.Errorf("压缩音轨失败：%s", clipText(string(raw), 300))
	}
	data, err := os.ReadFile(output)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}
