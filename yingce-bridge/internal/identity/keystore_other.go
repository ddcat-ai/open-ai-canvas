//go:build !darwin && !windows

package identity

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"strings"
)

func platformKeystoreName() string { return "linux-secret-service" }

func saveSecret(account, fallbackPath string, data []byte) (string, error) {
	if _, err := exec.LookPath("secret-tool"); err == nil {
		cmd := exec.Command("secret-tool", "store", "--label=Yingpix Bridge", "service", "yingpix-bridge", "account", account)
		cmd.Stdin = strings.NewReader(hex.EncodeToString(data))
		if err := cmd.Run(); err == nil {
			_ = os.Remove(fallbackPath)
			return "linux-secret-service", nil
		}
	}
	// Headless GPU servers typically have no Secret Service daemon; warn explicitly via status.
	if err := writeFallbackSecret(fallbackPath, data); err != nil {
		return "", err
	}
	return "file-0600-fallback", nil
}

func loadSecret(account, fallbackPath string) ([]byte, string, error) {
	if _, err := exec.LookPath("secret-tool"); err == nil {
		var out bytes.Buffer
		cmd := exec.Command("secret-tool", "lookup", "service", "yingpix-bridge", "account", account)
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil {
			raw, derr := hex.DecodeString(strings.TrimSpace(out.String()))
			if derr == nil && len(raw) > 0 {
				return raw, "linux-secret-service", nil
			}
		}
	}
	raw, err := readFallbackSecret(fallbackPath)
	if err != nil {
		return nil, "file-0600-fallback", err
	}
	return raw, "file-0600-fallback", nil
}

func deleteSecret(account, fallbackPath string) error {
	if _, err := exec.LookPath("secret-tool"); err == nil {
		_ = exec.Command("secret-tool", "clear", "service", "yingpix-bridge", "account", account).Run()
	}
	return os.Remove(fallbackPath)
}
