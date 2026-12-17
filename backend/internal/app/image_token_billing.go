package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ImageTokenEstimate describes the conservative pre-authorization token breakdown
// for OpenAI-compatible image models before upstream returns exact usage.
// It never measures raw base64 reference image bytes as text.
type ImageTokenEstimate struct {
	InputImages       int64 `json:"inputImages"`
	OutputImages      int64 `json:"outputImages"`
	TextInputTokens   int64 `json:"textInputTokens"`
	ImageInputTokens  int64 `json:"imageInputTokens"`
	TextOutputTokens  int64 `json:"textOutputTokens"`
	ImageOutputTokens int64 `json:"imageOutputTokens"`
	TotalTokens       int64 `json:"totalTokens"`
}

const (
	defaultImagePromptBaselineTokens  int64 = 64
	minImagePromptTokens              int64 = 16
	layeredPromptInstructionTokens    int64 = 200
	estimatedTokensPerInputImage      int64 = 1024
	estimatedTextOutputTokensPerImage int64 = 256
	maxImageTokenBillingCount         int64 = 128
)

func estimateImageTokens(input map[string]any) tokenBillingEstimate {
	detail, err := estimateImageTokenUsage(input)
	if err != nil {
		return tokenBillingEstimate{Err: err}
	}
	return tokenBillingEstimate{
		InputTokens:  detail.TextInputTokens + detail.ImageInputTokens,
		OutputTokens: detail.TextOutputTokens + detail.ImageOutputTokens,
		Image:        detail,
	}
}

func estimateImageTokenUsage(input map[string]any) (*ImageTokenEstimate, error) {
	config, _ := input["config"].(map[string]any)
	capabilityOptions, _ := input["capabilityOptions"].(map[string]any)
	imageParams, _ := config["imageParameters"].(map[string]any)
	providerOptions, _ := config["providerOptions"].(map[string]any)
	openAIOptions, _ := providerOptions["openai-image"].(map[string]any)

	option := func(keys ...string) string {
		for _, source := range []map[string]any{capabilityOptions, imageParams, openAIOptions, config} {
			if source == nil {
				continue
			}
			for _, key := range keys {
				if value, exists := source[key]; exists && value != nil {
					if text := strings.TrimSpace(fmt.Sprint(value)); text != "" && text != "<nil>" {
						return text
					}
				}
			}
		}
		return ""
	}

	inputImages := countImageInputMedia(input["referenceImages"])
	if mask, exists := input["mask"]; exists && mask != nil {
		inputImages++
	}
	if inputImages < 0 || inputImages > maxImageTokenBillingCount {
		return nil, BadAuthRequest("图片输入张数超出计费范围")
	}

	layered, layerCount := imageLayeringEstimateCount(input, capabilityOptions, config)
	outputImages := int64(1)
	if layered && layerCount >= 3 && layerCount <= 6 {
		outputImages = layerCount
	} else if parseBool(option("layerDecomposition", "layer_decomposition"), false) {
		outputImages = 30
		if raw := option("maxImages", "max_images"); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed < 2 || parsed > 100 {
				return nil, BadAuthRequest("图层拆分最多输出张数须为 2 到 100")
			}
			outputImages = parsed
		}
	} else if raw := option("count", "n"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 1 || parsed > maxImageTokenBillingCount {
			return nil, BadAuthRequest("图片输出张数无效")
		}
		outputImages = parsed
	}

	textInput := estimateImagePromptTokens(stringValue(input["prompt"]), stringValue(config["systemPrompt"]), layered)
	imageInput := inputImages * estimatedTokensPerInputImage

	quality := strings.ToLower(option("quality"))
	perImageOutput := baseImageOutputTokens(quality)
	scalePercent := imageOutputSizeScalePercent(option("size"), option("imageResolution", "resolution"))
	perImageOutput = (perImageOutput*scalePercent + 99) / 100

	if strings.EqualFold(option("outputFormat", "output_format"), "gif") {
		frames := int64(9)
		if raw := option("frameCount", "frame_count"); raw != "" {
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed >= 2 && parsed <= 16 {
				frames = parsed
			}
		}
		perImageOutput *= frames
	}

	if perImageOutput > math.MaxInt64/outputImages {
		return nil, BadAuthRequest("图片 Token 预估用量超出范围")
	}
	imageOutput := perImageOutput * outputImages
	textOutput := estimatedTextOutputTokensPerImage * outputImages
	total := textInput + imageInput + textOutput + imageOutput
	return &ImageTokenEstimate{
		InputImages:       inputImages,
		OutputImages:      outputImages,
		TextInputTokens:   textInput,
		ImageInputTokens:  imageInput,
		TextOutputTokens:  textOutput,
		ImageOutputTokens: imageOutput,
		TotalTokens:       total,
	}, nil
}

func countImageInputMedia(raw any) int64 {
	switch values := raw.(type) {
	case []any:
		return int64(len(values))
	case []map[string]any:
		return int64(len(values))
	case []providerMedia:
		return int64(len(values))
	default:
		return 0
	}
}

func imageLayeringEstimateCount(input, capabilityOptions, config map[string]any) (bool, int64) {
	var count int64
	if raw, ok := input["layering"].(map[string]any); ok {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw["layerCount"])), 10, 64); err == nil {
			return true, parsed
		}
		return true, 0
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		if settings, ok := metadata["layeredGeneration"].(map[string]any); ok && settings["enabled"] == true {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(settings["layerCount"])), 10, 64); err == nil {
				count = parsed
			}
			return true, count
		}
	}
	for _, source := range []map[string]any{capabilityOptions, config} {
		if source == nil {
			continue
		}
		if raw, exists := source[ImageOptionLayerCount]; exists && raw != nil {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw)), 10, 64); err == nil && parsed > 0 {
				return true, parsed
			}
		}
	}
	return false, 0
}

func estimateImagePromptTokens(prompt, systemPrompt string, layered bool) int64 {
	combined := strings.TrimSpace(strings.TrimSpace(systemPrompt) + "\n" + strings.TrimSpace(prompt))
	if combined == "" {
		return defaultImagePromptBaselineTokens
	}
	var asciiCount, nonASCIICount int64
	for _, r := range combined {
		if r < utf8.RuneSelf {
			asciiCount++
		} else {
			nonASCIICount++
		}
	}
	tokens := (asciiCount+3)/4 + (nonASCIICount*3+1)/2
	if tokens < minImagePromptTokens {
		tokens = minImagePromptTokens
	}
	if layered {
		tokens += layeredPromptInstructionTokens
	}
	return tokens
}

// baseImageOutputTokens covers both GPT Image 1/1.5 (272/1056/4160 at 1024x1024)
// and GPT Image 2.5/2.6 (~823/1449/1756/3122/7024 at 1024x1024) conservatively.
func baseImageOutputTokens(quality string) int64 {
	switch quality {
	case "low":
		return 1024
	case "medium":
		return 1600
	case "max":
		return 7168
	case "high", "xhigh", "", "auto":
		return 4160
	default:
		return 4160
	}
}

func imageOutputSizeScalePercent(size, resolution string) int64 {
	raw := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(size, "×", "x")))
	scale := int64(100)
	if wText, hText, ok := strings.Cut(raw, "x"); ok {
		w, ew := strconv.ParseInt(strings.TrimSpace(wText), 10, 64)
		h, eh := strconv.ParseInt(strings.TrimSpace(hText), 10, 64)
		if ew == nil && eh == nil && w > 0 && h > 0 && w <= 100_000 && h <= 100_000 {
			pixels := w * h
			switch {
			case pixels > 8_000_000:
				return 400
			case pixels > 2_000_000:
				return 200
			case pixels > 1_048_576:
				return 150
			default:
				return 100
			}
		}
	} else if wText, hText, ok := strings.Cut(raw, ":"); ok {
		w, ew := strconv.ParseFloat(strings.TrimSpace(wText), 64)
		h, eh := strconv.ParseFloat(strings.TrimSpace(hText), 64)
		if ew == nil && eh == nil && w > 0 && h > 0 && w != h {
			scale = 150
		}
	}
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "4k":
		scale = max(scale, 400)
	case "2k":
		scale = max(scale, 200)
	case "1.5k":
		scale = max(scale, 150)
	}
	return scale
}

func imageProxyRequest(contentType string, body []byte) (ModelRequestIntent, bool, tokenBillingEstimate, error) {
	mediaType, params, _ := mime.ParseMediaType(contentType)
	if strings.HasPrefix(mediaType, "multipart/") && params["boundary"] != "" {
		reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		config := map[string]any{}
		options := map[string]any{}
		prompt := ""
		inputs := 0
		masks := 0
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return ModelRequestIntent{}, false, tokenBillingEstimate{}, BadAuthRequest("无法解析图片计费请求")
			}
			name := part.FormName()
			switch name {
			case "image", "image[]":
				inputs++
			case "mask":
				masks++
			case "prompt":
				raw, _ := io.ReadAll(io.LimitReader(part, 64*1024))
				prompt = string(raw)
			case "size", "quality", "n", "output_format", "frame_count":
				raw, _ := io.ReadAll(io.LimitReader(part, 64))
				value := strings.TrimSpace(string(raw))
				if value != "" {
					if name == "n" {
						config["count"] = value
						options["count"] = value
					} else {
						config[name] = value
						options[name] = value
					}
				}
			}
			_ = part.Close()
		}
		operation := "text_to_image"
		if inputs > 0 || masks > 0 {
			operation = "image_to_image"
		}
		intent := ModelRequestIntent{Capability: "image", Operation: operation, Inputs: map[string]int{"image": inputs}, Options: options}
		if masks > 0 {
			intent.Inputs["mask"] = masks
		}
		input := map[string]any{"mode": "image", "prompt": prompt, "config": config}
		if inputs > 0 {
			input["referenceImages"] = make([]any, inputs)
		}
		if masks > 0 {
			input["mask"] = map[string]any{}
		}
		return intent, true, estimateImageTokens(input), nil
	}
	if json.Valid(body) {
		intent, err := imageProxyIntent(body)
		if err != nil {
			return ModelRequestIntent{}, false, tokenBillingEstimate{}, BadAuthRequest("无法解析图片计费请求")
		}
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		config := map[string]any{}
		for _, key := range []string{"size", "quality", "n", "output_format", "frame_count"} {
			if value, exists := payload[key]; exists && value != nil {
				if key == "n" {
					config["count"] = value
				} else {
					config[key] = value
					intent.Options[key] = value
				}
			}
		}
		if intent.Inputs["image"] > 0 {
			intent.Operation = "image_to_image"
		} else {
			intent.Operation = "text_to_image"
		}
		input := map[string]any{"mode": "image", "prompt": stringValue(payload["prompt"]), "config": config}
		if intent.Inputs["image"] > 0 {
			input["referenceImages"] = make([]any, intent.Inputs["image"])
		}
		return intent, true, estimateImageTokens(input), nil
	}
	return ModelRequestIntent{}, false, estimateImageTokens(map[string]any{"mode": "image"}), nil
}
