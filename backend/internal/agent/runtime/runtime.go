package runtime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/agent/contract"
)

const requestLimit = 32 << 20
const lineLimit = 4 << 20

type Bridge struct {
	Model func(context.Context, map[string]json.RawMessage) (any, error)
	Tool  func(context.Context, map[string]json.RawMessage) (any, error)
	Event func(context.Context, map[string]json.RawMessage) (any, error)
}

// LLMConfig 是 runtime 直连 OpenAI 兼容端点所需的最小三元组。由宿主在拉起前从
// 环境变量注入（见 app 侧 runCloudAgentPi 读 YINGCE_LLM_* 三项，全非空才注入），
// 不持久化、不写日志；runtime 侧拿到 nil（缺失）时按既有语义执行。
type LLMConfig struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
}

// DSHRuntimeFacts 是 DSH 执行形态需要的运行期事实：系统渠道 ID、模型 SKU、后端
// origin、MCP 桥坐标与本次 run 的身份。全部是非敏感事实——密钥不在这里，
// API Key 只经 Run 的进程环境白名单注入本次 run，不进请求 JSON（既不出现明文，
// 也不出现哈希）。
type DSHRuntimeFacts struct {
	BackendOrigin   string `json:"backendOrigin"`
	SystemChannelID string `json:"systemChannelId"`
	SystemModelID   string `json:"systemModelId"`
	MCPBridgeCmd    string `json:"mcpBridgeCmd"`
	MCPBridgeArgs   string `json:"mcpBridgeArgs"`
	UserID          string `json:"userId"`
	RunID           string `json:"runId"`
}

type ProcessRequest struct {
	BridgeURL   string `json:"bridgeURL"`
	BridgeToken string `json:"bridgeToken"`
	// Runtime 选择 runtime 实现（runtimeRegistry 的 key）。留空走默认执行体
	// （DefaultRuntime，当前是 pi——上游既有行为）；名字同时是 Node 侧 adapter 注册表的 key。
	Runtime string `json:"runtime,omitempty"`
	// Adapter 选择 Node 侧 adapter 注册表里的实现（任务级配置 RunConfig.Agent）。
	// 留空时由 runtime 自己的默认 adapter 处理；Node 侧已按此字段解析，无需配合改动。
	Adapter string `json:"adapter,omitempty"`
	// Workspace 是任务级工作空间标识（已由 app 侧白名单校验）。第一版只透传给 Node 侧
	// 可见；真正按它隔离进程工作目录需改 run-directory 机制，留后续票。
	Workspace    string `json:"workspace,omitempty"`
	SessionJSONL string `json:"sessionJSONL,omitempty"`
	SessionID    string `json:"sessionId,omitempty"`
	UserID       string `json:"userId,omitempty"`
	CanvasID     string `json:"canvasId,omitempty"`
	RunID        string `json:"runId,omitempty"`
	Prompt       string `json:"prompt"`
	SystemPrompt string `json:"systemPrompt"`
	// 以下七个字段是 Node 侧的原生 JSON 载荷：Go 侧从不解析其内容（只原样转发给
	// runtime），故用 json.RawMessage 承载——既满足「协议边界不用 untyped map」
	// （架构门禁），又保留 Node 侧收到的 JSON 逐字节不变。改类型不需要 Node 侧配合。
	EnabledSkills []json.RawMessage `json:"enabledSkills,omitempty"`
	Profile       json.RawMessage   `json:"profile,omitempty"`
	Features      json.RawMessage   `json:"features,omitempty"`
	Tools         []json.RawMessage `json:"tools"`
	Compaction    json.RawMessage   `json:"compaction,omitempty"`
	Permissions   json.RawMessage   `json:"permissions,omitempty"`
	Model         json.RawMessage   `json:"model"`
	// LLM 是直连 OpenAI 兼容端点的配置：env 注入，nil 表示 runtime 按既有语义
	// 执行（dsh / 骨架）。runtime.mjs 侧 llm 存在时走真实执行路径。
	LLM *LLMConfig `json:"llm,omitempty"`
	// DSH 是 DSH 执行形态的运行期事实（非敏感）。缺省 = 本轮不是 DSH 形态，
	// 子进程环境与今天逐字不变。
	DSH *DSHRuntimeFacts `json:"dsh,omitempty"`
}

// RunSecrets 是本次 run 的进程级密钥。密钥不进请求 JSON（请求体只放非敏感事实），
// 只经 Run 的进程环境白名单注入子进程：不落盘、不写日志、不进 URL。
type RunSecrets struct {
	// APIKey 是系统渠道代理的鉴权密钥（DSH 形态的模型流量用它认证）。
	APIKey string
}

// BridgeServer is the per-run callback endpoint. The Node runtime calls it for
// model, tool, and event steps. Authorization is the bearer token; binding can
// be loopback for the embedded process or the container network for yingce-agent.
type BridgeServer struct {
	URL   string
	Token string
	Close func()
}

// runtimeKind 是一个可被拉起的 runtime 实现：入口文件名 + 目录探测。
type runtimeKind struct {
	entry   string
	resolve func() (string, error)
	// adapter 是该 runtime 形态自带的默认 adapter（Node 侧 adapter 注册表的 key）。
	// 留空 = 请求点名什么就跑什么（既有 dramagon 形态的行为，逐字不变）。
	adapter string
}

// runtimeRegistry 是 D-16 的注册表：请求里的 runtime 标识在这里解析，
// 不按名字写 if 分支。新增 runtime 只需登记一条，key 同时是 Node 侧
// adapter 注册表的 key。执行体是**可切换的核心插件**，登记三个：
//
//   - pi：上游既有执行进程（agent-runtime.mjs），**保持默认**——上游默认动作不变；
//   - dramagon：影策自研桥环；
//   - dsh：DSH 执行体，指向**另一个入口文件**（runtime-dsh.mjs，adapter 优先分发），
//     不是同一个入口换名字——判据脚本明文拒绝「同一 runtime 换 adapter」冒充切换。
//
// key 必须写字面量：判据脚本用正则从本块取 key，标识符形式取不到。
var runtimeRegistry = map[string]runtimeKind{
	"pi":       {entry: "agent-runtime.mjs", resolve: RuntimeDir},
	"dramagon": {entry: "runtime.mjs", resolve: DramagonDir},
	"dsh":      {entry: "runtime-dsh.mjs", resolve: DramagonDshDir, adapter: "dsh"},
}

// DSHRuntimeKey 是 DSH 执行体在注册表里的 key（前端与 app 层据此识别第二执行体）。
const DSHRuntimeKey = "dsh"

// defaultRuntime 是请求未指定 runtime 时使用的实现。
// **必须是 pi**：上游既有执行进程，请求未点名执行体时上游跑的就是 pi；
// 新增执行体（dramagon / dsh）由管理台按配置选用，不改默认。
const defaultRuntime = "pi"

// DefaultRuntime 返回请求未指定执行体时使用的默认 key。
//
// 对外读口：构建期的插件树生成物从它推导默认执行体（前端只读生成物）。
// 没有这个读口的话，别的包只能自己写死 "pi"——那正是上次事故的复发入口
// （默认值改了却没有任何断言会红）。
func DefaultRuntime() string {
	return defaultRuntime
}

// resolveRuntime 按注册表解析 runtime 标识；未知标识是明确错误，不静默回退。
func resolveRuntime(name string) (runtimeKind, error) {
	key := strings.TrimSpace(name)
	if key == "" {
		key = defaultRuntime
	}
	kind, ok := runtimeRegistry[key]
	if !ok {
		return runtimeKind{}, fmt.Errorf("unknown Agent runtime %q", key)
	}
	return kind, nil
}

func Run(ctx context.Context, request ProcessRequest, bridge Bridge) error {
	return RunWithSecrets(ctx, request, bridge, RunSecrets{})
}

// RunWithSecrets 拉起 runtime 进程，并把本次 run 的密钥注入子进程环境。
// 密钥只走进程环境：请求 JSON 里既没有明文也没有哈希。
func RunWithSecrets(ctx context.Context, request ProcessRequest, bridge Bridge, secrets RunSecrets) error {
	// 先解析 runtime：未知标识不必占用进程名额。
	kind, err := resolveRuntime(request.Runtime)
	if err != nil {
		return err
	}
	release, err := acquireAgentProcess(ctx)
	if err != nil {
		return err
	}
	defer release()
	if bridge.Model == nil || bridge.Tool == nil || bridge.Event == nil {
		return errors.New("agent bridge handlers are incomplete")
	}
	runtimeDir, err := kind.resolve()
	if err != nil {
		return err
	}
	// 注册表的 key 同时是 Node 侧 adapter 注册表的 key：这个 runtime 形态自带一个
	// 默认 adapter（DSH 形态默认拉起 DSH CLI）。请求显式点名 adapter 时以请求为准。
	if request.Adapter == "" && kind.adapter != "" {
		request.Adapter = kind.adapter
	}
	server, err := StartBridge("127.0.0.1:0", "127.0.0.1", bridge)
	if err != nil {
		return err
	}
	defer server.Close()
	request.BridgeURL = server.URL
	request.BridgeToken = server.Token
	payload, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("encode Agent runtime request: %w", err)
	}
	if len(payload) > requestLimit {
		return errors.New("agent runtime request exceeds 32 MiB")
	}
	directory, err := createRunDirectory()
	if err != nil {
		return fmt.Errorf("create Agent runtime directory: %w", err)
	}
	defer directory.cleanup()
	cmd := exec.CommandContext(ctx, "node", "--max-old-space-size="+nodeMemoryMB(), filepath.Join(runtimeDir, kind.entry))
	cmd.Dir = runtimeDir
	cmd.WaitDelay = 5 * time.Second
	// 环境变量白名单。父进程创建并回收本轮目录，不使用服务端数据目录。
	cmd.Env = runtimeEnv(request, secrets, directory.path, runtimeDir)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open Agent runtime input: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open Agent runtime output: %w", err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Agent runtime: %w", err)
	}
	if err := directory.childStarted(cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("record Agent runtime owner: %w", err)
	}
	inputDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(stdin, bytes.NewReader(payload))
		inputDone <- errors.Join(err, stdin.Close())
	}()
	exitErr := waitForOutput(ctx, cmd, stdout)
	inputErr := <-inputDone
	if exitErr != nil {
		return exitErr
	}
	if inputErr != nil {
		return fmt.Errorf("write Agent runtime input: %w", inputErr)
	}
	return nil
}

func waitForOutput(ctx context.Context, cmd *exec.Cmd, stdout io.Reader) error {
	// StdoutPipe 的读取必须在 Wait 之前结束。Wait 会关闭管道，提前调用会把
	// 正常退出误报为 "file already closed"。
	lineErr := ReadOutput(stdout)
	if lineErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if lineErr != nil {
		if errors.Is(lineErr, io.ErrUnexpectedEOF) && waitErr != nil {
			return errors.Join(lineErr, waitErr)
		}
		return lineErr
	}
	if waitErr != nil {
		return fmt.Errorf("agent runtime exited: %w", waitErr)
	}
	return nil
}

func StartBridge(listenAddr, advertiseHost string, bridge Bridge) (*BridgeServer, error) {
	if bridge.Model == nil || bridge.Tool == nil || bridge.Event == nil {
		return nil, errors.New("agent bridge handlers are incomplete")
	}
	advertiseHost = strings.TrimSpace(advertiseHost)
	if advertiseHost == "" || strings.ContainsAny(advertiseHost, `:/\\ `) {
		return nil, errors.New("agent bridge host must be a hostname or IP without a scheme or port")
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("create Agent bridge credential: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen for Agent bridge: %w", err)
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port == 0 {
		_ = listener.Close()
		return nil, errors.New("agent bridge did not receive a TCP port")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /model", func(w http.ResponseWriter, r *http.Request) { BridgeCall(w, r, token, bridge.Model) })
	mux.HandleFunc("POST /tool", func(w http.ResponseWriter, r *http.Request) { BridgeCall(w, r, token, bridge.Tool) })
	mux.HandleFunc("POST /event", func(w http.ResponseWriter, r *http.Request) { BridgeCall(w, r, token, bridge.Event) })
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 2 * time.Minute}
	go func() { _ = server.Serve(listener) }()
	return &BridgeServer{
		URL:   fmt.Sprintf("http://%s:%d", advertiseHost, tcpAddr.Port),
		Token: token,
		Close: func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(ctx); err != nil {
				_ = server.Close()
			}
		},
	}, nil
}

func ReadOutput(stdout io.Reader) error {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), lineLimit)
	var lastError error
	var settled bool
	for scanner.Scan() {
		var event struct {
			Event      string `json:"event"`
			Message    string `json:"message"`
			Reason     string `json:"reason"`
			ApprovalID string `json:"approvalId"`
			ToolName   string `json:"toolName"`
			CallID     string `json:"callId"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			lastError = fmt.Errorf("decode Agent runtime event: %w", err)
			continue
		}
		switch contract.EventKind(event.Event) {
		case contract.EventRuntimeError, contract.EventBridgeError:
			lastError = errors.New(firstNonEmpty(event.Message, "Agent runtime failed"))
		case contract.EventSettled:
			settled = true
		case contract.EventApprovalWait:
			// 审批等待不是失败：只识别并记录，不写 lastError。
			// 运行时随后仍会发 settled，settled 判定保持不变。
			slog.Debug("Agent runtime is waiting for approval",
				"reason", event.Reason, "approvalId", event.ApprovalID,
				"toolName", event.ToolName, "callId", event.CallID)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read Agent runtime output: %w", err)
	}
	if lastError != nil {
		return lastError
	}
	if !settled {
		return fmt.Errorf("agent runtime closed before settled: %w", io.ErrUnexpectedEOF)
	}
	return nil
}

func BridgeCall(w http.ResponseWriter, r *http.Request, expectedToken string, handler func(context.Context, map[string]json.RawMessage) (any, error)) {
	if r.Header.Get("Authorization") != "Bearer "+expectedToken {
		http.Error(w, `{"error":"unauthorized bridge"}`, http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, requestLimit+1))
	if err != nil || len(body) > requestLimit {
		http.Error(w, `{"error":"bridge payload too large or unreadable"}`, http.StatusRequestEntityTooLarge)
		return
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, `{"error":"invalid bridge payload"}`, http.StatusBadRequest)
		return
	}
	result, err := handler(r.Context(), payload)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// probeRuntimeDir 按「环境变量 → 容器路径 → 源码相对路径」探测 runtime 目录，
// 以入口文件存在为准。
func probeRuntimeDir(envName, containerDir, sourceRelative, entry string) (string, bool) {
	candidates := []string{os.Getenv(envName), containerDir}
	if _, source, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Clean(filepath.Join(filepath.Dir(source), sourceRelative)))
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(candidate, entry)); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

// RuntimeDir 定位上游既有的 pi 执行进程目录（agent-runtime.mjs）。
// 探测顺序与上游一致：环境变量 → 容器路径 → 源码相对路径，以入口文件存在为准。
// 上游默认执行体就是 pi，所以这条路径不能被新执行体顶替。
func RuntimeDir() (string, error) {
	if dir, ok := probeRuntimeDir("CANVAS_PI_RUNTIME_DIR", "/app/backend/agent-runtime/pi", "../../../agent-runtime/pi", "agent-runtime.mjs"); ok {
		return dir, nil
	}
	return "", errors.New("agent runtime files are missing; set CANVAS_PI_RUNTIME_DIR")
}

// DramagonDir 定位 Dramagon runtime 目录。
func DramagonDir() (string, error) {
	if dir, ok := probeRuntimeDir("CANVAS_DRAMAGON_RUNTIME_DIR", "/app/backend/internal/agent/dramagon", "../dramagon", "runtime.mjs"); ok {
		return dir, nil
	}
	return "", errors.New("dramagon runtime files are missing; set CANVAS_DRAMAGON_RUNTIME_DIR")
}

// DramagonDshDir 定位 DSH 执行体入口所在目录：与 DramagonDir 同一目录，但以
// runtime-dsh.mjs 为准——注册上去的入口必须真实存在，否则 runtime key 解析成功
// 却拉起失败。
func DramagonDshDir() (string, error) {
	if dir, ok := probeRuntimeDir("CANVAS_DRAMAGON_RUNTIME_DIR", "/app/backend/internal/agent/dramagon", "../dramagon", "runtime-dsh.mjs"); ok {
		return dir, nil
	}
	return "", errors.New("dsh runtime files are missing; set CANVAS_DRAMAGON_RUNTIME_DIR")
}

const (
	defaultAgentProcessLimit = 8
	maxAgentProcessLimit     = 64
)

type agentProcessGate struct {
	mu      sync.Mutex
	limit   int
	hardCap int
	active  int
	waiting int
	wake    chan struct{}
}

var processGate = newAgentProcessGate()

func newAgentProcessGate() *agentProcessGate {
	hardCap := maxAgentProcessLimit
	if raw := strings.TrimSpace(os.Getenv("YINGCE_AGENT_SESSION_CAP")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxAgentProcessLimit {
			slog.Warn("invalid Agent session cap; using conservative default", "cap", defaultAgentProcessLimit)
			hardCap = defaultAgentProcessLimit
		} else {
			hardCap = parsed
		}
	}
	limit := defaultAgentProcessLimit
	if raw := strings.TrimSpace(os.Getenv("CANVAS_AGENT_MAX_PROCESSES")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = clampAgentProcessLimit(parsed)
		}
	}
	return &agentProcessGate{limit: min(limit, hardCap), hardCap: hardCap, wake: make(chan struct{})}
}

func clampAgentProcessLimit(value int) int {
	if value < 1 {
		return defaultAgentProcessLimit
	}
	if value > maxAgentProcessLimit {
		return maxAgentProcessLimit
	}
	return value
}

// SetProcessLimit changes how many embedded Agent processes may run at once.
// Lowering the limit does not stop a process that has already started.
func SetProcessLimit(value int) (active int, limit int) {
	processGate.mu.Lock()
	defer processGate.mu.Unlock()
	processGate.limit = min(clampAgentProcessLimit(value), processGate.hardCap)
	close(processGate.wake)
	processGate.wake = make(chan struct{})
	return processGate.active, processGate.limit
}

func ProcessUsage() (active int, limit int) {
	processGate.mu.Lock()
	defer processGate.mu.Unlock()
	return processGate.active, processGate.limit
}

func ProcessHardCap() int {
	return processGate.hardCap
}

func acquireAgentProcess(ctx context.Context) (func(), error) {
	waitSeconds := boundedRuntimeEnvInt("YINGCE_AGENT_QUEUE_TIMEOUT_SECONDS", 60, 600)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(waitSeconds)*time.Second)
	defer cancel()
	waiting := false
	defer func() {
		if waiting {
			processGate.mu.Lock()
			processGate.waiting--
			processGate.mu.Unlock()
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		processGate.mu.Lock()
		if processGate.active < processGate.limit {
			processGate.active++
			processGate.mu.Unlock()
			return releaseAgentProcess, nil
		}
		if !waiting {
			if processGate.waiting >= boundedRuntimeEnvInt("YINGCE_AGENT_MAX_QUEUE", 64, 1024) {
				processGate.mu.Unlock()
				return nil, errors.New("agent process queue is full")
			}
			processGate.waiting++
			waiting = true
		}
		wake := processGate.wake
		processGate.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wake:
		}
	}
}

func boundedRuntimeEnvInt(name string, fallback, maximum int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || parsed < 1 {
		return fallback
	}
	return min(parsed, maximum)
}

func releaseAgentProcess() {
	processGate.mu.Lock()
	if processGate.active > 0 {
		processGate.active--
	}
	close(processGate.wake)
	processGate.wake = make(chan struct{})
	processGate.mu.Unlock()
}

func nodeMemoryMB() string {
	raw := strings.TrimSpace(os.Getenv("YINGCE_AGENT_NODE_MEMORY_MB"))
	if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 128 && parsed <= 8192 {
		return strconv.Itoa(parsed)
	}
	return "512"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
