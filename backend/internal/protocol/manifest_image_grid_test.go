package protocol

import "testing"

func TestMediaReferencesFromManifestValueSanitizesImageGridMetadata(t *testing.T) {
	items := []any{
		map[string]any{
			"url":  "https://cdn.example/grid.png",
			"role": "grid",
			"metadata": map[string]any{
				"imageGrid":   map[string]any{"mode": "detect-panels", "extra": "ignored"},
				"sourceKind":  "grid_image_url",
				"secretToken": "must-drop",
			},
		},
		map[string]any{
			"url": "https://cdn.example/invalid.png",
			"metadata": map[string]any{
				"imageGrid":  map[string]any{"mode": "unknown"},
				"sourceKind": "evil",
			},
		},
	}

	refs := mediaReferencesFromManifestValue(items, "image", false)
	if len(refs) != 2 {
		t.Fatalf("len(refs) = %d, want 2", len(refs))
	}
	if refs[0].Role != "grid" {
		t.Fatalf("refs[0].Role = %q, want grid", refs[0].Role)
	}
	gridMeta, ok := refs[0].Metadata["imageGrid"].(map[string]any)
	if !ok || gridMeta["mode"] != "detect-panels" || len(gridMeta) != 1 {
		t.Fatalf("refs[0].Metadata[imageGrid] = %#v", refs[0].Metadata["imageGrid"])
	}
	if refs[0].Metadata["sourceKind"] != "grid_image_url" {
		t.Fatalf("refs[0].Metadata[sourceKind] = %#v", refs[0].Metadata["sourceKind"])
	}
	if _, leaked := refs[0].Metadata["secretToken"]; leaked {
		t.Fatalf("unexpected secretToken leaked: %#v", refs[0].Metadata)
	}
	if refs[1].Metadata != nil {
		t.Fatalf("invalid imageGrid/sourceKind should not populate metadata, got %#v", refs[1].Metadata)
	}
}
