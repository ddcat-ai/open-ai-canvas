package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

const (
	// AudioTranscriptionProtocolID 标识 OpenAI 兼容语音转文字（POST /v1/audio/transcriptions）协议。
	AudioTranscriptionProtocolID = "openai-audio-transcriptions"
	// MaxAudioTranscriptionBytes 单次语音输入音频体积上限（20 MiB）。
	MaxAudioTranscriptionBytes = 20 << 20

	audioTranscriptionTimeout = 120 * time.Second
	audioTranscodeTimeout     = 15 * time.Second
)

// AudioTranscriptionRequest 语音输入转文字请求。
type AudioTranscriptionRequest struct {
	Data        []byte
	Filename    string
	ContentType string
	Language    string
	Prompt      string
}

// AudioTranscriptionResult 语音输入转文字结果。
type AudioTranscriptionResult struct {
	Text     string  `json:"text"`
	Duration float64 `json:"duration,omitempty"`
	Model    string  `json:"model,omitempty"`
}

// AudioTranscriptionStatusResult 表示当前实例是否已启用服务端语音转文字模型。
// 不返回渠道名、地址或模型内部标识，避免向普通用户泄漏系统渠道配置。
type AudioTranscriptionStatusResult struct {
	Available bool `json:"available"`
}

type sttUpstreamTarget struct {
	ChannelID string
	BaseURL   string
	APIKey    string
	ProxyURL  string
	Headers   []OutboundHeader
	Model     string
}

// AudioTranscriptionStatus 查询当前实例是否配置并启用了服务端语音转文字模型。
func (s *Service) AudioTranscriptionStatus(actor *model.User) (*AudioTranscriptionStatusResult, error) {
	if actor == nil || strings.TrimSpace(actor.ID) == "" {
		return nil, Unauthorized("请先登录")
	}
	target, err := s.resolveActiveSTTChannelModel()
	if err != nil {
		// 未配置属于正常状态，返回 available=false 供前端回退浏览器 Web Speech；
		// 其他仓储或解密异常仍向上返回，避免静默掩盖服务端故障。
		var appErr *AppError
		if errors.As(err, &appErr) && appErr.Status == http.StatusServiceUnavailable {
			return &AudioTranscriptionStatusResult{Available: false}, nil
		}
		return nil, err
	}
	return &AudioTranscriptionStatusResult{Available: target != nil}, nil
}

// TranscribeAudio 将已登录用户上传的短语音转写为文本（基础输入能力，不扣积分）。
// 渠道与模型从后台已启用的 openai-audio-transcriptions 系统渠道模型自动解析。
func (s *Service) TranscribeAudio(ctx context.Context, actor *model.User, req AudioTranscriptionRequest) (*AudioTranscriptionResult, error) {
	if actor == nil || strings.TrimSpace(actor.ID) == "" {
		return nil, Unauthorized("请先登录")
	}
	if len(req.Data) == 0 {
		return nil, BadAuthRequest("请上传有效的音频文件")
	}
	if len(req.Data) > MaxAudioTranscriptionBytes {
		return nil, BadAuthRequest("音频文件过大，请控制在 20 MB 以内")
	}

	target, err := s.resolveActiveSTTChannelModel()
	if err != nil {
		return nil, err
	}

	audioBytes, filename, mimeType := normalizeAudioForTranscription(ctx, req.Data, req.Filename, req.ContentType)
	return s.callUpstreamAudioTranscription(ctx, target, audioBytes, filename, mimeType, strings.TrimSpace(req.Language), strings.TrimSpace(req.Prompt))
}

func isAudioTranscriptionProtocol(protocol model.ChannelInterfaceType) bool {
	return strings.EqualFold(strings.TrimSpace(string(protocol)), AudioTranscriptionProtocolID)
}

func (s *Service) resolveActiveSTTChannelModel() (*sttUpstreamTarget, error) {
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return nil, err
	}
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		models, err := s.repo.ChannelModels(channel.ID, false)
		if err != nil {
			return nil, err
		}
		for _, cm := range models {
			if !cm.Enabled || !isAudioTranscriptionProtocol(cm.Protocol) {
				continue
			}
			chCopy := channel
			if err := s.decryptSystemChannelSecrets(&chCopy); err != nil {
				return nil, WrapAppError(http.StatusInternalServerError, "读取语音转文字渠道配置失败", err)
			}
			baseURL := strings.TrimSpace(chCopy.BaseURL)
			apiKey := strings.TrimSpace(chCopy.APIKey)
			proxyURL := strings.TrimSpace(chCopy.ProxyURL)
			if baseURL == "" || apiKey == "" {
				continue
			}
			if _, err := ValidateOutboundURLWithProxy(baseURL, proxyURL); err != nil {
				return nil, WrapAppError(http.StatusBadGateway, "语音转文字渠道地址无效", err)
			}
			headers, err := ParseOutboundHeadersJSON(chCopy.HeadersJSON)
			if err != nil {
				return nil, WrapAppError(http.StatusInternalServerError, "语音转文字渠道请求头配置无效", err)
			}
			upstreamModel := firstNonEmpty(strings.TrimSpace(cm.ProviderModelKey), strings.TrimSpace(cm.ModelKey))
			if upstreamModel == "" {
				continue
			}
			return &sttUpstreamTarget{
				ChannelID: chCopy.ID,
				BaseURL:   baseURL,
				APIKey:    apiKey,
				ProxyURL:  proxyURL,
				Headers:   headers,
				Model:     upstreamModel,
			}, nil
		}
	}
	return nil, WrapAppError(http.StatusServiceUnavailable, "语音转文字服务暂未配置，请联系管理员在后台启用语音转文字模型", nil)
}

func (s *Service) callUpstreamAudioTranscription(
	ctx context.Context,
	target *sttUpstreamTarget,
	audioBytes []byte,
	filename string,
	mimeType string,
	language string,
	prompt string,
) (*AudioTranscriptionResult, error) {
	if target == nil || strings.TrimSpace(target.BaseURL) == "" || strings.TrimSpace(target.APIKey) == "" {
		return nil, WrapAppError(http.StatusServiceUnavailable, "语音转文字渠道配置不完整", nil)
	}
	endpoint := ChannelAPIURL(target.BaseURL, "/audio/transcriptions")
	// 严格走 SSRF 边界校验，禁止把用户上传请求转发至内网或受限地址。
	if _, err := ValidateOutboundURLWithProxy(endpoint, target.ProxyURL); err != nil {
		return nil, WrapAppError(http.StatusBadGateway, "语音转文字上游地址受限", err)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name":     "file",
		"filename": sanitizeTranscriptionFilename(filename, mimeType),
	}))
	partHeader.Set("Content-Type", normalizeAudioContentType(mimeType, filename))
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, WrapAppError(http.StatusInternalServerError, "构建音频上传请求失败", err)
	}
	if _, err := part.Write(audioBytes); err != nil {
		return nil, WrapAppError(http.StatusInternalServerError, "写入音频上传数据失败", err)
	}
	_ = writer.WriteField("model", target.Model)
	_ = writer.WriteField("response_format", "json")
	if language != "" {
		_ = writer.WriteField("language", language)
	}
	if prompt != "" {
		_ = writer.WriteField("prompt", prompt)
	}
	if err := writer.Close(); err != nil {
		return nil, WrapAppError(http.StatusInternalServerError, "封装音频上传请求失败", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, audioTranscriptionTimeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body.Bytes()))
	if err != nil {
		return nil, WrapAppError(http.StatusInternalServerError, "创建语音转文字请求失败", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+target.APIKey)
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	ApplyOutboundHeaders(httpReq, target.Headers)
	ApplyDefaultOutboundHeaders(httpReq)

	client := OutboundHTTPClientWithProxy(audioTranscriptionTimeout, target.ProxyURL)
	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, WrapAppError(499, "语音转文字已取消", err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, WrapAppError(http.StatusGatewayTimeout, "语音转文字超时，请重试", err)
		}
		return nil, WrapAppError(http.StatusBadGateway, "语音转文字服务连接失败，请稍后重试", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, WrapAppError(http.StatusBadGateway, "读取语音转文字响应失败", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractUpstreamTranscriptionError(respBytes, resp.StatusCode)
		status := http.StatusBadGateway
		if resp.StatusCode == http.StatusTooManyRequests {
			status = http.StatusTooManyRequests
		}
		return nil, WrapAppError(status, msg, fmt.Errorf("stt upstream HTTP %d", resp.StatusCode))
	}

	var parsed struct {
		Text     string  `json:"text"`
		Duration float64 `json:"duration"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		// 兼容极少数直接返回纯文本结果的网关。
		plain := strings.TrimSpace(string(respBytes))
		if plain != "" && !strings.HasPrefix(plain, "<") && !strings.HasPrefix(plain, "{") {
			return &AudioTranscriptionResult{Text: plain, Model: target.Model}, nil
		}
		return nil, WrapAppError(http.StatusBadGateway, "语音转文字响应格式异常", err)
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return nil, WrapAppError(http.StatusBadGateway, "语音转文字失败："+truncateRunes(strings.TrimSpace(parsed.Error.Message), 200), nil)
	}
	return &AudioTranscriptionResult{
		Text:     strings.TrimSpace(parsed.Text),
		Duration: parsed.Duration,
		Model:    target.Model,
	}, nil
}

func extractUpstreamTranscriptionError(body []byte, statusCode int) string {
	var payload struct {
		Message string `json:"message"`
		Error   any    `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil {
		if errObj, ok := payload.Error.(map[string]any); ok {
			if msg, ok := errObj["message"].(string); ok && strings.TrimSpace(msg) != "" {
				return "语音转文字失败：" + truncateRunes(strings.TrimSpace(msg), 200)
			}
		} else if errStr, ok := payload.Error.(string); ok && strings.TrimSpace(errStr) != "" {
			return "语音转文字失败：" + truncateRunes(strings.TrimSpace(errStr), 200)
		}
		if strings.TrimSpace(payload.Message) != "" {
			return "语音转文字失败：" + truncateRunes(strings.TrimSpace(payload.Message), 200)
		}
	}
	if statusCode == http.StatusTooManyRequests {
		return "语音转文字当前较忙，请稍后重试"
	}
	return fmt.Sprintf("语音转文字上游异常（HTTP %d）", statusCode)
}

// normalizeAudioForTranscription 优先把浏览器录制的 .webm / .mp4 等转为单声道 16kHz 32kbps .ogg，
// 降低上传体积并提升各类 OpenAI 兼容 STT 网关兼容性；未安装 ffmpeg 时回退直传。
func normalizeAudioForTranscription(ctx context.Context, raw []byte, filename string, contentType string) ([]byte, string, string) {
	cleanMime := normalizeAudioContentType(contentType, filename)
	cleanName := sanitizeTranscriptionFilename(filename, cleanMime)
	if isNativeOpusOgg(cleanMime, cleanName, raw) {
		return raw, cleanName, cleanMime
	}
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil || strings.TrimSpace(ffmpegPath) == "" {
		return raw, cleanName, cleanMime
	}
	transcodeCtx, cancel := context.WithTimeout(ctx, audioTranscodeTimeout)
	defer cancel()
	cmd := exec.CommandContext(
		transcodeCtx,
		ffmpegPath,
		"-hide_banner",
		"-loglevel", "error",
		"-i", "pipe:0",
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-c:a", "libopus",
		"-b:a", "32k",
		"-f", "ogg",
		"pipe:1",
	)
	cmd.Stdin = bytes.NewReader(raw)
	var out bytes.Buffer
	var errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil || out.Len() == 0 || out.Len() > MaxAudioTranscriptionBytes {
		return raw, cleanName, cleanMime
	}
	return out.Bytes(), "voice.ogg", "audio/ogg"
}

func isNativeOpusOgg(mimeType, filename string, raw []byte) bool {
	if len(raw) >= 4 && string(raw[:4]) == "OggS" {
		return true
	}
	lowerMime := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	ext := strings.ToLower(filepath.Ext(filename))
	return lowerMime == "audio/ogg" || lowerMime == "audio/opus" || ext == ".ogg" || ext == ".opus"
}

func normalizeAudioContentType(contentType string, filename string) string {
	base := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch base {
	case "audio/ogg", "audio/opus", "audio/webm", "audio/mp4", "audio/m4a", "audio/x-m4a", "audio/mpeg", "audio/mp3", "audio/wav", "audio/x-wav", "audio/wave", "audio/flac", "audio/x-flac", "audio/aac":
		return base
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filename))) {
	case ".ogg":
		return "audio/ogg"
	case ".opus":
		return "audio/opus"
	case ".webm":
		return "audio/webm"
	case ".mp4", ".m4a":
		return "audio/mp4"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	case ".aac":
		return "audio/aac"
	default:
		return "audio/ogg"
	}
}

func sanitizeTranscriptionFilename(filename string, mimeType string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".ogg", ".opus", ".webm", ".mp4", ".m4a", ".mp3", ".wav", ".flac", ".aac":
		return "voice" + ext
	}
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch base {
	case "audio/webm":
		return "voice.webm"
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "voice.m4a"
	case "audio/mpeg", "audio/mp3":
		return "voice.mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "voice.wav"
	case "audio/flac", "audio/x-flac":
		return "voice.flac"
	case "audio/aac":
		return "voice.aac"
	case "audio/opus":
		return "voice.opus"
	default:
		return "voice.ogg"
	}
}

// buildSilentWAVProbe 生成 0.3 秒 16kHz 单声道静音 WAV，供管理端「测试模型」验证 STT 上游连通性。
func buildSilentWAVProbe() []byte {
	const (
		sampleRate    = 16000
		numChannels   = 1
		bitsPerSample = 16
		durationMs    = 300
	)
	numSamples := sampleRate * durationMs / 1000
	dataSize := uint32(numSamples * numChannels * (bitsPerSample / 8))
	byteRate := uint32(sampleRate * numChannels * (bitsPerSample / 8))
	blockAlign := uint16(numChannels * (bitsPerSample / 8))

	buf := bytes.NewBuffer(make([]byte, 0, 44+int(dataSize)))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36)+dataSize)
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(numChannels))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, byteRate)
	_ = binary.Write(buf, binary.LittleEndian, blockAlign)
	_ = binary.Write(buf, binary.LittleEndian, uint16(bitsPerSample))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, dataSize)
	buf.Write(make([]byte, int(dataSize)))
	return buf.Bytes()
}
