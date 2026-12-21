package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type JianyingConfig struct {
	Enabled   bool   `json:"enabled"`
	DraftsDir string `json:"draftsDir,omitempty"`
}

type RAGConfig struct {
	Enabled   bool     `json:"enabled"`
	Provider  string   `json:"provider"` // local_folder | dify | ragflow | http_json
	BaseURL   string   `json:"baseUrl,omitempty"`
	APIKey    string   `json:"apiKey,omitempty"` // stays strictly on this machine
	DatasetID string   `json:"datasetId,omitempty"`
	LocalDirs []string `json:"localDirs,omitempty"` // stays strictly on this machine
}

type ComfyUIConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"baseUrl,omitempty"`
}

type Config struct {
	Jianying JianyingConfig `json:"jianying"`
	RAG      RAGConfig      `json:"rag"`
	ComfyUI  ComfyUIConfig  `json:"comfyui"`
}

type DetectReport struct {
	JianyingDraftsDir   string `json:"jianyingDraftsDir,omitempty"`
	JianyingDraftsCount int    `json:"jianyingDraftsCount"`
	ComfyUIOnline       bool   `json:"comfyuiOnline"`
	OllamaOnline        bool   `json:"ollamaOnline"`
	VLLMOnline          bool   `json:"vllmOnline"`
	SGLangOnline        bool   `json:"sglangOnline"`
	QdrantOnline        bool   `json:"qdrantOnline"`
	RAGFlowOnline       bool   `json:"ragflowOnline"`
	EagleOnline         bool   `json:"eagleOnline"`
}

func DefaultConfig() Config {
	return Config{
		Jianying: JianyingConfig{Enabled: false},
		RAG:      RAGConfig{Enabled: false, Provider: "local_folder"},
		ComfyUI:  ComfyUIConfig{Enabled: false, BaseURL: "http://127.0.0.1:8188"},
	}
}

func ConfigPath(homeDir string) string {
	return filepath.Join(homeDir, "adapters.json")
}

func LoadConfig(homeDir string) (Config, error) {
	raw, err := os.ReadFile(ConfigPath(homeDir))
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return DefaultConfig(), err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return DefaultConfig(), err
	}
	if strings.TrimSpace(cfg.RAG.Provider) == "" {
		cfg.RAG.Provider = "local_folder"
	}
	if strings.TrimSpace(cfg.ComfyUI.BaseURL) == "" {
		cfg.ComfyUI.BaseURL = "http://127.0.0.1:8188"
	}
	return cfg, nil
}

func SaveConfig(homeDir string, cfg Config) error {
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := ConfigPath(homeDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, ConfigPath(homeDir))
}

func EnabledNames(homeDir string) []string {
	cfg, err := LoadConfig(homeDir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, 3)
	if cfg.Jianying.Enabled {
		out = append(out, "jianying")
	}
	if cfg.RAG.Enabled {
		out = append(out, "rag")
	}
	if cfg.ComfyUI.Enabled {
		out = append(out, "comfyui")
	}
	return out
}

func DetectJianyingDraftsDir() (string, int) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", 0
	}
	candidates := []string{
		filepath.Join(home, "Movies", "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
		filepath.Join(home, "Movies", "CapCut", "User Data", "Projects", "com.lveditor.draft"),
	}
	if runtime.GOOS == "windows" {
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidates = append([]string{
				filepath.Join(localApp, "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
				filepath.Join(localApp, "CapCut", "User Data", "Projects", "com.lveditor.draft"),
			}, candidates...)
		}
	}
	for _, dir := range candidates {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		count := 0
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				count++
			}
		}
		return dir, count
	}
	return "", 0
}

func Detect(ctx context.Context) DetectReport {
	dir, count := DetectJianyingDraftsDir()
	return DetectReport{
		JianyingDraftsDir:   dir,
		JianyingDraftsCount: count,
		ComfyUIOnline:       ping(ctx, "http://127.0.0.1:8188/system_stats"),
		OllamaOnline:        ping(ctx, "http://127.0.0.1:11434/api/tags"),
		VLLMOnline:          ping(ctx, "http://127.0.0.1:8000/v1/models"),
		SGLangOnline:        ping(ctx, "http://127.0.0.1:30000/v1/models"),
		QdrantOnline:        ping(ctx, "http://127.0.0.1:6333/readyz"),
		RAGFlowOnline:       ping(ctx, "http://127.0.0.1:9380/api/v1/system/healthz"),
		EagleOnline:         ping(ctx, "http://127.0.0.1:41595/api/application/info"),
	}
}

func ping(ctx context.Context, rawURL string) bool {
	cctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Timeout: 600 * time.Millisecond}).Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}
