package cloudapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WorkingContext persists the user's currently selected canvas and short-drama project
// so CLI commands can omit repetitive IDs (e.g. `yc canvas use <id>` -> `yc canvas get`).
type WorkingContext struct {
	DefaultCanvasID string    `json:"defaultCanvasId,omitempty"`
	DefaultDramaID  string    `json:"defaultDramaId,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt,omitempty"`
}

func contextPath(homeDir string) string {
	return filepath.Join(homeDir, "context.json")
}

func LoadContext(homeDir string) WorkingContext {
	raw, err := os.ReadFile(contextPath(homeDir))
	if err != nil {
		return WorkingContext{}
	}
	var ctx WorkingContext
	if err := json.Unmarshal(raw, &ctx); err != nil {
		return WorkingContext{}
	}
	return ctx
}

func SaveContext(homeDir string, ctx WorkingContext) error {
	ctx.UpdatedAt = time.Now().UTC()
	raw, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return err
	}
	tmp := contextPath(homeDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, contextPath(homeDir))
}

func ResolveCanvasID(homeDir, explicit string) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("YINGCE_CANVAS_ID")); v != "" {
		return v
	}
	return strings.TrimSpace(LoadContext(homeDir).DefaultCanvasID)
}

func ResolveDramaID(homeDir, explicit string) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("YINGCE_DRAMA_ID")); v != "" {
		return v
	}
	return strings.TrimSpace(LoadContext(homeDir).DefaultDramaID)
}
