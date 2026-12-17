package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// 本组用例只覆盖「run 创建请求 → 注册表解析 → ProcessRequest.Runtime」这条接线。
// 序列化、门禁、运行时选择三组断言不需要数据库与网络，本机无 cgo 时也会真跑；需要真实
// sqlite 的断言在驱动报 requires cgo 时跳过，CI 上会真跑。
//
// 反例说明（写给后续改动人）：
//   - 若把 RunConfig 写成值类型且不带 omitempty，TestRunConfigWiringDefaultRequestOmitsRunConfig
//     会失败：缺省请求体会多出 "runConfig":{}，幂等指纹随之变化，既有 run 的重放全部冲突。
//   - 若未知 runtime 被静默回退到默认实现，TestRunConfigWiringRejectsUnknownRuntimeBeforeCreatingRun
//     与 TestRunConfigWiringSelectsConfiguredRuntime 会失败。

// TestRunConfigWiringDefaultRequestOmitsRunConfig 断言缺省零行为：请求体与今天逐字节相同。
func TestRunConfigWiringDefaultRequestOmitsRunConfig(t *testing.T) {
	encoded, err := json.Marshal(CloudAgentRequest{})
	if err != nil {
		t.Fatalf("序列化缺省请求失败: %v", err)
	}
	if strings.Contains(string(encoded), "runConfig") {
		t.Fatalf("缺省请求体不得出现 runConfig 键（值类型或漏掉 omitempty 都会让它出现）: %s", encoded)
	}
	// 显式传空配置是客户端的选择：键出现但内容为空，解析后仍是零值配置。
	explicit, err := json.Marshal(CloudAgentRequest{RunConfig: &CloudAgentRunConfig{}})
	if err != nil {
		t.Fatalf("序列化显式空配置失败: %v", err)
	}
	if !strings.Contains(string(explicit), `"runConfig":{}`) {
		t.Fatalf("显式空配置应序列化为 \"runConfig\":{}: %s", explicit)
	}
	// 运行时请求同理：缺省不得多出 runtime 键（发往 Node 的请求体与今天一致）。
	runtimePayload, err := json.Marshal(agentruntime.ProcessRequest{})
	if err != nil {
		t.Fatalf("序列化缺省运行时请求失败: %v", err)
	}
	if strings.Contains(string(runtimePayload), `"runtime"`) {
		t.Fatalf("缺省运行时请求不得出现 runtime 键: %s", runtimePayload)
	}
}

// TestRunConfigWiringSerializesRuntimeForRegisteredRuntimes 断言前端 T3 的 runConfig 契约。
func TestRunConfigWiringSerializesRuntimeForRegisteredRuntimes(t *testing.T) {
	for _, name := range []string{"dramagon"} {
		encoded, err := json.Marshal(CloudAgentRequest{RunConfig: &CloudAgentRunConfig{Runtime: name}})
		if err != nil {
			t.Fatalf("序列化 runtime=%q 失败: %v", name, err)
		}
		want := `"runConfig":{"runtime":"` + name + `"}`
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("runtime=%q 的请求体 = %s, want 含 %s", name, encoded, want)
		}
	}
	// 反序列化方向：前端发来的键名必须被后端接住。
	var decoded CloudAgentRequest
	if err := json.Unmarshal([]byte(`{"runConfig":{"runtime":"dramagon"}}`), &decoded); err != nil {
		t.Fatalf("反序列化请求失败: %v", err)
	}
	if decoded.RunConfig == nil || decoded.RunConfig.Runtime != "dramagon" {
		t.Fatalf("前端 runConfig 未被接住: %+v", decoded.RunConfig)
	}
}

// TestRunConfigWiringNilAndEmptyConfigBothResolveToZero 断言指针与零值等价。
func TestRunConfigWiringNilAndEmptyConfigBothResolveToZero(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	for _, testCase := range []struct {
		name   string
		config *CloudAgentRunConfig
	}{
		{"nil 指针", nil},
		{"指向零值配置", &CloudAgentRunConfig{}},
	} {
		resolved, err := service.resolveCloudAgentRunConfig(CloudAgentRequest{RunConfig: testCase.config})
		if err != nil {
			t.Fatalf("%s：resolveCloudAgentRunConfig error = %v, want nil", testCase.name, err)
		}
		if resolved.Runtime != "" {
			t.Fatalf("%s：runtime = %q, want 空（缺省走注册表默认实现）", testCase.name, resolved.Runtime)
		}
		input := CloudAgentRunConfig{}
		if testCase.config != nil {
			input = *testCase.config
		}
		config, err := service.ResolveRunConfig(input)
		if err != nil {
			t.Fatalf("%s：ResolveRunConfig error = %v, want nil", testCase.name, err)
		}
		if !config.IsZero() {
			t.Fatalf("%s：ResolveRunConfig = %+v, want 零值配置", testCase.name, config)
		}
	}
}

// TestRunConfigWiringRejectsUnknownRuntimeBeforeCreatingRun 断言未知 runtime 被拒且不建 run。
func TestRunConfigWiringRejectsUnknownRuntimeBeforeCreatingRun(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	if _, err := service.resolveCloudAgentRunConfig(CloudAgentRequest{RunConfig: &CloudAgentRunConfig{Runtime: "nonexistent-runtime"}}); err == nil {
		t.Fatal("建 run 前的门禁必须拒绝未知 runtime，不得静默回退到默认实现")
	}
	// 完整建 run 路径：拒绝时不能留下任何任务。
	s, db := wiringTestService(t)
	req := agentTestRequest()
	req.RunConfig = &CloudAgentRunConfig{Runtime: "nonexistent-runtime"}
	if _, err := s.CreateCloudAgentRun("user", req, ""); err == nil {
		t.Fatal("CreateCloudAgentRun(未知 runtime) error = nil, want 明确错误")
	}
	var tasks int64
	if err := db.Model(&model.Task{}).Where("operation = ?", cloudAgentOperation).Count(&tasks).Error; err != nil {
		t.Fatalf("统计任务失败: %v", err)
	}
	if tasks != 0 {
		t.Fatalf("未知 runtime 不得创建 run，got %d 个 cloud_agent 任务", tasks)
	}
}

// TestRunConfigWiringCreationPersistsConfiguredRuntime 断言合法 runtime 能建 run 并落库。
func TestRunConfigWiringCreationPersistsConfiguredRuntime(t *testing.T) {
	s, _ := wiringTestService(t)
	req := agentTestRequest()
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon"}
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("CreateCloudAgentRun(runtime=dramagon) error = %v, want nil", err)
	}
	execution, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(execution)
	if err != nil {
		t.Fatal(err)
	}
	if state.Request.RunConfig == nil || state.Request.RunConfig.Runtime != "dramagon" {
		t.Fatalf("落库的 run 配置 = %+v, want runtime=dramagon", state.Request.RunConfig)
	}
}

// TestRunConfigWiringExecutionRequestKeepsConfiguredRuntime 断言执行侧把 runtime 写进
// 发给运行时的请求；未知 runtime 在执行侧同样报错，不静默回退。
func TestRunConfigWiringExecutionRequestKeepsConfiguredRuntime(t *testing.T) {
	s, _ := wiringTestService(t)
	req := agentTestRequest()
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon"}
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("CreateCloudAgentRun(runtime=dramagon) error = %v, want nil", err)
	}
	build := func(config *CloudAgentRunConfig) (cloudAgentPiProcessRequest, error) {
		task, state, err := s.cloudAgentTask("user", run.ID)
		if err != nil {
			t.Fatalf("读取 run 失败: %v", err)
		}
		execution, err := s.repo.CloudAgent("user", run.ID)
		if err != nil {
			t.Fatalf("读取执行记录失败: %v", err)
		}
		runtimeState, err := cloudAgentDecode(execution)
		if err != nil {
			t.Fatalf("解码执行记录失败: %v", err)
		}
		runtimeState.Request.RunConfig = config
		input := map[string]any{}
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			t.Fatalf("解析任务输入失败: %v", err)
		}
		canonical := stateCanonicalFromInput(input)
		return s.buildEnhancedPiRequest(context.Background(), EnhancedPiRequestParams{
			UserID: "user", RunID: run.ID, CanvasID: state.Request.CanvasID,
			Prompt: state.Request.Prompt, SystemPrompt: canonical.SystemPrompt,
			ModelID:      firstNonEmpty(state.Request.ChannelModelKey, state.Request.Model),
			RuntimeState: &runtimeState, Canonical: &canonical,
		})
	}
	request, err := build(&CloudAgentRunConfig{Runtime: "dramagon"})
	if err != nil {
		t.Fatalf("buildEnhancedPiRequest(runtime=dramagon) error = %v, want nil", err)
	}
	if request.Runtime != "dramagon" {
		t.Fatalf("运行时请求的 runtime = %q, want dramagon", request.Runtime)
	}
	// 缺省（nil）必须留空：注册表按默认实现解析，行为与今天一致。
	request, err = build(nil)
	if err != nil {
		t.Fatalf("buildEnhancedPiRequest(缺省) error = %v, want nil", err)
	}
	if request.Runtime != "" {
		t.Fatalf("缺省时运行时请求的 runtime = %q, want 空", request.Runtime)
	}
	// 执行侧同样不得静默回退。
	if _, err := build(&CloudAgentRunConfig{Runtime: "nonexistent-runtime"}); err == nil {
		t.Fatal("buildEnhancedPiRequest(未知 runtime) error = nil, want 明确错误（不静默回退）")
	}
}

// TestRunConfigWiringSelectsConfiguredRuntime 断言配置真的经注册表选中了对应实现：
// 用只打印一条 runtime_error 的假入口顶替 dramagon，内嵌进程路径不需要网络、
// 数据库或真实 adapter，却能分辨「请求里的 runtime 有没有落到 ProcessRequest.Runtime」。
//
// 未知 runtime 的断言在任何机器上都会跑（注册表在申请进程名额、创建运行目录之前就报错）；
// 「拉起假实现」需要 runtime 运行目录，本机（Windows 目录权限模型）过不了私有性校验，
// 此时跳过，CI 上会真跑。
func TestRunConfigWiringSelectsConfiguredRuntime(t *testing.T) {
	t.Setenv("YINGCE_AGENT_URL", "")
	t.Setenv("YINGCE_AGENT_TEMP_DIR", t.TempDir())
	t.Setenv("CANVAS_DRAMAGON_RUNTIME_DIR", fakeAgentRuntimeDir(t, "runtime.mjs", "fake-dramagon"))

	// 未知 runtime：注册表必须报错，且不得静默回退到默认实现。
	// 这一条证明请求里的 runtime 标识确实进了 agentruntime.ProcessRequest.Runtime。
	err := runWiringAgentRuntime("nonexistent-runtime")
	if err == nil {
		t.Fatal("未知 runtime：error = nil, want 注册表明确报错")
	}
	if !strings.Contains(err.Error(), `unknown Agent runtime "nonexistent-runtime"`) {
		t.Fatalf("未知 runtime：error = %v, want 含 unknown Agent runtime 与 runtime 名", err)
	}
	if strings.Contains(err.Error(), "fake-dramagon") {
		t.Fatalf("未知 runtime 被静默回退到某个实现: %v", err)
	}

	unsupported := ""
	for _, testCase := range []struct {
		name    string
		runtime string
		want    string
	}{
		{"缺省走默认 dramagon", "", "fake-dramagon"},
		{"显式 dramagon", "dramagon", "fake-dramagon"},
	} {
		err := runWiringAgentRuntime(testCase.runtime)
		if err == nil {
			t.Fatalf("%s：error = nil, want 假 runtime 报的 runtime_error", testCase.name)
		}
		if strings.Contains(err.Error(), "unknown Agent runtime") {
			t.Fatalf("%s：已登记的 runtime 不得被注册表拒绝: %v", testCase.name, err)
		}
		if strings.Contains(err.Error(), "create Agent runtime directory") {
			unsupported = err.Error()
			continue
		}
		if !strings.Contains(err.Error(), testCase.want) {
			t.Fatalf("%s：error = %v, want 含 %s（注册表必须按请求选中对应实现）", testCase.name, err, testCase.want)
		}
	}
	if unsupported != "" {
		t.Skip("本机无法创建 Agent 运行目录（" + unsupported + "）；CI 上会真跑")
	}
}

// runWiringAgentRuntime 用给定 runtime 标识跑一次真实的 runCloudAgentPi（内嵌进程路径）。
func runWiringAgentRuntime(runtimeName string) error {
	noop := func(context.Context, map[string]json.RawMessage) (any, error) { return nil, nil }
	request := cloudAgentPiProcessRequest{
		Runtime: runtimeName, Prompt: "p", SystemPrompt: "s",
		Model: json.RawMessage(`{"id":"text-test"}`), Tools: []json.RawMessage{},
	}
	return runCloudAgentPi(context.Background(), request, cloudAgentPiBridge{Model: noop, Tool: noop, Event: noop})
}

// fakeAgentRuntimeDir 写一个只打印一条 runtime_error 的假 runtime 入口，marker 用来分辨
// 到底拉起的是哪个实现。
func fakeAgentRuntimeDir(t *testing.T, entry, marker string) string {
	t.Helper()
	dir := t.TempDir()
	script := `process.stdout.write(JSON.stringify({event:"runtime_error",message:"` + marker + `"}` + "\n" + `);` + "\n"
	if err := os.WriteFile(filepath.Join(dir, entry), []byte(script), 0o600); err != nil {
		t.Fatalf("写假 runtime 入口失败: %v", err)
	}
	return dir
}

// wiringTestService 建一个带真实 sqlite 的 Service；本机无 cgo 时按 requires cgo 跳过。
func wiringTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "wiring.db")+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		if strings.Contains(err.Error(), "requires cgo") {
			t.Skip("本机无 cgo，sqlite 驱动不可用（CI 上会真跑）")
		}
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	s, db, _, _ := creationTestServiceOnDatabase(t, db)
	if err := db.Create(&model.CanvasProject{ID: "agent-canvas", UserID: "user", PayloadJSON: `{"nodes":[]}`}).Error; err != nil {
		t.Fatal(err)
	}
	return s, db
}
