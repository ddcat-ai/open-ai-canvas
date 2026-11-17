// Run through verify-package.ps1; the Go overlay keeps backend source unchanged.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"

	"yingce/backend/internal/protocol"
)

func main() {
	data, err := os.ReadFile("../plugin-packages/xiaomi-mimo/combined/xiaomi-mimo.yingce-plugin")
	must(err)
	pkg, err := protocol.ParsePluginPackage(data)
	must(err)
	providers, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil)
	must(err)
	if len(providers) != 5 {
		panic(fmt.Sprintf("expected five providers, got %d", len(providers)))
	}
	for _, provider := range providers {
		metadata := provider.Metadata()
		fmt.Printf("Loaded %s\n", metadata.ID)
	}
	fmt.Printf("PASS ParsePluginPackage + LoadInstalledProviders: %d providers, %d manifest bytes, %d package entries\n", len(providers), len(pkg.ManifestRaw), len(pkg.Files))
	for _, provider := range providers {
		id := provider.Metadata().ID
		standaloneRaw, err := os.ReadFile("../plugin-packages/"+id+".yingce-plugin")
		must(err)
		standalone, err := protocol.ParsePluginPackage(standaloneRaw)
		must(err)
		if standalone.Manifest.Metadata.ID != id || len(standalone.Manifest.Contributes.Providers) != 1 { panic("standalone identity mismatch: "+id) }
		indented, err := json.MarshalIndent(standalone.Manifest,"    ","  ")
		must(err)
		if len(indented)>protocol.PluginManifestMaxBytes { panic(fmt.Sprintf("%s persisted manifest %d exceeds limit",id,len(indented))) }
		loaded, err := protocol.LoadInstalledProviders(standalone.ManifestRaw,nil)
		must(err)
		if len(loaded)!=1 || loaded[0].Metadata().ID!=id { panic("standalone provider mismatch: "+id) }
		fmt.Printf("PASS standalone Parse/Load %s: persisted manifest %d bytes\n",id,len(indented))
	}
	var examples []struct {
		Valid bool `json:"valid"`
		ProviderID string `json:"providerId"`
		Options map[string]any `json:"options"`
	}
	examplesRaw, err := os.ReadFile("../plugin-packages/xiaomi-mimo/docs/examples.json")
	must(err)
	must(json.Unmarshal(examplesRaw, &examples))
	count := 0
	for _, example := range examples {
		if !example.Valid { continue }
		for _, provider := range providers {
			if provider.Metadata().ID != example.ProviderID { continue }
			model, _ := example.Options["model"].(string)
			if model == "" && example.ProviderID == "xiaomi-mimo-asr" { model = "mimo-v2.5-asr" }
			capability := protocol.CapabilityText
			if example.ProviderID == "xiaomi-mimo-tts" { capability = protocol.CapabilityAudio }
			request := protocol.GenerationRequest{Capability:capability,Model:model,ProviderOptions:map[string]map[string]any{example.ProviderID:example.Options}}
			if example.ProviderID == "xiaomi-mimo-tts" { request.Extra = map[string]any{"audioSpeed":"", "audioVoice":"", "audioFormat":"", "audioInstructions":""} }
			if example.ProviderID == "xiaomi-mimo-asr" { request.Extra = map[string]any{"max_tokens":16384,"max_output_tokens":16384,"max_completion_tokens":16384} }
			spec, err := provider.BuildCreate(context.Background(),protocol.RequestContext{Request:request})
			if err != nil { panic(fmt.Sprintf("BuildCreate %s %s: %v", example.ProviderID,model,err)) }
			expected := make(map[string]any)
			for key,value := range example.Options { expected[key] = value }
			expected["model"] = model
			if !reflect.DeepEqual(spec.Body,expected) { panic(fmt.Sprintf("native payload changed for %s: got %#v expected %#v",example.ProviderID,spec.Body,expected)) }
			count++
		}
	}
	fmt.Printf("PASS BuildCreate preserves complete native payloads: %d examples (including false, zero, null, tools and thinking history)\n",count)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
