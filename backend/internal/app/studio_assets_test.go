package app

import (
	"strings"
	"testing"
)

func TestStudioCatalogAndScriptUseSameEntry(t *testing.T) {
	catalog, err := new(Service).StudioCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Creatives) == 0 || len(catalog.Skills) == 0 {
		t.Fatal("missing script choices")
	}
	skill := catalog.Skills[0]
	prompt, err := catalog.analysisContext(viralStudioChoices{Skill: skill.ID})
	if err != nil || skill.Guidance == "" || !strings.Contains(prompt, skill.Guidance) {
		t.Fatalf("script skill mismatch: %v", err)
	}
	catalog.Skills[0].Disabled = true
	if _, err := catalog.analysisContext(viralStudioChoices{Skill: skill.ID}); err == nil {
		t.Fatal("accepted a disabled skill")
	}
}

func TestStudioAncientCommerceCreative(t *testing.T) {
	catalog, err := new(Service).StudioCatalog()
	if err != nil {
		t.Fatal(err)
	}
	const id = "ancient-absurd-commerce"
	for _, pick := range []viralStudioChoices{{Creative: id}, {Template: id}} {
		prompt, err := catalog.analysisContext(pick)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"古代反差剧情卖货", "叫卖", "大量同款", "权力交换", "双视角", "禁止虚构功效"} {
			if !strings.Contains(prompt, part) {
				t.Fatalf("missing %s", part)
			}
		}
	}
	for i, e := range catalog.Creatives {
		if e.ID != id {
			continue
		}
		if e.Category != "抖音爆款" || e.CoverLayout != "single" {
			t.Fatal("wrong creative placement")
		}
		catalog.Creatives[i].Disabled = true
	}
	if _, err := catalog.analysisContext(viralStudioChoices{Creative: id}); err == nil {
		t.Fatal("accepted disabled creative")
	}
}

func TestStudioAssetsOnlyAcceptScriptImagesAndSpeech(t *testing.T) {
	metadata := map[string]any{"source": "studio-asset", "studioResourceId": "actor", "messageId": "actor-image", "conversationId": "project"}
	req := CreateTaskRequest{Type: "canvas_image", Operation: "image", Prompt: "角色", LogicalModelID: "model", ClientSubmissionID: "studio-test", Input: map[string]any{"metadata": metadata, "prompt": "角色", "mode": "image"}}
	if err := validateStudioMediaRequest(req, "image"); err != nil {
		t.Fatal(err)
	}
	if err := validateStudioMediaRequest(req, "video"); err == nil {
		t.Fatal("accepted a video task")
	}
	req.Type, req.Operation, req.Input["mode"] = "canvas_audio", "audio", "audio"
	if err := validateStudioMediaRequest(req, "audio"); err == nil {
		t.Fatal("accepted non-speech audio")
	}
	req.Input["config"] = map[string]any{"audioMode": "tts"}
	if err := validateStudioMediaRequest(req, "audio"); err != nil {
		t.Fatal(err)
	}
	metadata["source"] = "other"
	if err := validateStudioMediaRequest(req, "audio"); err == nil {
		t.Fatal("accepted unrelated task metadata")
	}
}
