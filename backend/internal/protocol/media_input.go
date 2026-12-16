package protocol

import (
	"encoding/base64"
	"fmt"
	"mime"
	"net/url"
	"path"
	"strings"
)

// ValidateMediaInputCapabilities validates an explicit provider input contract.
// Limits are per item except MaxCount, which covers history and current input.
func ValidateMediaInputCapabilities(capabilities map[string]MediaInputCapability) error {
	for kind, capability := range capabilities {
		if kind != "image" && kind != "video" && kind != "audio" {
			return fmt.Errorf("unsupported input media kind %q", kind)
		}
		if len(capability.Transports) == 0 || len(capability.MIMETypes) == 0 {
			return fmt.Errorf("input media %s requires transports and mimeTypes", kind)
		}
		if capability.MaxCount < 0 || capability.MaxBytes < 0 || capability.MaxEncodedBytes < 0 || capability.MaxDurationSeconds < 0 {
			return fmt.Errorf("input media %s limits must be positive when specified", kind)
		}
		seen := map[string]bool{}
		for _, transport := range capability.Transports {
			if (transport != "url" && transport != "data-uri") || seen[transport] {
				return fmt.Errorf("invalid or duplicate input media %s transport %q", kind, transport)
			}
			seen[transport] = true
		}
		seen = map[string]bool{}
		for _, value := range capability.MIMETypes {
			parsed, params, err := mime.ParseMediaType(value)
			if err != nil || len(params) != 0 || parsed != value || !strings.HasPrefix(parsed, kind+"/") || strings.Contains(parsed, "*") || seen[value] {
				return fmt.Errorf("invalid or duplicate input media %s MIME %q", kind, value)
			}
			seen[value] = true
		}
		if capability.IncludesAudio && kind != "video" {
			return fmt.Errorf("includesAudio requires video input media")
		}
	}
	return nil
}

func cloneMediaInputCapabilities(values map[string]MediaInputCapability) map[string]MediaInputCapability {
	if values == nil {
		return nil
	}
	result := make(map[string]MediaInputCapability, len(values))
	for kind, value := range values {
		value.Transports = append([]string(nil), value.Transports...)
		value.MIMETypes = append([]string(nil), value.MIMETypes...)
		result[kind] = value
	}
	return result
}

// Audio processing providers receive the same audios array the template uses,
// including the Inputs-only projection. Speech synthesis has no such contract.
func validateManifestMediaInputs(request GenerationRequest, metadata Metadata, env map[string]any) error {
	if _, declared := metadata.InputMedia["audio"]; !declared || !metadata.Kind.IsProcessing() || !hasCapability(metadata.Categories, CapabilityAudio) {
		return ValidateTextMediaInputs(request, metadata.InputMedia, metadata.ID)
	}
	if request.Capability != "" && request.Capability != CapabilityAudio {
		return fmt.Errorf("protocol %s requires an audio request", metadata.ID)
	}
	values := manifestObject(env["request"])
	audios := manifestArray(values["audios"])
	parts := make([]any, 0, len(audios))
	for _, raw := range audios {
		audio := manifestObject(raw)
		part := manifestTextPart(map[string]any{"type": "audio_url", "audio_url": audio["value"], "mimeType": audio["mimeType"]})
		info := manifestObject(audio["metadata"])
		part["durationMs"], part["sizeBytes"] = info["durationMs"], info["sizeBytes"]
		parts = append(parts, part)
	}
	return validateMediaParts(request, parts, metadata.InputMedia, metadata.ID)
}

// ValidateTextMediaInputs applies the same normalized media projection as manifest
// templates, including historical blocks. It never downloads URL media. Hosts must
// populate MIMEType and metadata.sizeBytes (or bytes)/durationMs after resolving assets
// and enforce their own limits when remote media metadata is unavailable.
// Pass the selected provider ID to honor its audio_format option for opaque URLs;
// without an ID no providerOptions namespace is read.
func ValidateTextMediaInputs(request GenerationRequest, capabilities map[string]MediaInputCapability, providerID ...string) error {
	if request.Capability != CapabilityText {
		return nil
	}
	if err := ValidateMediaInputCapabilities(capabilities); err != nil {
		return err
	}
	values := manifestRequestValues(request)
	input, _ := values["textInput"].(map[string]any)
	return validateMediaParts(request, manifestArray(input["parts"]), capabilities, providerID...)
}

func validateMediaParts(request GenerationRequest, parts []any, capabilities map[string]MediaInputCapability, providerID ...string) error {
	counts := map[string]int{}
	for _, raw := range parts {
		part, _ := raw.(map[string]any)
		kind := manifestString(part["type"])
		capability, declared := capabilities[kind]
		if kind == "video" && !declared {
			return fmt.Errorf("protocol does not declare video input support")
		}
		if !declared {
			continue
		} // Preserve legacy image/audio behavior until declared.
		counts[kind]++
		fail := func(reason string) error { return fmt.Errorf("%s input %d: %s", kind, counts[kind], reason) }
		if part["valid"] != true {
			return fail("invalid media reference")
		}
		transport := "url"
		if part["isInline"] == true {
			transport = "data-uri"
		}
		if !mediaInputContains(capability.Transports, transport) {
			return fail("unsupported transport " + transport)
		}
		mediaType := manifestString(part["mimeType"])
		// Match manifest precedence: explicit MIME, selected provider format,
		// then URL extension. Never inspect another provider's namespace.
		if mediaType == "" && kind == "audio" && len(providerID) > 0 {
			mediaType = audioInputFormatMIME(manifestString(request.ProviderOptions[providerID[0]]["audio_format"]))
		}
		if mediaType == "" {
			mediaType = textMediaURLMIME(manifestString(part["value"]), kind)
		}
		if !mediaInputContains(capability.MIMETypes, mediaType) {
			return fail("unsupported or unknown MIME type")
		}
		if capability.MaxCount > 0 && counts[kind] > capability.MaxCount {
			return fail("media count exceeds maxCount")
		}
		size := manifestFloat(part["sizeBytes"])
		if transport == "data-uri" {
			value := manifestString(part["value"])
			if capability.MaxEncodedBytes > 0 && int64(len(value)) > capability.MaxEncodedBytes {
				return fail("encoded Data URI exceeds maxEncodedBytes")
			}
			decoded, err := base64.StdEncoding.Strict().DecodeString(manifestString(part["data"]))
			if err != nil {
				return fail("invalid Base64")
			}
			size = float64(len(decoded))
		}
		if capability.MaxBytes > 0 && size > float64(capability.MaxBytes) {
			return fail("original media exceeds maxBytes")
		}
		if capability.MaxDurationSeconds > 0 && manifestFloat(part["durationMs"])/1000 > float64(capability.MaxDurationSeconds) {
			return fail("media duration exceeds maxDurationSeconds")
		}
	}
	return nil
}

func mediaInputContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func audioInputFormatMIME(format string) string {
	switch strings.ToLower(format) {
	case "wav", "wave":
		return "audio/wav"
	case "mp3", "mpeg":
		return "audio/mpeg"
	case "flac":
		return "audio/flac"
	case "aac":
		return "audio/aac"
	case "ogg":
		return "audio/ogg"
	case "opus":
		return "audio/opus"
	case "mp4", "m4a":
		return "audio/mp4"
	case "amr":
		return "audio/amr"
	case "3gp", "3gpp":
		return "audio/3gpp"
	case "webm":
		return "audio/webm"
	}
	return ""
}

func textMediaURLMIME(value, kind string) string {
	u, err := url.Parse(value)
	if err != nil {
		return ""
	}
	extension := strings.ToLower(path.Ext(u.Path))
	if kind == "audio" {
		return audioInputFormatMIME(strings.TrimPrefix(extension, "."))
	}
	switch extension {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mpeg", ".mpg":
		return "video/mpeg"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".flv":
		return "video/x-flv"
	case ".3gp":
		return "video/3gpp"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".aac":
		return "audio/aac"
	case ".m4a":
		return "audio/mp4"
	}
	return ""
}
