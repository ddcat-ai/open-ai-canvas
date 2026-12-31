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
	"runtime"
	"strings"
	"syscall"
	"time"

	"yingce/bridge/internal/cloudapi"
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

const version = "2.1.0"

func main() {
	opts, rawArgs := extractGlobalFlags(os.Args[1:])
	if len(rawArgs) < 1 {
		printUsage()
		os.Exit(cloudapi.ExitInvalidArgs)
	}
	cmd := rawArgs[0]
	args := rawArgs[1:]
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "help", "--help", "-h":
		printUsage()
	case "version", "--version", "-v":
		if opts.JSON {
			err = printJSON(map[string]any{"version": version, "os": runtime.GOOS, "arch": runtime.GOARCH})
		} else {
			fmt.Printf("yingce-bridge %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		}
	case "login":
		err = runLogin(ctx, args)
	case "logout":
		err = runLogout(ctx, args, opts)
	case "account":
		err = runAccount(ctx, args, opts)
	case "whoami":
		err = runWhoAmI(ctx, opts)
	case "balance":
		err = runBalance(ctx, opts)
	case "context":
		err = runContext(args, opts)
	case "canvas":
		err = runCanvas(ctx, args, opts)
	case "drama":
		err = runDrama(ctx, args, opts)
	case "resource":
		err = runResource(ctx, args, opts)
	case "asset":
		err = runAsset(ctx, args, opts)
	case "model":
		err = runModel(ctx, args, opts)
	case "task":
		err = runTask(ctx, args, opts)
	case "start":
		err = runDaemon(ctx, false)
	case "desktop-serve":
		err = runDaemon(ctx, true)
	case "status":
		err = runStatus(opts)
	case "doctor":
		err = runDoctor(ctx)
	case "grant":
		err = runGrant(args)
	case "mcp":
		err = runMCP(ctx)
	case "mcp-config":
		err = runMCPConfig(args, opts)
	case "skill":
		err = runSkill(ctx, args, opts)
	case "update":
		err = runUpdate(args)
	default:
		printUsage()
		os.Exit(cloudapi.ExitInvalidArgs)
	}
	if err != nil {
		code := cloudapi.ExitCodeOf(err)
		if opts.JSON {
			_ = printJSON(map[string]any{"error": err.Error(), "exitCode": code})
		} else {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		}
		os.Exit(code)
	}
}

func printUsage() {
	fmt.Println(`yingce-bridge (yc) - 影策本地执行桥接与云端工作台 CLI (v2.1)

全局选项:
  --json                                输出结构化 JSON（供脚本与 AI Agent 解析）
  -q, --quiet                           仅输出核心 ID（适合 shell 变量捕获）

账号与上下文:
  yc login --server <https://domain> [--name <设备名>] [--no-browser]
  yc logout [--remote]                  清除本地绑定（--remote 同步吊销云端授权）
  yc account whoami                     查看当前登录账号、设备、积分余额与功能开关
  yc account balance                    查看当前可用积分与冻结积分
  yc context show                       查看默认画布 ID 与默认短剧项目 ID

画布与节点:
  yc canvas list [--search kw] [--page 1] [--limit 20]
  yc canvas create --title <标题> [--desc <说明>] [--use]
  yc canvas use <canvasId>
  yc canvas get [canvasId] [--summary | --full] [--out file]
  yc canvas node get [canvasId] <nodeId>
  yc canvas node add [canvasId] --type <text|image|video|audio|note> --title <标题>
                     [--content "..."] [--content-file f] [--upload file] [--resource resId]
                     [--after nodeId] [--connect-from nodeId] [--auto-layout] [--rev N]
  yc canvas node update [canvasId] <nodeId> [--title "..."] [--content "..."] [--content-file f]
  yc canvas node delete [canvasId] <nodeId> [--rev N]
  yc canvas connect [canvasId] --from <nodeA> --to <nodeB> [--rev N]
  yc canvas batch [canvasId] --file <ops.json|-> [--rev N]

短剧流水线:
  yc drama list [--status s] [--page 1] [--limit 20]
  yc drama get [dramaId]
  yc drama use <dramaId>
  yc drama episodes [dramaId]
  yc drama episode get [dramaId] <episodeId|episodeNumber>
  yc drama casts [dramaId]
  yc drama create --name <名> (--file <path> | --text <正文>) [--format novel|script|storyboard] [--start] [--use]
  yc drama start|pause|retry [dramaId] [--scope all|images|videos]

资源、素材、模型与任务:
  yc resource list [--kind image|video|audio|file] [--limit 20]
  yc resource get <resourceId>
  yc resource download <resourceId> [-o <dir|file>]
  yc resource upload <localFile> [--kind image|video|audio|file]
  yc asset list [--limit 20]
  yc model list [--capability text|image|video] [--search kw]
  yc model schema <modelId>
  yc task get <taskId> [--wait] [--interval 3s] [--timeout 10m]

Agent 技能、MCP 与守护进程:
  yc skill install --target <claude|codex|cursor|openclaw|antigravity|all> [--server <url>]
  yc skill status                       检测本机 AI Agent、Skill 版本与 MCP 接入状态
  yc mcp                                以 stdio MCP 暴露全量影策工作台工具
  yc mcp-config [--install <claude|codex|cursor|antigravity>]
  yc start / desktop-serve / status / doctor / grant / update / version`)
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
		return badArgs("%v", err)
	}
	if *server == "" {
		return badArgs("请指定 --server <影策域名>")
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
	fmt.Println("绑定成功！可运行 `yc account whoami` 验证账号，或 `yc start` 启动后台守护进程。")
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
		raw, _ := json.Marshal(hs)
		fmt.Println("YINGCE_BRIDGE_IPC=" + string(raw))
		_ = os.Stdout.Sync()
	} else {
		slog.Info("yingce-bridge daemon started", "version", version, "home", store.Dir())
	}

	client.Run(ctx)
	return nil
}

func runStatus(opts outputOpts) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	b, err := store.LoadBinding()
	if err != nil {
		if opts.JSON {
			return printJSON(map[string]any{"paired": false})
		}
		fmt.Println("状态: 未绑定（请运行 yingce-bridge login --server <影策域名>）")
		return nil
	}
	l, err := ledger.Open(store.Dir())
	if err != nil {
		return err
	}
	defer l.Close()
	grant, _ := l.LoadGrant()
	wc := cloudapi.LoadContext(store.Dir())
	if opts.JSON {
		return printJSON(map[string]any{
			"paired":          true,
			"serverOrigin":    b.ServerOrigin,
			"deviceId":        b.DeviceID,
			"deviceName":      b.DeviceName,
			"userId":          b.UserID,
			"username":        b.Username,
			"keyThumbprint":   b.KeyThumbprint,
			"keystoreStatus":  store.KeystoreStatus(b.ServerOrigin),
			"grantRevision":   grant.GrantRevision,
			"shellMode":       grant.Shell.Mode,
			"workspaceRoots":  len(grant.WorkspaceRoots),
			"mcpServers":      len(grant.MCPServers),
			"defaultCanvasId": wc.DefaultCanvasID,
			"defaultDramaId":  wc.DefaultDramaID,
		})
	}
	fmt.Printf("服务域: %s\n设备ID: %s\n指纹: %s\n密钥库: %s\n信任版本: v%d\nShell 模式: %s\n授权目录数: %d\nMCP 白名单服务数: %d\n",
		b.ServerOrigin, b.DeviceID, b.KeyThumbprint, store.KeystoreStatus(b.ServerOrigin), grant.GrantRevision, grant.Shell.Mode, len(grant.WorkspaceRoots), len(grant.MCPServers))
	if wc.DefaultCanvasID != "" || wc.DefaultDramaID != "" {
		fmt.Printf("默认画布: %s | 默认短剧: %s\n", wc.DefaultCanvasID, wc.DefaultDramaID)
	}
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
			return badArgs("用法: yingce-bridge grant add-root <alias> <path> [--shell]")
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
			return badArgs("用法: yingce-bridge grant shell <off|workspace_confirm|trusted_presets>")
		}
		mode := args[1]
		if mode != protocol.ShellModeOff && mode != protocol.ShellModeWorkspaceConfirm && mode != protocol.ShellModeTrustedPresets {
			return badArgs("无效 Shell 模式: %s", mode)
		}
		grant.Shell.Mode = mode
		grant.GrantRevision++
		return l.SaveGrant(grant)
	default:
		return badArgs("未知 grant 子命令: %s", args[0])
	}
}

func runMCP(ctx context.Context) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	return localmcp.ServeStdio(ctx, store)
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	baseURL := fs.String("base-url", "", "Release 下载基址")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	if *baseURL == "" {
		return badArgs("请指定 --base-url")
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
