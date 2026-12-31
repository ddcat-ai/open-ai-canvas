package mcphost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"yingce/bridge/internal/protocol"
)

// ServerConfig lives strictly in local ~/.yingpix-bridge/mcp.json.
// Command paths, args, and env secrets MUST NEVER be transmitted to Yingce cloud.
type ServerConfig struct {
	ServerID  string            `json:"serverId"`
	Alias     string            `json:"alias"`
	Transport string            `json:"transport"` // stdio | streamable_http | sse
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Revision  int64             `json:"revision"`
	Enabled   bool              `json:"enabled"`
}

type ConfigFile struct {
	Servers []ServerConfig `json:"servers"`
}

type CallArgs struct {
	ServerAlias string         `json:"serverAlias"`
	Revision    int64          `json:"revision"`
	ToolName    string         `json:"toolName"`
	Arguments   map[string]any `json:"arguments"`
}

func ConfigPath(dir string) string {
	return filepath.Join(dir, "mcp.json")
}

func LoadConfig(dir string) (ConfigFile, error) {
	path := ConfigPath(dir)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ConfigFile{Servers: []ServerConfig{}}, nil
	}
	if err != nil {
		return ConfigFile{}, err
	}
	var cfg ConfigFile
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ConfigFile{}, fmt.Errorf("解析 mcp.json 失败: %w", err)
	}
	return cfg, nil
}

func SaveConfig(dir string, cfg ConfigFile) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := ConfigPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, ConfigPath(dir))
}

func connectServer(ctx context.Context, srv ServerConfig) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "yingpix-bridge", Version: "2.0.0-alpha.1"}, nil)
	switch srv.Transport {
	case "", "stdio":
		if strings.TrimSpace(srv.Command) == "" {
			return nil, errors.New("stdio MCP 缺少 command")
		}
		bin, err := resolveSafeExecutable(srv.Command)
		if err != nil {
			return nil, err
		}
		cmd := exec.CommandContext(ctx, bin, srv.Args...)
		if len(srv.Env) > 0 {
			cmd.Env = os.Environ()
			for k, v := range srv.Env {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		return client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	case "streamable_http":
		if err := requireLoopbackURL(srv.URL); err != nil {
			return nil, err
		}
		return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL, MaxRetries: -1}, nil)
	case "sse":
		if err := requireLoopbackURL(srv.URL); err != nil {
			return nil, err
		}
		return client.Connect(ctx, &mcp.SSEClientTransport{Endpoint: srv.URL}, nil)
	default:
		return nil, fmt.Errorf("不支持的本地 MCP 传输类型: %s", srv.Transport)
	}
}

// Windows note: .cmd/.bat shims (like npx.cmd) risk cmd metacharacter parsing if arguments aren't validated.
func resolveSafeExecutable(command string) (string, error) {
	resolved, err := exec.LookPath(command)
	if err != nil {
		return "", fmt.Errorf("未找到本地 MCP 可执行文件 %q: %w", command, err)
	}
	if runtime.GOOS == "windows" {
		ext := strings.ToLower(filepath.Ext(resolved))
		if ext == ".bat" || ext == ".cmd" {
			return "", fmt.Errorf("Windows 上不建议直接启动 %s 脚本垫片（存在参数转义风险），请改用 node.exe 直接指定入口 JS 或真实可执行文件", ext)
		}
	}
	return resolved, nil
}

func requireLoopbackURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("本地 HTTP/SSE MCP 地址必须是有效的 loopback URL")
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return errors.New("本地 MCP HTTP 地址仅允许本机 loopback (127.0.0.1 / localhost)")
	}
	return nil
}

func DiscoverAll(ctx context.Context, dir string, whitelisted map[string]map[string]bool) []protocol.MCPServerSnapshot {
	cfg, err := LoadConfig(dir)
	if err != nil {
		return nil
	}
	out := make([]protocol.MCPServerSnapshot, 0, len(cfg.Servers))
	for _, srv := range cfg.Servers {
		if !srv.Enabled {
			continue
		}
		snap := protocol.MCPServerSnapshot{
			ServerID: srv.ServerID,
			Alias:    srv.Alias,
			Revision: max(srv.Revision, 1),
			Status:   "offline",
		}
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		tools, err := DiscoverServer(dctx, srv)
		cancel()
		if err != nil {
			snap.Status = "error"
			out = append(out, snap)
			continue
		}
		snap.Status = "ready"
		allowSet := whitelisted[srv.Alias]
		for _, t := range tools {
			desc := t.Description
			if len([]rune(desc)) > 160 {
				desc = string([]rune(desc)[:160])
			}
			// Limit description byte size for protocol validator.
			if len(desc) > 220 {
				desc = desc[:220]
			}
			t.Description = desc
			t.Whitelisted = allowSet[t.Name]
			snap.Tools = append(snap.Tools, t)
		}
		out = append(out, snap)
	}
	return out
}

func DiscoverServer(ctx context.Context, srv ServerConfig) ([]protocol.MCPToolSummary, error) {
	sess, err := connectServer(ctx, srv)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	res, err := sess.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, err
	}
	out := make([]protocol.MCPToolSummary, 0, len(res.Tools))
	for _, tool := range res.Tools {
		var schema map[string]any
		if tool.InputSchema != nil {
			if raw, merr := json.Marshal(tool.InputSchema); merr == nil {
				_ = json.Unmarshal(raw, &schema)
			}
		}
		ro := false
		if tool.Annotations != nil {
			ro = tool.Annotations.ReadOnlyHint
		}
		out = append(out, protocol.MCPToolSummary{
			Name:         tool.Name,
			Description:  tool.Description,
			InputSchema:  schema,
			ReadOnlyHint: ro,
		})
	}
	return out, nil
}

func CallTool(ctx context.Context, dir string, args CallArgs, timeout time.Duration) (json.RawMessage, error) {
	cfg, err := LoadConfig(dir)
	if err != nil {
		return nil, err
	}
	var target *ServerConfig
	for i := range cfg.Servers {
		if cfg.Servers[i].Alias == args.ServerAlias && cfg.Servers[i].Enabled {
			target = &cfg.Servers[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("未找到已启用的本地 MCP 服务: %s", args.ServerAlias)
	}
	if args.Revision > 0 && target.Revision != args.Revision {
		return nil, fmt.Errorf("本地 MCP %s 版本已变更（当前 %d，请求 %d），请重新发现工具", target.Alias, target.Revision, args.Revision)
	}
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sess, err := connectServer(cctx, *target)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	res, err := sess.CallTool(cctx, &mcp.CallToolParams{
		Name:      args.ToolName,
		Arguments: args.Arguments,
	})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	if len(raw) > protocol.MaxJobPayloadBytes {
		summary := map[string]any{
			"truncated":     true,
			"isError":       res.IsError,
			"message":       "本地 MCP 返回内容超过上下文上限，请在本地工具中核对完整结果。",
			"untrustedData": true,
		}
		raw, _ = json.Marshal(summary)
	}
	return raw, nil
}
