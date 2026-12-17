package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/eventstream"
	"yingce/backend/internal/protocol"
)

const qianwenASRProtocol = "qianwenai-maas-asr"

func (s *Service) transcribeClipQianwen(ctx context.Context, provider providerConfig, wavPath, language string, hotwords []string) ([]timelineTranscriptionSegment, error) {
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
	if len(hotwords) > 0 {
		vocabulary := make(map[string]any, len(hotwords))
		for _, term := range hotwords {
			vocabulary[term] = 4
		}
		options["vocabulary"] = vocabulary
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
	ID    int              `json:"sentence_id"`
	Begin *int64           `json:"begin_time"`
	End   *int64           `json:"end_time"`
	Final bool             `json:"sentence_end"`
	Text  string           `json:"text"`
	Words []qianwenASRWord `json:"words"`
}

type qianwenASRWord struct {
	Begin       *int64 `json:"begin_time"`
	End         *int64 `json:"end_time"`
	Text        string `json:"text"`
	Punctuation string `json:"punctuation"`
	Fixed       *bool  `json:"fixed"`
}

// Only use the final word list when it accounts for the spoken text exactly.
// Numbers may be normalized differently by the provider. Never replace the transcript.
func (seg qianwenASRSentence) wordTimes(snapshot bool) []transcriptionWord {
	if len(seg.Words) == 0 {
		return nil
	}
	text := shopClipTimingText(seg.Text)
	var through int
	previous := *seg.Begin
	words := make([]transcriptionWord, 0, len(seg.Words))
	for _, word := range seg.Words {
		fixed := word.Fixed != nil && *word.Fixed || word.Fixed == nil && snapshot
		if !fixed || word.Begin == nil || word.End == nil || *word.Begin < previous || *word.End <= *word.Begin || *word.End > *seg.End {
			return nil
		}
		part := shopClipTimingText(word.Text + word.Punctuation)
		if part == "" || !strings.HasPrefix(text, part) {
			return nil
		}
		text = text[len(part):]
		through += utf8.RuneCountInString(part)
		words = append(words, transcriptionWord{Through: through, StartMs: *word.Begin, EndMs: *word.End})
		previous = *word.End
	}
	if text != "" {
		return nil
	}
	return words
}

func decodeClipQianwenASR(raw []byte, contentType string) ([]timelineTranscriptionSegment, error) {
	var sentences []qianwenASRSentence
	var snapshot bool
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
			snapshot = true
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
		segments = append(segments, timelineTranscriptionSegment{StartMs: *seg.Begin, EndMs: *seg.End, Text: text, words: seg.wordTimes(snapshot)})
	}
	return segments, nil
}
