package protocol

import (
	"strings"
	"testing"
)

func providerKindManifest(kind, capabilities string) []byte {
	return []byte(`{
		"apiVersion":"yingce.plugin/v2",
		"id":"provider-kind-test","version":"1.0.0","name":"Provider Kind Test","author":"Test","documentation":"# Provider Kind Test",
		"contributes":{"providers":[{"id":"provider-kind-test","label":"Provider Kind Test","kind":"` + kind + `","capabilities":` + capabilities + `,"scopes":["canvas"],"create":{"method":"POST","path":"/tasks"},"response":{"taskIdPaths":["task_id"]}}]}
	}`)
}

func TestManifestProviderKindProjectsToMetadata(t *testing.T) {
	adapter, err := LoadManifest(providerKindManifest("processing", `["video"]`))
	if err != nil {
		t.Fatal(err)
	}
	if !adapter.Metadata().Kind.IsProcessing() {
		t.Fatalf("metadata kind = %q, want processing", adapter.Metadata().Kind)
	}
	generation, err := LoadManifest(providerKindManifest("", `["video"]`))
	if err != nil {
		t.Fatal(err)
	}
	if generation.Metadata().Kind.IsProcessing() {
		t.Fatal("empty kind must stay a generation provider")
	}
}

func TestManifestProviderKindRejectsInvalidDeclarations(t *testing.T) {
	cases := map[string][]byte{
		"unknown kind":            providerKindManifest("transcode", `["video"]`),
		"processing text":         providerKindManifest("processing", `["text"]`),
		"processing multi-output": providerKindManifest("processing", `["video","image"]`),
	}
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadManifest(manifest); err == nil || !strings.Contains(err.Error(), "kind") && !strings.Contains(err.Error(), "processing") {
				t.Fatalf("LoadManifest error = %v, want kind validation failure", err)
			}
		})
	}
}

func TestManifestImageOperation(t *testing.T) {
	for _, tc := range []struct {
		name, kind, capability, operation, want string
		legacy, invalid                         bool
	}{
		{name: "generic image processing", kind: "processing", capability: "image"},
		{name: "explicit image upscale", kind: "processing", capability: "image", operation: "upscale", want: "upscale"},
		{name: "pinned ComfyUI v3", kind: "processing", capability: "image", legacy: true, want: "upscale"},
		{name: "generation with upscale", kind: "generation", capability: "image", operation: "upscale", invalid: true},
		{name: "video with upscale", kind: "processing", capability: "video", operation: "upscale", invalid: true},
		{name: "unknown image operation", kind: "processing", capability: "image", operation: "unknown", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := string(providerKindManifest(tc.kind, `["`+tc.capability+`"]`))
			if tc.operation != "" {
				raw = strings.Replace(raw, `"capabilities":`, `"imageOperation":"`+tc.operation+`","capabilities":`, 1)
			}
			if tc.legacy {
				raw = strings.ReplaceAll(raw, "provider-kind-test", "comfyui-image-upscale")
				raw = strings.Replace(raw, `"version":"1.0.0"`, `"version":"3.0.0"`, 1)
			}
			adapter, err := LoadManifest([]byte(raw))
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "imageOperation") {
					t.Fatalf("LoadManifest error = %v, want imageOperation validation failure", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := adapter.Metadata().ImageOperation; got != tc.want {
				t.Fatalf("image operation = %q, want %q", got, tc.want)
			}
		})
	}
}
