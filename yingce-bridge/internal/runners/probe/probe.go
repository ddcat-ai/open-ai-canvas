package probe

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"yingce/bridge/internal/adapters"
	"yingce/bridge/internal/protocol"
)

func Detect(ctx context.Context, keystoreStatus string) protocol.ProbeSummary {
	return DetectWithHome(ctx, "", keystoreStatus)
}

func DetectWithHome(ctx context.Context, homeDir, keystoreStatus string) protocol.ProbeSummary {
	tools := make(map[string]string)
	candidates := []struct {
		name string
		bin  string
		args []string
	}{
		{"ffmpeg", "ffmpeg", []string{"-version"}},
		{"ffprobe", "ffprobe", []string{"-version"}},
		{"git", "git", []string{"--version"}},
		{"node", "node", []string{"--version"}},
		{"npx", "npx", []string{"--version"}},
		{"python", "python3", []string{"--version"}},
		{"blender", "blender", []string{"--version"}},
		{"codex", "codex", []string{"--version"}},
		{"claude", "claude", []string{"--version"}},
	}
	if runtime.GOOS == "windows" {
		candidates = append(candidates,
			struct {
				name string
				bin  string
				args []string
			}{"pwsh", "pwsh.exe", []string{"-NoProfile", "-Command", "$PSVersionTable.PSVersion.ToString()"}},
			struct {
				name string
				bin  string
				args []string
			}{"python", "python.exe", []string{"--version"}},
		)
	}
	for _, c := range candidates {
		if _, exists := tools[c.name]; exists {
			continue
		}
		if ver := probeVersion(ctx, c.bin, c.args...); ver != "" {
			tools[c.name] = ver
		}
	}
	// Detect desktop video-editing suites cleanly without leaking user paths.
	jyDir, jyCount := adapters.DetectJianyingDraftsDir()
	if jyDir != "" {
		tools["jianying"] = "drafts-ready"
	}
	// Loopback-only probes for popular local creative, LLM & RAG runtimes.
	for name, url := range map[string]string{
		"comfyui": "http://127.0.0.1:8188/system_stats",
		"ollama":  "http://127.0.0.1:11434/api/tags",
		"eagle":   "http://127.0.0.1:41595/api/application/info",
		"vllm":    "http://127.0.0.1:8000/v1/models",
		"sglang":  "http://127.0.0.1:30000/v1/models",
		"qdrant":  "http://127.0.0.1:6333/readyz",
		"ragflow": "http://127.0.0.1:9380/api/v1/system/healthz",
	} {
		if pingLoopback(ctx, url) {
			tools[name] = "loopback-online"
		}
	}
	gpuName, gpuVRAM := detectGPU(ctx)
	diskDir := homeDir
	if diskDir == "" {
		if uhome, err := os.UserHomeDir(); err == nil {
			diskDir = uhome
		} else {
			diskDir = "."
		}
	}
	freeMB := detectFreeDiskMB(diskDir)
	var enabledAdapters []string
	if homeDir != "" {
		enabledAdapters = adapters.EnabledNames(homeDir)
	}
	return protocol.ProbeSummary{
		OS:                     runtime.GOOS,
		Arch:                   runtime.GOARCH,
		NumCPU:                 runtime.NumCPU(),
		MemoryMB:               detectMemoryMB(),
		FreeDiskBytes:          freeMB * 1024 * 1024,
		FreeDiskMB:             freeMB,
		GPUName:                gpuName,
		GPUVRAMMB:              gpuVRAM,
		JianyingDraftsDetected: jyDir != "",
		JianyingDraftsCount:    jyCount,
		Adapters:               enabledAdapters,
		DetectedTools:          tools,
		KeystoreStatus:         keystoreStatus,
	}
}

func detectGPU(ctx context.Context) (string, int64) {
	if path, err := exec.LookPath("nvidia-smi"); err == nil {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cctx, path, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits").Output()
		if err == nil {
			line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
			parts := strings.Split(line, ",")
			if len(parts) >= 2 {
				vram, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
				return strings.TrimSpace(parts[0]), vram
			}
		}
	}
	if runtime.GOOS == "darwin" {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cctx, "system_profiler", "SPDisplaysDataType").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "Chipset Model:") {
					return strings.TrimSpace(strings.TrimPrefix(trimmed, "Chipset Model:")), 0
				}
			}
		}
	}
	return "", 0
}

func probeVersion(ctx context.Context, bin string, args ...string) string {
	path, err := exec.LookPath(bin)
	if err != nil {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, path, args...).Output()
	if err != nil && len(out) == 0 {
		return "installed"
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	if len(line) > 80 {
		line = line[:80]
	}
	// Never leak user home paths in tool version strings.
	if strings.Contains(line, "/Users/") || strings.Contains(line, `C:\Users\`) {
		return "installed"
	}
	return line
}

func pingLoopback(ctx context.Context, url string) bool {
	cctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	client := &http.Client{Timeout: 600 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}
