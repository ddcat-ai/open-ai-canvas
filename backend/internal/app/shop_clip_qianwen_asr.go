package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"

	"yingce/backend/internal/eventstream"
	"yingce/backend/internal/protocol"
)

const qianwenASRProtocol = "qianwenai-maas-asr"

func (s *Service) transcribeClipQianwen(ctx context.Context, provider providerConfig, wavPath, language string) ([]timelineTranscriptionSegment, error) {
	adapter, ok := provider.registry.Resolve(provider.InterfaceType)
	if !ok {
		return nil, errClipASRRequest
	}
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		return nil, errClipASRRequest
	}
	options := map[string]any{"sample_rate": "16000"}
	if language != "" {
		options["language_hints"] = []string{language}
	}
	spec, err := adapter.BuildCreate(ctx, protocol.RequestContext{Request: protocol.GenerationRequest{
		Capability: protocol.CapabilityAudio, Model: provider.Model, Operation: "transcribe-segments",
		Audios: []protocol.MediaReference{{
			Kind: "audio", MIMEType: "audio/wav", DataURL: "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav),
		}},
		ProviderOptions: map[string]map[string]any{provider.InterfaceType: options},
	}})
	if err != nil {
		return nil, errClipASRRequest
	}
	// 千问 ASR 在音频渠道按上游返回的输入、输出 Token 计量。
	ctx, meter := s.meterVideoReplicationCall(ctx, "asr", "audio", &provider, 1)
	defer s.settleVideoReplicationMeter(meter)
	raw, contentType, err := executeProtocolBinaryRequest(withProviderProtocol(ctx, adapter.Metadata()), provider, spec)
	if err != nil {
		return nil, errClipASRRequest
	}
	return decodeClipQianwenASR(raw, contentType)
}

type qianwenASRSentence struct {
	ID    int    `json:"sentence_id"`
	Begin *int64 `json:"begin_time"`
	End   *int64 `json:"end_time"`
	Final bool   `json:"sentence_end"`
	Text  string `json:"text"`
}

func decodeClipQianwenASR(raw []byte, contentType string) ([]timelineTranscriptionSegment, error) {
	var sentences []qianwenASRSentence
	consume := func(data []byte) error {
		var frame struct {
			Code   string `json:"code"`
			Output struct {
				Sentence  *qianwenASRSentence  `json:"sentence"`
				Sentences []qianwenASRSentence `json:"sentences"`
			} `json:"output"`
		}
		if json.Unmarshal(data, &frame) != nil || frame.Code != "" {
			return errClipASRRequest
		}
		// sentences 是完整快照。sentence 只更新当前句，不能拼接累计的 output.text。
		if frame.Output.Sentences != nil {
			sentences = frame.Output.Sentences
			return nil
		}
		seg := frame.Output.Sentence
		if seg == nil || seg.ID < 1 || seg.ID > len(sentences)+1 {
			return errClipASRTimestamps
		}
		if seg.ID == len(sentences)+1 {
			sentences = append(sentences, *seg)
		} else {
			sentences[seg.ID-1] = *seg
		}
		return nil
	}

	if strings.HasPrefix(contentType, "text/event-stream") {
		var decoder eventstream.Decoder
		var err error
		decoder.Feed(raw, func(_ string, data string) {
			if err == nil {
				err = consume([]byte(data))
			}
		})
		if err != nil {
			return nil, err
		}
	} else if err := consume(raw); err != nil {
		return nil, err
	}
	if sentences == nil {
		return nil, errClipASRTimestamps
	}
	segments := make([]timelineTranscriptionSegment, 0, len(sentences))
	for _, seg := range sentences {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		if !seg.Final || seg.Begin == nil || seg.End == nil || *seg.Begin < 0 || *seg.End <= *seg.Begin {
			return nil, errClipASRTimestamps
		}
		segments = append(segments, timelineTranscriptionSegment{StartMs: *seg.Begin, EndMs: *seg.End, Text: text})
	}
	return segments, nil
}
