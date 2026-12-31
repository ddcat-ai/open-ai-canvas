//go:build darwin

package identity

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"strings"
)

const macKeychainService = "ai.yingce.bridge"

func platformKeystoreName() string { return "macos-keychain" }

func saveSecret(account, fallbackPath string, data []byte) (string, error) {
	encoded := hex.EncodeToString(data)
	cmd := exec.Command("/usr/bin/security", "add-generic-password", "-U", "-s", macKeychainService, "-a", account, "-w", encoded)
	if err := cmd.Run(); err == nil {
		_ = os.Remove(fallbackPath)
		return "macos-keychain", nil
	}
	// Fallback only when Keychain is unavailable (e.g. headless CI session).
	if err := writeFallbackSecret(fallbackPath, data); err != nil {
		return "", err
	}
	return "file-0600-fallback", nil
}

func loadSecret(account, fallbackPath string) ([]byte, string, error) {
	var out bytes.Buffer
	cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", macKeychainService, "-a", account, "-w")
	cmd.Stdout = &out
	if err := cmd.Run(); err == nil {
		raw, derr := hex.DecodeString(strings.TrimSpace(out.String()))
		if derr == nil {
			return raw, "macos-keychain", nil
		}
	}
	raw, err := readFallbackSecret(fallbackPath)
	if err != nil {
		return nil, "macos-keychain", err
	}
	return raw, "file-0600-fallback", nil
}

func deleteSecret(account, fallbackPath string) error {
	_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", macKeychainService, "-a", account).Run()
	return os.Remove(fallbackPath)
}
