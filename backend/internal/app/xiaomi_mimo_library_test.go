package app

import "testing"

func TestXiaomiMiMoOfficialLibraryBootstrap(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	registry := center.registrySnapshot()
	for _, id := range []string{"xiaomi-mimo-chat", "xiaomi-mimo-responses", "xiaomi-mimo-anthropic", "xiaomi-mimo-asr", "xiaomi-mimo-tts"} {
		if _, ok := registry.Resolve(id); !ok {
			t.Fatalf("official standalone provider missing: %s", id)
		}
	}
}
