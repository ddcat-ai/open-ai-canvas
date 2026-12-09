package console

import (
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/agent/dramagon"
)

// TestConsoleSixResponsibilitiesHaveEntryPoints 断言 D-02 的六个职责在操作台上各有一个
// 可调用入口（不是只有目录没有装配面）：进程治理 / 工作空间 / 并发 / 路由 / 预算 /
// 团队编排。任何一项被删掉或退化成空实现，这里会编译失败或断言失败。
func TestConsoleSixResponsibilitiesHaveEntryPoints(t *testing.T) {
	root := t.TempDir()
	console := New(Options{WorkspaceRoots: []string{root}, Budget: Limits{MaxToolCalls: 2}})

	// 进程治理：构造监督者（不 Start，不起进程）。
	supervisor, err := console.Process(dramagon.Config{Command: "dramagon-noop"})
	if err != nil || supervisor == nil {
		t.Fatalf("进程治理入口不可用：supervisor=%v err=%v", supervisor, err)
	}
	if _, err := console.Process(dramagon.Config{}); err == nil {
		t.Fatal("空命令必须被进程治理拒绝，而不是构造出一个起不来的监督者")
	}

	// 工作空间：白名单根下的相对标识解析成绝对路径。
	dir, err := console.Workspace("wt-a")
	if err != nil || dir != filepath.Join(root, "wt-a") {
		t.Fatalf("工作空间入口 = (%q, %v)，want %q", dir, err, filepath.Join(root, "wt-a"))
	}

	// 并发：消息总线（共享批次队列 + 唤醒语义）。
	mailbox := console.Mailbox()
	if mailbox == nil {
		t.Fatal("并发入口必须给出消息总线")
	}

	// 团队编排：成员只经 mailbox 协作；非法成员清单必须报错。
	team, err := console.Team(mailbox,
		dramagon.Member{ID: "manager", Role: dramagon.RoleManager, Adapter: "dsh"},
		dramagon.Member{ID: "worker", Role: dramagon.RoleWorker, Adapter: "dsh"},
	)
	if err != nil || team == nil {
		t.Fatalf("团队编排入口不可用：team=%v err=%v", team, err)
	}
	if _, err := console.Team(mailbox, dramagon.Member{ID: "x", Role: dramagon.RoleManager}); err == nil {
		t.Fatal("缺 adapter 的成员必须被团队编排拒绝")
	}

	// 路由：注册表里的 runtime 可解析。
	route, err := console.Route(dramagon.RunConfig{Runtime: "dramagon", Agent: "dsh"})
	if err != nil || route.Runtime != "dramagon" || route.Adapter != "dsh" {
		t.Fatalf("路由入口 = (%+v, %v)", route, err)
	}

	// 预算：按操作台默认上限开账本。
	budget, err := console.NewBudget()
	if err != nil || budget == nil {
		t.Fatalf("预算入口不可用：budget=%v err=%v", budget, err)
	}
	if budget.Limits().MaxToolCalls != 2 {
		t.Fatalf("预算入口没有继承操作台上限：%+v", budget.Limits())
	}
}

// TestConsoleRoutesThroughRegistryWithoutNameBranching 断言路由经注册表解析：
// 未知 runtime 报错（不静默回退到默认实现），显式空白报错，缺省留空交给注册表。
func TestConsoleRoutesThroughRegistryWithoutNameBranching(t *testing.T) {
	console := New(Options{WorkspaceRoots: []string{t.TempDir()}})

	// 缺省：runtime / adapter / model / workspace 全留空，由注册表与 runtime 侧解析。
	route, err := console.Route(dramagon.RunConfig{})
	if err != nil {
		t.Fatalf("缺省配置必须可解析：%v", err)
	}
	if route.Runtime != "" || route.Adapter != "" || route.Model != "" || route.Workspace != "" {
		t.Fatalf("缺省路由必须留空（不得补成某个具体名字）：%+v", route)
	}

	// 未知 runtime：注册表解析失败即报错，绝不静默回退。
	if _, err := console.Route(dramagon.RunConfig{Runtime: "nonexistent-runtime"}); err == nil {
		t.Fatal("未知 runtime 必须报错，不得静默回退到默认实现")
	}

	// 显式空白：不是缺省，是错误。
	for _, config := range []dramagon.RunConfig{
		{Runtime: "  "},
		{Agent: "  "},
		{Model: "  "},
	} {
		if _, err := console.Route(config); err == nil {
			t.Fatalf("显式空白配置必须报错：%+v", config)
		}
	}

	// 标识归一化：前后空白被 trim 后再交给注册表。
	route, err = console.Route(dramagon.RunConfig{Runtime: " dramagon ", Agent: " dsh ", Model: " m1 "})
	if err != nil {
		t.Fatalf("带空白的合法配置必须可解析：%v", err)
	}
	if route.Runtime != "dramagon" || route.Adapter != "dsh" || route.Model != "m1" {
		t.Fatalf("路由结果未归一化：%+v", route)
	}
}

// TestConsoleAdapterLookupRejectsUnknownAdapter 断言宿主注入 adapter 注册表时，
// 未知 adapter 在本层就被拒绝；没注入时不判定（交给 runtime 侧注册表）。
func TestConsoleAdapterLookupRejectsUnknownAdapter(t *testing.T) {
	withRegistry := New(Options{
		WorkspaceRoots: []string{t.TempDir()},
		AdapterLookup:  func(name string) bool { return name == "dsh" },
	})
	if _, err := withRegistry.Route(dramagon.RunConfig{Agent: "dsh"}); err != nil {
		t.Fatalf("注册表里的 adapter 必须可解析：%v", err)
	}
	if _, err := withRegistry.Route(dramagon.RunConfig{Agent: "ghost"}); err == nil {
		t.Fatal("注册表里没有的 adapter 必须报错")
	}

	withoutRegistry := New(Options{WorkspaceRoots: []string{t.TempDir()}})
	route, err := withoutRegistry.Route(dramagon.RunConfig{Agent: "ghost"})
	if err != nil || route.Adapter != "ghost" {
		t.Fatalf("未注入注册表时本层不判定存在性：route=%+v err=%v", route, err)
	}
}

// TestConsoleWorkspaceStaysUnderAllowedRoots 断言工作空间只在白名单根下分配：
// 绝对路径、.. 逃逸、空标识与无白名单根一律拒绝。
func TestConsoleWorkspaceStaysUnderAllowedRoots(t *testing.T) {
	root := t.TempDir()
	console := New(Options{WorkspaceRoots: []string{root}})

	if _, err := console.Workspace("nested/wt-b"); err != nil {
		t.Fatalf("白名单根下的相对标识必须可用：%v", err)
	}
	for _, name := range []string{"", "   ", filepath.Join(root, "abs"), "../escape", "a/../../escape"} {
		if _, err := console.Workspace(name); err == nil {
			t.Fatalf("工作空间 %q 必须被拒绝", name)
		}
	}
	if _, err := console.Workspace(""); !errors.Is(err, ErrWorkspaceRequired) {
		t.Fatalf("空标识必须返回 ErrWorkspaceRequired，got %v", err)
	}

	// 没有白名单根：fail-closed，不退化成任意宿主路径。
	empty := New(Options{})
	if _, err := empty.Workspace("wt-a"); !errors.Is(err, ErrNoWorkspaceRoots) {
		t.Fatalf("无白名单根必须返回 ErrNoWorkspaceRoots，got %v", err)
	}
}

// TestConsoleWorkspaceRejectsSymlink 断言根下已存在的符号链接不是工作空间。
func TestConsoleWorkspaceRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("本机不支持创建符号链接：%v", err)
	}
	console := New(Options{WorkspaceRoots: []string{root}})
	if _, err := console.Workspace("linked"); err == nil {
		t.Fatal("符号链接不得作为工作空间交出去")
	}
}

// TestConsolePackageDoesNotImportAppOrService 断言操作台层不依赖宿主业务层：包内任何
// .go 文件都不得 import internal/app 或 internal/service。依赖方向只能是 app → console；
// 反向依赖会成环，也让「策略层与操作台各自独立、类型由宿主在装配点对上」的边界失效。
//
// 用 go/parser 解析 import 而不是扫源码文本：测试文件里出现的路径字面量不是 import。
func TestConsolePackageDoesNotImportAppOrService(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取包目录失败：%v", err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 失败：%v", name, err)
		}
		checked++
		for _, imported := range parsed.Imports {
			switch imported.Path.Value {
			case `"yingce/backend/internal/app"`, `"yingce/backend/internal/service"`:
				t.Fatalf("%s 反向依赖宿主业务层：%s", name, imported.Path.Value)
			}
		}
	}
	if checked == 0 {
		t.Fatal("包里没有可检查的 .go 文件，反向依赖断言形同虚设")
	}
}

// TestConsoleWorkspaceResolvesWithoutCreatingDirectory 断言工作空间入口的降级：只解析
// 不建目录。建目录等于给宿主开一个任意路径写入面，目录由 runtime 的 run-directory
// 机制在自己的临时目录里创建。
func TestConsoleWorkspaceResolvesWithoutCreatingDirectory(t *testing.T) {
	root := t.TempDir()
	console := New(Options{WorkspaceRoots: []string{root}})
	dir, err := console.Workspace("wt-fresh")
	if err != nil {
		t.Fatalf("白名单根下的相对标识必须可解析：%v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("工作空间入口不得建目录：%s（stat err = %v）", dir, err)
	}
}

// TestConsoleLimitsDefaultToUnlimited 断言装配面的默认预算上限是不限制（零值），与
// policy.Budget 的口径一致：宿主不显式给上限时，账本不替宿主做超限判定。
func TestConsoleLimitsDefaultToUnlimited(t *testing.T) {
	console := New(Options{WorkspaceRoots: []string{t.TempDir()}})
	if limits := console.Limits(); limits != (Limits{}) {
		t.Fatalf("装配面默认预算上限 = %+v，want 零值（不限制）", limits)
	}
	budget, err := console.NewBudget()
	if err != nil {
		t.Fatalf("按默认上限开账本失败：%v", err)
	}
	decision, err := budget.Charge(Usage{ContextTokens: 1 << 40, OutputTokens: 1 << 40, ToolCalls: 1 << 20})
	if err != nil || !decision.Allowed || budget.Exhausted() {
		t.Fatalf("默认上限的账本必须不限制：%+v (%v)", decision, err)
	}
}

// TestConsoleBudgetTerminatesOnOverLimit 断言预算超限即终局：超限后不再放行任何计量，
// 也不再累加用量；零值上限表示不限制；负数上限是配置错误。
func TestConsoleBudgetTerminatesOnOverLimit(t *testing.T) {
	budget, err := NewBudget(Limits{MaxContextTokens: 100, MaxOutputTokens: 50, MaxToolCalls: 2})
	if err != nil {
		t.Fatalf("构造预算失败：%v", err)
	}

	decision, err := budget.Charge(Usage{ContextTokens: 60, OutputTokens: 10, ToolCalls: 1})
	if err != nil || !decision.Allowed || decision.Terminal {
		t.Fatalf("上限内的计量必须放行：%+v (%v)", decision, err)
	}

	decision, err = budget.Charge(Usage{ToolCalls: 2})
	if err != nil {
		t.Fatalf("计量失败：%v", err)
	}
	if decision.Allowed || !decision.Terminal || decision.Dimension != DimensionToolCalls {
		t.Fatalf("工具调用超限必须终局：%+v", decision)
	}
	if decision.Reason == "" {
		t.Fatal("超限判定必须带可直接展示的理由")
	}
	if !budget.Exhausted() {
		t.Fatal("超限后账本必须处于终局")
	}

	// 终局后：不再放行，也不再累加（超限的 run 不允许继续花钱）。
	before := budget.Usage()
	decision, err = budget.Charge(Usage{ContextTokens: 1})
	if err != nil {
		t.Fatalf("终局后的计量不应报错：%v", err)
	}
	if decision.Allowed || !decision.Terminal || decision.Dimension != DimensionToolCalls {
		t.Fatalf("终局后的计量必须维持原判定：%+v", decision)
	}
	if after := budget.Usage(); after != before {
		t.Fatalf("终局后不得再累加用量：before=%+v after=%+v", before, after)
	}

	// 负数用量是调用错误，不记账。
	fresh, err := NewBudget(Limits{MaxToolCalls: 1})
	if err != nil {
		t.Fatalf("构造预算失败：%v", err)
	}
	if _, err := fresh.Charge(Usage{ToolCalls: -1}); !errors.Is(err, ErrNegativeUsage) {
		t.Fatalf("负数用量必须返回 ErrNegativeUsage，got %v", err)
	}
	if fresh.Usage().ToolCalls != 0 {
		t.Fatalf("负数用量不得记账：%+v", fresh.Usage())
	}

	// 零值上限 = 不限制。
	unlimited, err := NewBudget(Limits{})
	if err != nil {
		t.Fatalf("构造预算失败：%v", err)
	}
	decision, err = unlimited.Charge(Usage{ContextTokens: 1 << 40, OutputTokens: 1 << 40, ToolCalls: 1 << 20})
	if err != nil || !decision.Allowed || unlimited.Exhausted() {
		t.Fatalf("零值上限必须不限制：%+v (%v)", decision, err)
	}

	// 负数上限是配置错误。
	if _, err := NewBudget(Limits{MaxToolCalls: -1}); err == nil {
		t.Fatal("负数上限必须被拒绝")
	}
}

// TestConsoleBudgetReportsEachDimension 断言三个维度各自可超限并被区分。
func TestConsoleBudgetReportsEachDimension(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		limits Limits
		usage  Usage
		want   Dimension
	}{
		{"context", Limits{MaxContextTokens: 10}, Usage{ContextTokens: 11}, DimensionContext},
		{"output", Limits{MaxOutputTokens: 10}, Usage{OutputTokens: 11}, DimensionOutput},
		{"tools", Limits{MaxToolCalls: 10}, Usage{ToolCalls: 11}, DimensionToolCalls},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			budget, err := NewBudget(testCase.limits)
			if err != nil {
				t.Fatalf("构造预算失败：%v", err)
			}
			decision, err := budget.Charge(testCase.usage)
			if err != nil {
				t.Fatalf("计量失败：%v", err)
			}
			if decision.Dimension != testCase.want || !decision.Terminal || decision.Allowed {
				t.Fatalf("超限维度 = %+v，want %s", decision, testCase.want)
			}
		})
	}
}
