package app

import (
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/agent/dramagon/console"
	"yingce/backend/internal/database"
	"yingce/backend/internal/repository"
)

// 本文件是 G-01-13 收口的守卫：逐个证明 run 准入对操作台装配面（console.Console）的调用
// 是行为性的，不是装饰性的。判定方式是「注入式反证」：给 Service 注入一个策略与生产默认
// 不同的装配面，断言准入结果跟着装配面走——若有人移除 T1/T2 的 console 调用点（预算归一化
// / 路由判定退回 app 内联算术或硬编码），注入的策略不再生效，对应测试转红。
//
// 与「移除即红」的对应关系：
//   - 移除组合根的装配点（service.go newService） → TestConsoleWiringFacadeAssembledAtCompositionRoot 红
//   - 移除准入的预算调用（Console.AdmitBudget）   → TestConsoleWiringBudgetAdmissionFollowsFacadePolicy 红
//   - 移除准入的路由调用（Console.RouteRun）      → TestConsoleWiringRouteAdmissionRejectsAdapterTeamConflict 红
//
// 落库观测（路由判定持久化到 run 状态）由 TestConsoleRoutingAdmissionPersistsVerdict 守住；
// 预算判定与迁移前逐字一致由 TestCloudAgentBudget* 系列守住。

// TestConsoleWiringFacadeAssembledAtCompositionRoot 断言组合根装配了操作台装配面，且
// 生产策略（步数钳位 / 积分上界 / 工作空间白名单根）来自宿主常量与数据目录。
func TestConsoleWiringFacadeAssembledAtCompositionRoot(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "console-wiring.db")+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		if strings.Contains(err.Error(), "requires cgo") {
			t.Skip("本机无 cgo，sqlite 驱动不可用（CI 上会真跑）")
		}
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("取底层 sql.DB 失败: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(database.Models()...); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	dataDir := t.TempDir()
	service := newService(repository.New(db), dataDir)

	if service.agentConsole == nil {
		t.Fatal("组合根必须装配操作台装配面（移除 newService 的装配点会让本测试转红）")
	}
	// 白名单根与宿主数据目录同源。
	wantRoots := service.agentWorkspaceRoots()
	gotRoots := service.agentConsole.Roots()
	if len(gotRoots) != len(wantRoots) {
		t.Fatalf("装配面白名单根 = %v, want %v", gotRoots, wantRoots)
	}
	for i := range wantRoots {
		if gotRoots[i] != wantRoots[i] {
			t.Fatalf("装配面白名单根 = %v, want %v", gotRoots, wantRoots)
		}
	}
	// 生产预算策略经装配面生效：步数钳位来自宿主常量。
	budget, err := service.agentConsoleFacade().AdmitBudget(console.RequestBudget{MaxCredits: 1, MaxSteps: 1 << 30})
	if err != nil {
		t.Fatalf("AdmitBudget error = %v", err)
	}
	if budget.MaxSteps != cloudAgentMaxStepsLimit {
		t.Fatalf("组合根装配面的步数钳位 = %d, want %d（生产策略常量）", budget.MaxSteps, cloudAgentMaxStepsLimit)
	}
}

// TestConsoleWiringBudgetAdmissionFollowsFacadePolicy 注入一个策略与生产默认不同的装配面
// （步数钳位 5、积分上界 10），断言准入预算跟着装配面走。移除 T1 的 AdmitBudget 调用点、
// 把钳位算术退回 app 内联后，注入策略不再生效，本测试转红。
func TestConsoleWiringBudgetAdmissionFollowsFacadePolicy(t *testing.T) {
	service := &Service{dataDir: t.TempDir(), agentConsole: console.New(console.Options{BudgetPolicy: console.BudgetPolicy{StepCeiling: 5, CreditCeiling: 10}})}
	req := CloudAgentRequest{ChannelID: "channel", ChannelModelKey: "text-test"}
	req.Budget.MaxCredits = 1
	req.Budget.MaxSteps = 20000

	admission, err := service.admitCloudAgentRun(req)
	if err != nil {
		t.Fatalf("admitCloudAgentRun error = %v, want nil", err)
	}
	if admission.Budget.MaxSteps != 5 {
		t.Fatalf("注入装配面的步数钳位没有被准入采纳 = %d, want 5（移除 AdmitBudget 调用点会让本断言转红）", admission.Budget.MaxSteps)
	}
	if admission.Budget.MaxCredits != 1 {
		t.Fatalf("归一化预算丢了积分上限 = %+v", admission.Budget)
	}
	// 受管模型齐备（渠道 + 模型键）→ 桥形态。
	if admission.Route.Form != console.FormBridge {
		t.Fatalf("受管模型齐备的 run 必须判为桥形态，got %+v", admission.Route)
	}
	// 注入装配面的积分上界同样生效。
	req.Budget.MaxCredits = 11
	if _, err := service.admitCloudAgentRun(req); err == nil {
		t.Fatal("超过注入装配面积分上界的预算必须被拒绝")
	}
	// 反例对照：不注入装配面（惰性默认装配）时同一请求夹到生产钳位——差异只来自装配面策略。
	defaultService := &Service{dataDir: t.TempDir()}
	req.Budget.MaxCredits = 1
	defaultAdmission, err := defaultService.admitCloudAgentRun(req)
	if err != nil {
		t.Fatalf("默认装配面准入 error = %v, want nil", err)
	}
	if defaultAdmission.Budget.MaxSteps != cloudAgentMaxStepsLimit {
		t.Fatalf("默认装配面的步数钳位 = %d, want %d", defaultAdmission.Budget.MaxSteps, cloudAgentMaxStepsLimit)
	}
}

// TestConsoleWiringRouteAdmissionRejectsAdapterTeamConflict 断言准入路由的两类真实拒绝：
// 任务级 adapter 与团队编排同时声明（执行体歧义，今天会被团队路径静默丢弃）必须被拒；
// 装配面注入的 adapter 注册表判定生效（未知 adapter 被拒）。移除 T2 的 RouteRun 调用点后，
// 矛盾组合会静默通过，本测试转红。
func TestConsoleWiringRouteAdmissionRejectsAdapterTeamConflict(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	service.agentConsole = console.New(console.Options{
		WorkspaceRoots: service.agentWorkspaceRoots(),
		BudgetPolicy:   console.BudgetPolicy{StepCeiling: cloudAgentMaxStepsLimit, CreditCeiling: cloudAgentMaxCreditsLimit},
		AdapterLookup:  func(name string) bool { return name == "dsh" },
	})
	req := CloudAgentRequest{LogicalModelID: "lm-1"}
	req.Budget.MaxCredits = 1

	// 合法：任务级 adapter + 受管模型 → 桥形态、桥内选 adapter。
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	admission, err := service.admitCloudAgentRun(req)
	if err != nil {
		t.Fatalf("admitCloudAgentRun(dsh) error = %v, want nil", err)
	}
	if admission.Route.Form != console.FormBridge || admission.Route.Adapter != "dsh" || admission.Route.Runtime != "dramagon" {
		t.Fatalf("路由判定 = %+v, want 桥形态 + adapter=dsh + runtime=dramagon", admission.Route)
	}

	// 矛盾组合：任务级 adapter + 团队编排 → 拒绝。
	req.RunConfig = &CloudAgentRunConfig{Agent: "dsh", Team: []CloudAgentTeamMember{{ID: "worker-1", Role: "worker", Adapter: "dsh", Model: "m"}}}
	if _, err := service.admitCloudAgentRun(req); err == nil {
		t.Fatal("任务级 adapter 与团队编排同时声明必须被准入拒绝（移除 RouteRun 调用点后该组合静默通过，本断言转红）")
	}

	// 装配面注入的注册表判定：未知 adapter 被拒。
	req.RunConfig = &CloudAgentRunConfig{Agent: "ghost"}
	if _, err := service.admitCloudAgentRun(req); err == nil {
		t.Fatal("装配面 adapter 注册表里没有的 adapter 必须被准入拒绝")
	}
}

// TestConsoleRoutingAdmissionPersistsVerdict 走真实建 run 路径，断言路由判定持久化到
// run 状态（供观测与 REQ-14 扩展）。移除 RouteRun 调用点后状态里不再有判定记录，本测试转红。
func TestConsoleRoutingAdmissionPersistsVerdict(t *testing.T) {
	s, _ := wiringTestService(t)
	req := agentTestRequest()
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("CreateCloudAgentRun error = %v, want nil", err)
	}
	_, state, err := s.cloudAgentTask("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Admission.Route.Form != console.FormBridge || state.Admission.Route.Adapter != "dsh" || state.Admission.Route.Runtime != "dramagon" {
		t.Fatalf("路由判定没有落库：%+v", state.Admission.Route)
	}
	if state.Admission.Budget.MaxCredits != 1 {
		t.Fatalf("准入预算记录没有落库：%+v", state.Admission.Budget)
	}
}

// TestCloudAgentRunConfigAdmissionBudgetClampPersists 走真实建 run 路径，断言预算归一化
// 结果（正数步数夹到策略钳位）持久化到 run 状态。
func TestCloudAgentRunConfigAdmissionBudgetClampPersists(t *testing.T) {
	s, _ := wiringTestService(t)
	req := agentTestRequest()
	req.Budget.MaxSteps = 20000
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("CreateCloudAgentRun error = %v, want nil", err)
	}
	_, state, err := s.cloudAgentTask("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Admission.Budget.MaxSteps != cloudAgentMaxStepsLimit {
		t.Fatalf("落库的归一化步数上限 = %d, want %d", state.Admission.Budget.MaxSteps, cloudAgentMaxStepsLimit)
	}
	if state.Admission.Route.Form != console.FormBridge {
		t.Fatalf("落库的路由形态 = %q, want %q", state.Admission.Route.Form, console.FormBridge)
	}
}

// TestCloudAgentBudgetAdmissionPreservesLegacyRejections 断言预算判定与迁移前逐字一致：
// 负数预算与非法积分上限的准入报错文案不变（既有请求的行为零变化）。
func TestCloudAgentBudgetAdmissionPreservesLegacyRejections(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	req := CloudAgentRequest{ChannelID: "channel", ChannelModelKey: "text-test"}
	req.Budget.MaxCredits = 1

	req.Budget.MaxSteps = -1
	_, err := service.admitCloudAgentRun(req)
	if err == nil || err.Error() != "生成任务、视频秒数和模型调用步数预算不能为负数" {
		t.Fatalf("负数步数预算的准入报错 = %v, want 与迁移前逐字一致", err)
	}

	req.Budget.MaxSteps = 0
	req.Budget.MaxCredits = 0
	_, err = service.admitCloudAgentRun(req)
	if err == nil || err.Error() != "本轮积分上限必须大于 0 且不超过 1000000" {
		t.Fatalf("积分上限的准入报错 = %v, want 与迁移前逐字一致", err)
	}
}

// TestCloudAgentBudgetStepExhaustedSameSource 断言运行期步数判超与准入归一化同源：
// cloudAgentStepLimit 走 console 归一化，cloudAgentStepBudgetExhausted 走 console 判超，
// 边界行为与迁移前的内联算术逐点一致。
func TestCloudAgentBudgetStepExhaustedSameSource(t *testing.T) {
	req := agentTestRequest()
	req.Budget.MaxSteps = 10
	if limit := cloudAgentStepLimit(req); limit != 10 {
		t.Fatalf("cloudAgentStepLimit = %d, want 10", limit)
	}
	state := &cloudAgentRuntime{Request: req}
	state.Step = 9
	if cloudAgentStepBudgetExhausted(state) {
		t.Fatal("步数 9/10 不应判超")
	}
	state.Step = 10
	if !cloudAgentStepBudgetExhausted(state) {
		t.Fatal("步数达到上限必须判超")
	}
	// 钳位与运行期判超同源：请求带 20000 步，生效上限是 9999。
	req.Budget.MaxSteps = 20000
	state.Request = req
	state.Step = 9999
	if !cloudAgentStepBudgetExhausted(state) {
		t.Fatal("钳位后的上限必须在 9999 判超")
	}
	// 零 = 不限制。
	req.Budget.MaxSteps = 0
	state.Request = req
	state.Step = 1 << 20
	if cloudAgentStepBudgetExhausted(state) {
		t.Fatal("零步数上限表示不限制")
	}
	// nil 状态 fail-closed。
	if !cloudAgentStepBudgetExhausted(nil) {
		t.Fatal("nil 状态必须按已耗尽处理")
	}
}
