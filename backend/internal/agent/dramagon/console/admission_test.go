package console

import (
	"errors"
	"math"
	"testing"

	"yingce/backend/internal/agent/dramagon"
)

// 本文件是 G-01-13 收口的 console 侧判定算术测试：准入预算（budget.go）与执行路由
// （routing.go）的规则全部落在本包，宿主只调用。宿主侧的接线守卫见 app/console_wiring_test.go。

// TestConsoleRoutingRunRouteJudgesExecutionForm 断言准入路由的执行形态判定：
// 受管模型齐备 → 桥形态；否则按 adapter 形态；团队 run 搭受管模型也是桥形态
// （成员各自的 adapter 是成员级配置，不改变 run 的形态）。
func TestConsoleRoutingRunRouteJudgesExecutionForm(t *testing.T) {
	router := NewRouter([]string{t.TempDir()}, nil)
	for _, testCase := range []struct {
		name        string
		config      dramagon.RunConfig
		input       RunRouteInput
		wantForm    ExecutionForm
		wantAdapter string
	}{
		{"缺省 + 受管模型 → 桥形态", dramagon.RunConfig{}, RunRouteInput{ManagedModelReady: true}, FormBridge, ""},
		{"任务级 adapter + 受管模型 → 桥形态（桥内选 adapter）", dramagon.RunConfig{Agent: "dsh"}, RunRouteInput{ManagedModelReady: true}, FormBridge, "dsh"},
		{"adapter + 无受管模型 → adapter 形态", dramagon.RunConfig{Agent: "dsh"}, RunRouteInput{}, FormAdapter, "dsh"},
		{"团队 + 受管模型 → 桥形态", dramagon.RunConfig{}, RunRouteInput{ManagedModelReady: true, Team: true}, FormBridge, ""},
	} {
		route, err := router.RouteRun(testCase.config, testCase.input)
		if err != nil {
			t.Fatalf("%s：RouteRun error = %v", testCase.name, err)
		}
		if route.Form != testCase.wantForm || route.Adapter != testCase.wantAdapter {
			t.Fatalf("%s：RouteRun = %+v, want form=%s adapter=%q", testCase.name, route, testCase.wantForm, testCase.wantAdapter)
		}
	}
}

// TestConsoleRoutingRunRouteRejectsContradictions 断言准入路由真实拒绝矛盾输入：
// 任务级 adapter 与团队编排同时声明（执行体歧义）、无受管模型又无 adapter（空执行体），
// 以及注册表解析失败照常传播。
func TestConsoleRoutingRunRouteRejectsContradictions(t *testing.T) {
	router := NewRouter([]string{t.TempDir()}, func(name string) bool { return name == "dsh" })

	// 矛盾组合：任务级 adapter + 团队编排。团队 run 的执行体是成员，任务级 adapter
	// 会被团队路径静默丢弃——必须在准入拒绝，不留"指定了 A 却跑 B"的歧义。
	if _, err := router.RouteRun(dramagon.RunConfig{Agent: "dsh"}, RunRouteInput{ManagedModelReady: true, Team: true}); err == nil {
		t.Fatal("任务级 adapter 与团队编排同时声明必须被拒绝")
	}
	// 空执行体：既无受管模型又无 adapter，run 没有任何可执行的东西。
	if _, err := router.RouteRun(dramagon.RunConfig{}, RunRouteInput{}); err == nil {
		t.Fatal("无受管模型且无 adapter 的 run 必须被拒绝")
	}
	// 注册表判定照常生效：未知 adapter 被拒。
	if _, err := router.RouteRun(dramagon.RunConfig{Agent: "ghost"}, RunRouteInput{ManagedModelReady: true}); err == nil {
		t.Fatal("adapter 注册表里没有的 adapter 必须被拒绝")
	}
	// workspace 越界经 Resolve 的白名单校验照常拒绝。
	if _, err := router.RouteRun(dramagon.RunConfig{Workspace: "../escape"}, RunRouteInput{ManagedModelReady: true}); err == nil {
		t.Fatal("workspace 越界必须被拒绝")
	}
}

// TestConsoleBudgetAdmissionNormalizesRequestBudget 断言准入预算的判定与归一化算术：
// 负数预算拒绝、积分上限区间 (0, ceiling]、步数钳位与步数判超边界，以及装配面入口
// AdmitBudget 按宿主策略执行。
func TestConsoleBudgetAdmissionNormalizesRequestBudget(t *testing.T) {
	if err := (RequestBudget{MaxGenerationTasks: -1}).ValidateNonNegative(); !errors.Is(err, ErrNegativeBudget) {
		t.Fatalf("负数生成预算必须返回 ErrNegativeBudget，got %v", err)
	}
	if err := (RequestBudget{MaxVideoSeconds: -1}).ValidateNonNegative(); !errors.Is(err, ErrNegativeBudget) {
		t.Fatalf("负数视频秒数必须返回 ErrNegativeBudget，got %v", err)
	}
	if err := (RequestBudget{MaxSteps: -1}).ValidateNonNegative(); !errors.Is(err, ErrNegativeBudget) {
		t.Fatalf("负数步数必须返回 ErrNegativeBudget，got %v", err)
	}
	if err := (RequestBudget{MaxGenerationTasks: 1, MaxVideoSeconds: 2, MaxSteps: 3}).ValidateNonNegative(); err != nil {
		t.Fatalf("非负预算必须通过：%v", err)
	}

	const ceiling = 1_000_000.0
	for _, testCase := range []struct {
		name    string
		credits float64
		wantErr bool
	}{
		{"上界本身合法", ceiling, false},
		{"区间内合法", 1, false},
		{"零拒绝", 0, true},
		{"负数拒绝", -1, true},
		{"NaN 拒绝", math.NaN(), true},
		{"正无穷拒绝", math.Inf(1), true},
		{"超上界拒绝", ceiling + 1, true},
	} {
		err := (RequestBudget{MaxCredits: testCase.credits}).ValidateCredits(ceiling)
		if (err != nil) != testCase.wantErr {
			t.Fatalf("%s：ValidateCredits(%v) error = %v", testCase.name, testCase.credits, err)
		}
		if testCase.wantErr && !errors.Is(err, ErrCreditCeiling) {
			t.Fatalf("%s：必须返回 ErrCreditCeiling，got %v", testCase.name, err)
		}
	}

	for _, testCase := range []struct {
		name      string
		maxSteps  int
		stepLimit int
		want      int
	}{
		{"零 = 不限制", 0, 9999, 0},
		{"区间内原样保留", 10, 9999, 10},
		{"正数夹到钳位", 20000, 9999, 9999},
		{"负数不是不限制的输入（先过 Validate）", -5, 9999, 0},
	} {
		if got := (RequestBudget{MaxSteps: testCase.maxSteps}).NormalizedStepLimit(testCase.stepLimit); got != testCase.want {
			t.Fatalf("%s：NormalizedStepLimit = %d, want %d", testCase.name, got, testCase.want)
		}
	}

	for _, testCase := range []struct {
		name      string
		step      int
		stepLimit int
		want      bool
	}{
		{"未达上限放行", 9, 10, false},
		{"达到上限判超", 10, 10, true},
		{"超过上限判超", 11, 10, true},
		{"零上限不限", 1 << 20, 0, false},
	} {
		if got := StepsExhausted(testCase.step, testCase.stepLimit); got != testCase.want {
			t.Fatalf("%s：StepsExhausted(%d, %d) = %v, want %v", testCase.name, testCase.step, testCase.stepLimit, got, testCase.want)
		}
	}

	// 装配面入口按宿主策略执行：钳位与上界都来自 Options.BudgetPolicy。
	op := New(Options{BudgetPolicy: BudgetPolicy{StepCeiling: 5, CreditCeiling: 10}})
	budget, err := op.AdmitBudget(RequestBudget{MaxCredits: 1, MaxSteps: 20000})
	if err != nil {
		t.Fatalf("AdmitBudget error = %v", err)
	}
	if budget.MaxSteps != 5 {
		t.Fatalf("AdmitBudget 步数钳位 = %d, want 5（策略来自装配面）", budget.MaxSteps)
	}
	if _, err := op.AdmitBudget(RequestBudget{MaxCredits: 11}); !errors.Is(err, ErrCreditCeiling) {
		t.Fatalf("超过装配面积分上界必须返回 ErrCreditCeiling，got %v", err)
	}
	// 零策略装配面 fail-closed：不给上界就放行积分等于没有预算纪律。
	if _, err := New(Options{}).AdmitBudget(RequestBudget{MaxCredits: 1}); !errors.Is(err, ErrCreditCeiling) {
		t.Fatalf("零策略装配面必须拒绝积分预算，got %v", err)
	}
}
