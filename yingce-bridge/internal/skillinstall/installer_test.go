package skillinstall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSkillPackOfflineAndDetect(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".cursor"), 0o755)

	results, err := InstallSkillPack(context.Background(), nil, home, "all", "https://your-yingce-domain")
	if err != nil {
		t.Fatalf("InstallSkillPack failed: %v", err)
	}
	if len(results) != len(supportedAgents) {
		t.Fatalf("expected %d results, got %d", len(supportedAgents), len(results))
	}

	statuses, err := DetectAgents(home)
	if err != nil {
		t.Fatalf("DetectAgents failed: %v", err)
	}
	foundClaude := false
	for _, st := range statuses {
		if st.ID == "claude" {
			foundClaude = true
			if !st.Detected || !st.SkillInstalled || st.SkillVersion != BundleVersion {
				t.Fatalf("unexpected claude status: %#v", st)
			}
		}
	}
	if !foundClaude {
		t.Fatalf("claude missing from DetectAgents")
	}
}

func TestInstallMCPConfigPreservesExistingEntries(t *testing.T) {
	home := t.TempDir()
	// Pre-populate ~/.cursor/mcp.json with another server.
	cursorDir := filepath.Join(home, ".cursor")
	_ = os.MkdirAll(cursorDir, 0o755)
	_ = os.WriteFile(filepath.Join(cursorDir, "mcp.json"), []byte(`{"mcpServers":{"other":{"command":"other-bin"}}}`), 0o600)

	path, err := InstallMCPConfig(home, "cursor", "/usr/local/bin/yingpix-bridge")
	if err != nil {
		t.Fatalf("InstallMCPConfig cursor failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatalf("existing server entry was lost: %s", string(raw))
	}
	if _, ok := servers["yingce"]; !ok {
		t.Fatalf("yingce server entry missing: %s", string(raw))
	}

	// Test Codex TOML idempotency.
	codexPath, err := InstallMCPConfig(home, "codex", "/usr/local/bin/yingpix-bridge")
	if err != nil {
		t.Fatalf("InstallMCPConfig codex failed: %v", err)
	}
	_, err = InstallMCPConfig(home, "codex", "/opt/bin/yingpix-bridge")
	if err != nil {
		t.Fatalf("second InstallMCPConfig codex failed: %v", err)
	}
	tomlBytes, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(tomlBytes), "[mcp_servers.yingpix]") != 1 || !strings.Contains(string(tomlBytes), "/opt/bin/yingpix-bridge") {
		t.Fatalf("unexpected codex config.toml:\n%s", string(tomlBytes))
	}
}
