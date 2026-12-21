package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"yingce/bridge/internal/gate"
	"yingce/bridge/internal/identity"
	"yingce/bridge/internal/ipc"
	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/localmcp"
	"yingce/bridge/internal/protocol"
	"yingce/bridge/internal/runners/mcphost"
	"yingce/bridge/internal/runners/probe"
	"yingce/bridge/internal/transport"
	"yingce/bridge/internal/updater"
)

const version = "2.0.0-alpha.1"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "version", "--version", "-v":
		fmt.Printf("yingce-bridge %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
	case "login":
		err = runLogin(ctx, args)
	case "start":
		err = runDaemon(ctx, false)
	case "desktop-serve":
		err = runDaemon(ctx, true)
	case "status":
		err = runStatus()
	case "doctor":
		err = runDoctor(ctx)
	case "grant":
		err = runGrant(args)
	case "mcp":
		err = runMCP(ctx)
	case "mcp-config":
		err = runMCPConfig()
	case "skill":
		err = runSkill(args)
	case "update":
		err = runUpdate(args)
	default:
		printUsage()
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`yingce-bridge - 影策本地执行桥接客户端 (2.0)

用法:
  yingce-bridge login --server <https://your-yingce> [--name <设备名>]
  yingce-bridge start                 启动后台守护进程（无头 Linux / 终端模式）
  yingce-bridge desktop-serve         供 Tauri 2 桌面壳以 sidecar 模式启动
  yingce-bridge status                查看当前绑定与本地信任范围摘要
  yingce-bridge doctor                自检本地环境、密钥库、MCP 与软件探测
  yingce-bridge grant show            查看本机信任范围
  yingce-bridge grant add-root <alias> <path> [--shell]
  yingce-bridge grant shell <off|workspace_confirm|trusted_presets> [--timeout 120]
  yingce-bridge mcp                   以 stdio MCP 服务暴露在线影策画布给 Codex / Claude Code
  yingce-bridge mcp-config            打印 Codex / Claude Code 一键接入命令
  yingce-bridge skill install-self --target <claude|codex|cursor|generic>
  yingce-bridge update --base-url <url>
  yingce-bridge version`)
}

func openStore() (*identity.Store, error) {
	return identity.NewStore(identity.DefaultDir())
}

func startPairingFlow(ctx context.Context, store *identity.Store, serverOrigin, deviceName string, openBrowser bool) (map[string]any, error) {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
		return nil, fmt.Errorf("服务地址必须以 http:// 或 https:// 开头")
	}
	if deviceName == "" {
		if hn, err := os.Hostname(); err == nil && hn != "" {
			deviceName = hn
		} else {
			deviceName = "我的电脑"
		}
	}
	pub, thumb, instID, bundle, _, err := store.EnsureKeypair(origin)
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(map[string]any{
		"deviceInstanceId": instID,
		"deviceName":       deviceName,
		"platform":         runtime.GOOS,
		"arch":             runtime.GOARCH,
		"clientVersion":    version,
		"publicKey":        pub,
		"serverInstance":   origin,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/bridge/device-authorizations", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var env struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			DeviceCode      string `json:"deviceCode"`
			UserCode        string `json:"userCode"`
			VerificationURI string `json:"verificationUri"`
			Interval        int    `json:"interval"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, err
	}
	if env.Code != 0 {
		return nil, fmt.Errorf("%s", env.Msg)
	}
	// Write human-readable pairing hint to stderr so desktop-serve stdout stays reserved for IPC handshake.
	fmt.Fprintf(os.Stderr, "配对码: %s\n设备指纹: %s\n请在浏览器打开并确认绑定:\n  %s\n", env.Data.UserCode, thumb, env.Data.VerificationURI)
	if openBrowser {
		tryOpenBrowser(env.Data.VerificationURI)
	}
	interval := time.Duration(max(env.Data.Interval, 3)) * time.Second
	go func() {
		_ = pollPairingToken(context.Background(), store, origin, pub, instID, bundle, env.Data.DeviceCode, interval)
	}()
	return map[string]any{
		"userCode":        env.Data.UserCode,
		"verificationUri": env.Data.VerificationURI,
		"keyThumbprint":   thumb,
	}, nil
}

func pollPairingToken(ctx context.Context, store *identity.Store, origin, pub, instID string, bundle *identity.SecretBundle, deviceCode string, interval time.Duration) error {
	deadline := time.Now().Add(protocol.PairingSessionTTL)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
		ts := time.Now().UTC().Unix()
		sig, err := store.Sign(bundle, protocol.PairingExchangeMessage(deviceCode, origin, ts))
		if err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]any{
			"deviceCode": deviceCode,
			"publicKey":  pub,
			"timestamp":  ts,
			"signature":  sig,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/bridge/device-authorizations/token", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
		if err != nil {
			continue
		}
		var env struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				Status          string `json:"status"`
				DeviceID        string `json:"deviceId"`
				DeviceName      string `json:"deviceName"`
				AccessToken     string `json:"accessToken"`
				RefreshToken    string `json:"refreshToken"`
				UserID          string `json:"userId"`
				Username        string `json:"username"`
				UserDisplayName string `json:"userDisplayName"`
				UserEmail       string `json:"userEmail"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		_ = resp.Body.Close()
		if env.Code != 0 {
			return fmt.Errorf("%s", env.Msg)
		}
		switch env.Data.Status {
		case "pending":
			continue
		case "approved":
			bundle.AccessToken = env.Data.AccessToken
			bundle.RefreshToken = env.Data.RefreshToken
			if _, err := store.SaveSecrets(origin, bundle); err != nil {
				return err
			}
			thumb, _ := protocol.KeyThumbprint(pub)
			return store.SaveBinding(&identity.ServerBinding{
				ServerOrigin:     origin,
				DeviceID:         env.Data.DeviceID,
				DeviceName:       env.Data.DeviceName,
				UserID:           env.Data.UserID,
				Username:         env.Data.Username,
				UserDisplayName:  env.Data.UserDisplayName,
				UserEmail:        env.Data.UserEmail,
				DeviceInstanceID: instID,
				PublicKey:        pub,
				KeyThumbprint:    thumb,
				PairedAt:         time.Now().UTC(),
			})
		case "denied":
			return fmt.Errorf("用户在网页端拒绝了配对请求")
		case "expired":
			return fmt.Errorf("配对码已过期")
		}
	}
	return fmt.Errorf("等待配对确认超时")
}

func runLogin(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	server := fs.String("server", "", "影策服务域名，例如 https://yingce.example.com")
	name := fs.String("name", "", "设备显示名称")
	noOpen := fs.Bool("no-browser", false, "不自动打开浏览器（无头服务器）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *server == "" {
		return fmt.Errorf("请指定 --server <影策域名>")
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	origin := strings.TrimRight(strings.TrimSpace(*server), "/")
	pub, _, instID, bundle, _, err := store.EnsureKeypair(origin)
	if err != nil {
		return err
	}
	deviceName := *name
	if deviceName == "" {
		deviceName, _ = os.Hostname()
	}
	body, _ := json.Marshal(map[string]any{
		"deviceInstanceId": instID,
		"deviceName":       deviceName,
		"platform":         runtime.GOOS,
		"arch":             runtime.GOARCH,
		"clientVersion":    version,
		"publicKey":        pub,
		"serverInstance":   origin,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/bridge/device-authorizations", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			DeviceCode      string `json:"deviceCode"`
			UserCode        string `json:"userCode"`
			VerificationURI string `json:"verificationUri"`
			Interval        int    `json:"interval"`
			KeyThumbprint   string `json:"keyThumbprint"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return err
	}
	if env.Code != 0 {
		return fmt.Errorf("%s", env.Msg)
	}
	fmt.Printf("配对码: %s\n设备指纹: %s\n请在已登录影策的浏览器中确认绑定:\n  %s\n\n等待确认中…\n", env.Data.UserCode, env.Data.KeyThumbprint, env.Data.VerificationURI)
	if !*noOpen {
		tryOpenBrowser(env.Data.VerificationURI)
	}
	if err := pollPairingToken(ctx, store, origin, pub, instID, bundle, env.Data.DeviceCode, time.Duration(max(env.Data.Interval, 3))*time.Second); err != nil {
		return err
	}
	fmt.Println("绑定成功！运行 `yingce-bridge start` 启动后台连接，或打开桌面客户端。")
	return nil
}

func runDaemon(ctx context.Context, desktopMode bool) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	lock, err := ledger.AcquireSingletonLock(store.Dir())
	if err != nil {
		return err
	}
	defer lock.Release()
	l, err := ledger.Open(store.Dir())
	if err != nil {
		return err
	}
	defer l.Close()

	bootID, _ := protocol.GenerateOpaqueToken("boot_", 8)
	daemonID, _ := protocol.GenerateOpaqueToken("dmn_", 8)
	ks := ""
	if b, err := store.LoadBinding(); err == nil {
		ks = store.KeystoreStatus(b.ServerOrigin)
	}
	g := gate.New(store.Dir(), l, bootID, daemonID, ks, nil)
	client := transport.NewClient(store, l, g, bootID, daemonID)
	g.SetSender(client.SendMessage)

	if desktopMode {
		secret, err := protocol.GenerateOpaqueToken("ipc_", 24)
		if err != nil {
			return err
		}
		ipcSrv := ipc.NewServer(store, l, g, client, secret, func(origin string) (map[string]any, error) {
			return startPairingFlow(ctx, store, origin, "", true)
		})
		hs, err := ipcSrv.Listen(ctx, store.Dir())
		if err != nil {
			return err
		}
		// One-line handshake strictly read by parent Tauri Rust host over stdout pipe.
		raw, _ := json.Marshal(hs)
		fmt.Println("YINGCE_BRIDGE_IPC=" + string(raw))
		_ = os.Stdout.Sync()
	} else {
		slog.Info("yingce-bridge daemon started", "version", version, "home", store.Dir())
	}

	client.Run(ctx)
	return nil
}

func runStatus() error {
	store, err := openStore()
	if err != nil {
		return err
	}
	b, err := store.LoadBinding()
	if err != nil {
		fmt.Println("状态: 未绑定（请运行 yingce-bridge login --server <影策域名>）")
		return nil
	}
	l, err := ledger.Open(store.Dir())
	if err != nil {
		return err
	}
	defer l.Close()
	grant, _ := l.LoadGrant()
	fmt.Printf("服务域: %s\n设备ID: %s\n指纹: %s\n密钥库: %s\n信任版本: v%d\nShell 模式: %s\n授权目录数: %d\nMCP 白名单服务数: %d\n",
		b.ServerOrigin, b.DeviceID, b.KeyThumbprint, store.KeystoreStatus(b.ServerOrigin), grant.GrantRevision, grant.Shell.Mode, len(grant.WorkspaceRoots), len(grant.MCPServers))
	return nil
}

func runDoctor(ctx context.Context) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	ks := "none"
	if b, err := store.LoadBinding(); err == nil {
		ks = store.KeystoreStatus(b.ServerOrigin)
	}
	p := probe.Detect(ctx, ks)
	raw, _ := json.MarshalIndent(p, "", "  ")
	fmt.Println(string(raw))
	cfg, cerr := mcphost.LoadConfig(store.Dir())
	if cerr != nil {
		fmt.Printf("MCP 配置警告: %v\n", cerr)
	} else {
		fmt.Printf("本地 MCP 配置数: %d (%s)\n", len(cfg.Servers), mcphost.ConfigPath(store.Dir()))
	}
	return nil
}

func runGrant(args []string) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	l, err := ledger.Open(store.Dir())
	if err != nil {
		return err
	}
	defer l.Close()
	grant, err := l.LoadGrant()
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "show" {
		raw, _ := json.MarshalIndent(grant, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	switch args[0] {
	case "add-root":
		if len(args) < 3 {
			return fmt.Errorf("用法: yingce-bridge grant add-root <alias> <path> [--shell]")
		}
		allowShell := len(args) >= 4 && args[3] == "--shell"
		grant.WorkspaceRoots = append(grant.WorkspaceRoots, ledger.WorkspaceGrant{
			Alias:         args[1],
			CanonicalPath: args[2],
			AllowRead:     true,
			AllowShellCwd: allowShell,
		})
		grant.GrantRevision++
		return l.SaveGrant(grant)
	case "shell":
		if len(args) < 2 {
			return fmt.Errorf("用法: yingce-bridge grant shell <off|workspace_confirm|trusted_presets>")
		}
		mode := args[1]
		if mode != protocol.ShellModeOff && mode != protocol.ShellModeWorkspaceConfirm && mode != protocol.ShellModeTrustedPresets {
			return fmt.Errorf("无效 Shell 模式: %s", mode)
		}
		grant.Shell.Mode = mode
		grant.GrantRevision++
		return l.SaveGrant(grant)
	default:
		return fmt.Errorf("未知 grant 子命令: %s", args[0])
	}
}

func runMCP(ctx context.Context) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	return localmcp.ServeStdio(ctx, store)
}

func runMCPConfig() error {
	exe, err := os.Executable()
	if err != nil {
		exe = "yingce-bridge"
	}
	fmt.Printf("Codex CLI:\n  codex mcp add yingce -- %q mcp\n\nClaude Code:\n  claude mcp add --scope user --transport stdio yingce -- %q mcp\n", exe, exe)
	return nil
}

func runSkill(args []string) error {
	if len(args) == 0 || args[0] != "install-self" {
		return fmt.Errorf("用法: yingce-bridge skill install-self --target <claude|codex|cursor|generic>")
	}
	fs := flag.NewFlagSet("skill install-self", flag.ContinueOnError)
	target := fs.String("target", "claude", "目标 Agent: claude | codex | cursor | generic")
	server := fs.String("server", "", "可选：指定影策服务域名")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	origin := strings.TrimSpace(*server)
	if origin == "" {
		if store, err := openStore(); err == nil {
			if b, berr := store.LoadBinding(); berr == nil {
				origin = b.ServerOrigin
			}
		}
	}
	if origin == "" {
		origin = "https://your-yingce-domain"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var dest string
	switch strings.ToLower(strings.TrimSpace(*target)) {
	case "claude":
		dest = filepath.Join(home, ".claude", "skills", "yingce-bridge", "SKILL.md")
	case "codex":
		dest = filepath.Join(home, ".agents", "skills", "yingce-bridge", "SKILL.md")
	case "cursor":
		dest = filepath.Join(home, ".cursor", "skills", "yingce-bridge", "SKILL.md")
	default:
		dest = filepath.Join(home, ".agents", "skills", "yingce-bridge", "SKILL.md")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`---
name: yingce-bridge
description: 通过 yingce-bridge 连接在线影策工作台（画布、素材、任务），并管理本地受控执行桥接。
---

# yingce-bridge 使用技能

站点：%s

- 绑定：yingce-bridge login --server %s
- 状态与自检：yingce-bridge status / yingce-bridge doctor
- Codex MCP：codex mcp add yingce -- yingce-bridge mcp
- Claude Code MCP：claude mcp add --scope user --transport stdio yingce -- yingce-bridge mcp
- 工具：yingce_list_canvases / yingce_get_canvas / yingce_apply_canvas_ops / yingce_list_assets / yingce_get_task
`, origin, origin)
	if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Printf("已安装 Skill: %s\n", dest)
	return nil
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	baseURL := fs.String("base-url", "", "Release 下载基址")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *baseURL == "" {
		return fmt.Errorf("请指定 --base-url")
	}
	fmt.Println(updater.SelfUpdateHint(*baseURL, version))
	return nil
}

func tryOpenBrowser(target string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", target).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
	default:
		_ = exec.Command("xdg-open", target).Start()
	}
}
