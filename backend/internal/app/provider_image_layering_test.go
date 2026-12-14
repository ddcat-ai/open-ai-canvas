package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/protocol"
)

func TestLayeredGenerationUsesCanonicalLayeringInput(t *testing.T) {
	profile := &ImageCapabilityConfig{
		LayeredGeneration: ImageLayeringCapabilityConfig{
			Supported:     true,
			MinLayers:     3,
			MaxLayers:     6,
			DefaultLayers: 4,
		},
	}
	input := canvasGenerationInput{
		Mode:            "image",
		Prompt:          "午后的客厅里，一只猫趴在蓝色毛线球旁",
		ImageCapability: profile,
		Layering: &canvasImageLayering{
			LayerCount:        4,
			LayerDescriptions: []string{"客厅背景", "猫", "蓝色毛线球", "午后标题"},
		},
	}
	plan, layered, err := layeredGenerationRequest(input)
	if err != nil || !layered {
		t.Fatalf("layeredGenerationRequest() = %#v, %v, %v", plan, layered, err)
	}
	if plan.LayerCount != 4 || len(plan.LayerDescriptions) != 4 {
		t.Fatalf("plan = %#v", plan)
	}
	prompt := layeredGenerationPrompt(input.Prompt, plan.LayerCount, plan.LayerDescriptions)
	for _, want := range []string{"恰好 4 张", "1. 背景：客厅背景", "2. 前景 1：猫", "3. 前景 2：蓝色毛线球", "4. 前景 3：午后标题", "alpha=0"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("layered prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestLayeredGenerationAcceptsLegacyMetadataAndRejectsTwoLayers(t *testing.T) {
	profile := &ImageCapabilityConfig{
		LayeredGeneration: ImageLayeringCapabilityConfig{
			Supported:     true,
			MinLayers:     3,
			MaxLayers:     6,
			DefaultLayers: 4,
		},
	}
	legacy := canvasGenerationInput{
		Mode:            "image",
		ImageCapability: profile,
		Metadata: map[string]any{"layeredGeneration": map[string]any{
			"enabled":    true,
			"layerCount": float64(3),
		}},
	}
	plan, layered, err := layeredGenerationRequest(legacy)
	if err != nil || !layered || plan.LayerCount != 3 || plan.LayerDescriptions != nil {
		t.Fatalf("legacy request = %#v, %v, %v", plan, layered, err)
	}

	invalid := legacy
	invalid.Metadata = map[string]any{"layeredGeneration": map[string]any{
		"enabled":    true,
		"layerCount": float64(2),
	}}
	if _, layered, err = layeredGenerationRequest(invalid); err == nil || layered {
		t.Fatalf("two-layer request accepted: layered=%v err=%v", layered, err)
	}
}

func TestTaskInputDerivesLayeredGenerationOperation(t *testing.T) {
	input := map[string]any{
		"mode": "image",
		"layering": map[string]any{
			"layerCount": float64(4),
		},
	}
	layered, err := taskInputRequestsLayeredGeneration(input)
	if err != nil || !layered {
		t.Fatalf("taskInputRequestsLayeredGeneration() = %v, %v", layered, err)
	}
	input["mode"] = "video"
	if _, err = taskInputRequestsLayeredGeneration(input); err == nil {
		t.Fatal("layering must be rejected outside image tasks")
	}
}

func TestLayeredGenerationRouteKeepsLayerCountOutOfProtocolImageParameters(t *testing.T) {
	spec := CapabilitySpec{
		Version:    1,
		Capability: "image",
		Operations: []string{"image", ImageOperationLayeredGeneration},
		ImageParameters: []protocol.ImageParameter{{
			Name:   "size",
			Type:   "string",
			Values: []any{"16:9"},
		}},
		Options: map[string]OptionConstraint{
			"size":                {Values: []any{"16:9"}},
			ImageOptionLayerCount: numericRange(3, 6, 1),
		},
	}
	intent := ModelRequestIntent{
		Capability: "image",
		Operation:  ImageOperationLayeredGeneration,
		Options: map[string]any{
			"size":                "16:9",
			ImageOptionLayerCount: float64(4),
		},
	}
	if match := MatchCapability(spec, intent); !match.Matched {
		t.Fatalf("layered image request rejected: %#v", match)
	}
}
