package model

import (
	"bytes"
	"encoding/json"
	"errors"
)

// ImageTokenPricing uses the owning model's currency (per 1M tokens); order snapshots use microcredits.
type ImageTokenPricing struct {
	TextInputPriceMicrocredits        int64 `json:"textInputPriceMicrocredits"`
	ImageInputPriceMicrocredits       int64 `json:"imageInputPriceMicrocredits"`
	TextOutputPriceMicrocredits       int64 `json:"textOutputPriceMicrocredits"`
	ImageOutputPriceMicrocredits      int64 `json:"imageOutputPriceMicrocredits"`
	CachedTextInputPriceMicrocredits  int64 `json:"cachedTextInputPriceMicrocredits"`
	CachedImageInputPriceMicrocredits int64 `json:"cachedImageInputPriceMicrocredits"`
}

// Missing core prices must not silently become explicit free prices on write paths.
// Cached input prices are optional (default 0 when omitted) because standalone OpenAI
// Images API endpoints do not apply cached input discounts, but explicit null is rejected.
func (p *ImageTokenPricing) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, key := range []string{
		"textInputPriceMicrocredits",
		"imageInputPriceMicrocredits",
		"textOutputPriceMicrocredits",
		"imageOutputPriceMicrocredits",
	} {
		value, exists := fields[key]
		if !exists || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return errors.New("图片 Token 的文本输入、图片输入、文本输出和图片输出单价必须明确填写")
		}
	}
	for _, key := range []string{"cachedTextInputPriceMicrocredits", "cachedImageInputPriceMicrocredits"} {
		if value, exists := fields[key]; exists && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return errors.New("缓存输入 Token 单价不能为 null，不单独计费请留空或填 0")
		}
	}
	type pricing ImageTokenPricing
	var decoded pricing
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	*p = ImageTokenPricing(decoded)
	return nil
}

// ImageTokenUsage captures modality-level token counts from OpenAI-compatible image responses.
// CachedTextInputTokens and CachedImageInputTokens are subsets of TextInputTokens and ImageInputTokens.
// CachedTokensUnassigned is populated only when upstream returned a flat cached_tokens value alongside
// both text and image inputs without modality breakdown.
type ImageTokenUsage struct {
	TextInputTokens        int64  `json:"textInputTokens"`
	ImageInputTokens       int64  `json:"imageInputTokens"`
	TextOutputTokens       int64  `json:"textOutputTokens"`
	ImageOutputTokens      int64  `json:"imageOutputTokens"`
	CachedTextInputTokens  int64  `json:"cachedTextInputTokens"`
	CachedImageInputTokens int64  `json:"cachedImageInputTokens"`
	CachedTokensUnassigned int64  `json:"cachedTokensUnassigned,omitempty"`
	InputDetailsExplicit   bool   `json:"inputDetailsExplicit"`
	OutputDetailsExplicit  bool   `json:"outputDetailsExplicit"`
	Source                 string `json:"source,omitempty"`
}
