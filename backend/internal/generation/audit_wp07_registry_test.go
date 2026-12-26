package generation

import (
	"os"
	"path/filepath"
	"testing"
)

func resetWP07OfficialFallback() {
	officialFallbackRegistryMu.Lock()
	officialFallbackRegistry = emptyProtocolRegistry
	officialFallbackRegistryLoaded = false
	officialFallbackRegistryMu.Unlock()
}

func TestLoadOfficialFallbackRegistrySkipsCorruptPackageAndCaches(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "a6api.yingce-plugin"))
	if err != nil {
		t.Skipf("official plugin fixture unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a6api.yingce-plugin"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.yingce-plugin"), []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", dir)
	resetWP07OfficialFallback()
	t.Cleanup(resetWP07OfficialFallback)

	registry := LoadOfficialFallbackRegistry()
	if got := len(registry.List("", "", true)); got == 0 {
		t.Fatal("valid official plugin was dropped because of a corrupt sibling package")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if again := LoadOfficialFallbackRegistry(); again != registry {
		t.Fatal("LoadOfficialFallbackRegistry reloaded the directory instead of using the cache")
	}
}
