package app

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
)

// 本文件覆盖票 01-05 T2 的三个后端装配点：路由（handler/api.go）、worker（app/service.go）、
// 播种（cmd/server/main.go）都按编译期常量表 EnabledModules 判档位。测试全部不需要数据库：
// 常量表契约与 ModuleEnabled 语义直接断言；装配点的守卫用 go/ast 读源码断言（装配点是
// 「if 包裹」形态，行为侧无法可靠观测——worker 未启动时 GoLoop 一律返回 false，
// 无法区分「被档位关掉」与「runtime 没启动」）。
//
// 反例说明：若实现改回无条件注册 / 无条件启动 / 无条件播种，
// TestModuleAssemblyWorkerStartGuarded、TestModuleAssemblyRouteGroupsGuarded、
// TestModuleAssemblySeedingGuarded 会因守卫缺失而失败。
// TestModuleAssemblyDisabledWorkersDoNotPanic 只保证关闭态调用安全，不单独构成关档判据。

// moduleContractKeys 是全仓统一的 8 个模块 key（deploy/profiles、cmd/deploy-profile 与本表同一份契约）。
var moduleContractKeys = []string{
	"drama",
	"ecommerce",
	"teams",
	"workbench",
	"traffic",
	"ark",
	"poselib",
	"inspiration",
}

// TestModuleAssemblyContractTable 断言常量表恰好是 8 个契约 key，且 ModuleEnabled 与表取值一致。
// 档位本身（full 全 true / personal 全 false）由生成器决定，这里不硬编码 true/false，
// 否则 personal 档位下本用例会误报。
func TestModuleAssemblyContractTable(t *testing.T) {
	keys := make([]string, 0, len(EnabledModules))
	for key := range EnabledModules {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	want := append([]string(nil), moduleContractKeys...)
	sort.Strings(want)
	if len(keys) != len(want) {
		t.Fatalf("EnabledModules 必须恰好 8 个 key：got %d 个 %v，want %v", len(keys), keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("EnabledModules 的 key 集合与契约不一致：got %v want %v", keys, want)
		}
	}
	for _, key := range want {
		if ModuleEnabled(key) != EnabledModules[key] {
			t.Errorf("ModuleEnabled(%q)=%v 与 EnabledModules[%q]=%v 不一致", key, ModuleEnabled(key), key, EnabledModules[key])
		}
	}
}

// TestModuleAssemblyUnknownKeyDisabled 断言未知 key 返回 false（保守语义：未登记的域不装配）。
func TestModuleAssemblyUnknownKeyDisabled(t *testing.T) {
	for _, key := range []string{"", "unknown", "Drama", "drama ", "modules", "personal"} {
		if ModuleEnabled(key) {
			t.Errorf("未知 key %q 必须返回 false（保守：未登记的域不装配）", key)
		}
	}
}

// TestModuleAssemblyWorkerStartGuarded 断言 StartWorker 里三个域 worker 各自被
// ModuleEnabled(对应 key) 包裹，其余 worker 不受影响（只断言这三个调用受守卫）。
// 灵感流域已由票 01-10 物理搬出，不再有 worker 装配点。
func TestModuleAssemblyWorkerStartGuarded(t *testing.T) {
	assertModuleGuards(t, []moduleGuardRule{
		{file: "service.go", function: "StartWorker", key: "ecommerce", calls: []string{"startEcommerceSkillSyncWorker"}},
		{file: "service.go", function: "StartWorker", key: "ark", calls: []string{"startArkPortraitWorker"}},
		{file: "service.go", function: "StartWorker", key: "drama", calls: []string{"startDramaScheduler"}},
	})
}

// TestModuleAssemblyDisabledWorkersDoNotPanic 断言档位关闭态下四个域 worker 的启动方法
// 在零值 Service 上调用不 panic：未启动的 worker runtime 下 GoLoop 直接返回 false，
// 灵感流按 nil 域短路。临时改写包级 EnabledModules 并在 defer 里恢复，避免污染同包其它测试。
func TestModuleAssemblyDisabledWorkersDoNotPanic(t *testing.T) {
	original := EnabledModules
	disabled := make(map[string]bool, len(moduleContractKeys))
	for _, key := range moduleContractKeys {
		disabled[key] = false
	}
	EnabledModules = disabled
	defer func() { EnabledModules = original }()

	for _, key := range []string{"ecommerce", "ark", "drama", "inspiration"} {
		if ModuleEnabled(key) {
			t.Fatalf("改写后 %q 必须为关闭态，ModuleEnabled 仍返回 true", key)
		}
	}

	svc := &Service{}
	ctx := context.Background()
	starters := []struct {
		name string
		call func()
	}{
		{"startEcommerceSkillSyncWorker", func() { svc.startEcommerceSkillSyncWorker(ctx) }},
		{"startArkPortraitWorker", func() { svc.startArkPortraitWorker() }},
		{"startDramaScheduler", func() { svc.startDramaScheduler() }},
	}
	for _, starter := range starters {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Errorf("%s 在档位关闭态下 panic：%v（关闭态必须安全短路）", starter.name, recovered)
				}
			}()
			starter.call()
		}()
	}

	// 恢复后必须回到原档位取值（防止 defer 之外的路径漏恢复）。
	EnabledModules = original
	for _, key := range moduleContractKeys {
		if ModuleEnabled(key) != original[key] {
			t.Errorf("恢复后 %q 的取值被污染：got %v want %v", key, ModuleEnabled(key), original[key])
		}
	}
}

// TestModuleAssemblyRouteGroupsGuarded 断言 api.go 的域路由按域收拢成分组函数，
// 每组一个 ModuleEnabled(key) 判断；RegisterCanvasAPI 只调用分组函数，
// 不再逐个直接注册域路由（票面：避免逐个 Register* 手写 if）。
func TestModuleAssemblyRouteGroupsGuarded(t *testing.T) {
	const apiFile = "../handler/api.go"
	assertModuleGuards(t, []moduleGuardRule{
		{file: apiFile, function: "registerDramaDomain", key: "drama", calls: []string{"RegisterProjectRoutes"}},
		{file: apiFile, function: "registerEcommerceDomain", key: "ecommerce", calls: []string{"RegisterEcommerceRoutes", "RegisterEcommerceAgentRoutes"}},
		{file: apiFile, function: "registerTeamsDomain", key: "teams", calls: []string{"RegisterTeamWorkspaceRoutes"}},
		{file: apiFile, function: "registerWorkbenchDomain", key: "workbench", calls: []string{"RegisterWorkbenchRoutes"}},
		{file: apiFile, function: "registerTrafficDomain", key: "traffic", calls: []string{"RegisterSiteTrafficRoutes"}},
		{file: apiFile, function: "registerArkDomain", key: "ark", calls: []string{"RegisterArkPortraitRoutes"}},
	})

	// RegisterCanvasAPI 必须经分组函数装配：域路由的直接注册调用不得再出现在其中。
	// 姿势库 / 灵感流两个域已由票 01-10 物理搬出，不再有路由装配点。
	canvasAPI := loadModuleFunc(t, apiFile, "RegisterCanvasAPI")
	direct := map[string]bool{
		"RegisterProjectRoutes":        true,
		"RegisterEcommerceRoutes":      true,
		"RegisterEcommerceAgentRoutes": true,
		"RegisterTeamWorkspaceRoutes":  true,
		"RegisterWorkbenchRoutes":      true,
		"RegisterSiteTrafficRoutes":    true,
		"RegisterArkPortraitRoutes":    true,
	}
	groups := map[string]bool{
		"registerDramaDomain":     true,
		"registerEcommerceDomain": true,
		"registerTeamsDomain":     true,
		"registerWorkbenchDomain": true,
		"registerTrafficDomain":   true,
		"registerArkDomain":       true,
	}
	seenGroups := map[string]bool{}
	for _, record := range moduleCallGuards(canvasAPI.fset, canvasAPI.decl.Body) {
		if direct[record.name] {
			t.Errorf("RegisterCanvasAPI 不得直接注册域路由 %s（第 %d 行）；必须经按域分组的函数", record.name, record.line)
		}
		if groups[record.name] {
			seenGroups[record.name] = true
		}
	}
	for group := range groups {
		if !seenGroups[group] {
			t.Errorf("RegisterCanvasAPI 未调用域分组函数 %s", group)
		}
	}
}

// TestModuleAssemblySeedingGuarded 断言 main.go 的四处播种按档位判断：
// 电商知识三处用 ecommerce，创建台目录用 workbench。
func TestModuleAssemblySeedingGuarded(t *testing.T) {
	const mainFile = "../../cmd/server/main.go"
	assertModuleGuards(t, []moduleGuardRule{
		{file: mainFile, function: "run", key: "ecommerce", calls: []string{"EnsureBundledEcommerceKnowledge"}},
		{file: mainFile, function: "run", key: "ecommerce", calls: []string{"EnsureBuiltinEcommerceKnowledge"}},
		{file: mainFile, function: "run", key: "ecommerce", calls: []string{"EnsureIndustryTaxonomyKnowledge"}},
		{file: mainFile, function: "run", key: "workbench", calls: []string{"ensureBuiltinWorkbenchCatalog"}},
	})
}

// moduleGuardRule 描述一个装配点守卫：哪个文件的哪个函数里，哪些调用必须处于 ModuleEnabled(key) 内。
type moduleGuardRule struct {
	file     string
	function string
	key      string
	calls    []string
}

// moduleFunc 是一个已解析的函数声明及其文件集。
type moduleFunc struct {
	fset *token.FileSet
	decl *ast.FuncDecl
}

// loadModuleFunc 读并解析指定文件的指定函数（路径相对 internal/app，go test 的工作目录即包目录）。
func loadModuleFunc(t *testing.T, relPath string, function string) moduleFunc {
	t.Helper()
	body, err := os.ReadFile(filepath.FromSlash(relPath))
	if err != nil {
		t.Fatalf("读取装配点源码失败 %s：%v", relPath, err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, body, 0)
	if err != nil {
		t.Fatalf("解析装配点源码失败 %s：%v", relPath, err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != function || fn.Body == nil {
			continue
		}
		return moduleFunc{fset: fset, decl: fn}
	}
	t.Fatalf("在 %s 中找不到函数 %s", relPath, function)
	return moduleFunc{}
}

// moduleCallGuard 记录一次调用及其所处的 ModuleEnabled 守卫 key 集合。
type moduleCallGuard struct {
	name   string
	guards []string
	line   int
}

// moduleCallGuards 递归遍历函数体，为每个调用收集它所处的 ModuleEnabled 守卫：
//   - `if ModuleEnabled(k) { ... }` 的 then 分支内调用受 k 守卫；
//   - `if !ModuleEnabled(k) { return }` 早退守卫之后的同级语句受 k 守卫。
func moduleCallGuards(fset *token.FileSet, body *ast.BlockStmt) []moduleCallGuard {
	out := []moduleCallGuard{}
	var visitExpr func(node ast.Node, guards []string)
	var visitStmt func(stmt ast.Stmt, guards []string)
	var visitBlock func(block *ast.BlockStmt, guards []string)

	visitExpr = func(node ast.Node, guards []string) {
		if node == nil {
			return
		}
		ast.Inspect(node, func(child ast.Node) bool {
			if child == nil {
				return false
			}
			if call, ok := child.(*ast.CallExpr); ok {
				if name, ok := moduleCallName(call); ok {
					out = append(out, moduleCallGuard{
						name:   name,
						guards: append([]string(nil), guards...),
						line:   fset.Position(call.Pos()).Line,
					})
				}
			}
			if block, ok := child.(*ast.BlockStmt); ok {
				// 函数字面量体：按当前守卫继续遍历，避免与 visitBlock 重复处理。
				visitBlock(block, guards)
				return false
			}
			return true
		})
	}

	visitStmt = func(stmt ast.Stmt, guards []string) {
		if stmt == nil {
			return
		}
		switch typed := stmt.(type) {
		case *ast.IfStmt:
			// Init 子句（`if _, err := svc.EnsureX(); err != nil`）里的调用必须单独遍历：
			// 装配点的播种调用正是这种形态。
			visitStmt(typed.Init, guards)
			visitExpr(typed.Cond, guards)
			inner := guards
			if key, negated, ok := moduleEnabledKey(typed.Cond); ok && !negated {
				inner = append(append([]string(nil), guards...), key)
			}
			visitBlock(typed.Body, inner)
			visitStmt(typed.Else, guards)
		case *ast.BlockStmt:
			visitBlock(typed, guards)
		default:
			visitExpr(stmt, guards)
		}
	}

	visitBlock = func(block *ast.BlockStmt, guards []string) {
		if block == nil {
			return
		}
		current := append([]string(nil), guards...)
		for _, stmt := range block.List {
			if key, ok := moduleEarlyReturnGuard(stmt); ok {
				current = append(current, key)
				continue
			}
			visitStmt(stmt, current)
		}
	}

	visitBlock(body, nil)
	return out
}

// moduleCallName 取调用的函数名（标识符或选择器名）。
func moduleCallName(call *ast.CallExpr) (string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name, true
	case *ast.SelectorExpr:
		return fun.Sel.Name, true
	}
	return "", false
}

// moduleEnabledKey 识别条件里的 ModuleEnabled("key") / app.ModuleEnabled("key")，
// 返回 key 与是否为否定形式。
func moduleEnabledKey(expr ast.Expr) (key string, negated bool, ok bool) {
	for {
		switch typed := expr.(type) {
		case *ast.ParenExpr:
			expr = typed.X
			continue
		case *ast.UnaryExpr:
			if typed.Op != token.NOT {
				return "", false, false
			}
			negated = !negated
			expr = typed.X
			continue
		}
		break
	}
	call, isCall := expr.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 {
		return "", false, false
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if fun.Name != "ModuleEnabled" {
			return "", false, false
		}
	case *ast.SelectorExpr:
		if fun.Sel.Name != "ModuleEnabled" {
			return "", false, false
		}
	default:
		return "", false, false
	}
	lit, isLit := call.Args[0].(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return "", false, false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false, false
	}
	return value, negated, true
}

// moduleEarlyReturnGuard 识别 `if !ModuleEnabled("key") { return }` 早退守卫，返回 key。
func moduleEarlyReturnGuard(stmt ast.Stmt) (string, bool) {
	ifStmt, ok := stmt.(*ast.IfStmt)
	if !ok || ifStmt.Else != nil || ifStmt.Init != nil || ifStmt.Body == nil {
		return "", false
	}
	key, negated, ok := moduleEnabledKey(ifStmt.Cond)
	if !ok || !negated {
		return "", false
	}
	if len(ifStmt.Body.List) != 1 {
		return "", false
	}
	ret, ok := ifStmt.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 0 {
		return "", false
	}
	return key, true
}

// assertModuleGuards 断言每条规则里的每个调用都出现在目标函数中，且处于 ModuleEnabled(key) 守卫内。
func assertModuleGuards(t *testing.T, rules []moduleGuardRule) {
	t.Helper()
	for _, rule := range rules {
		fn := loadModuleFunc(t, rule.file, rule.function)
		records := moduleCallGuards(fn.fset, fn.decl.Body)
		for _, call := range rule.calls {
			found := false
			for _, record := range records {
				if record.name != call {
					continue
				}
				found = true
				if !moduleHasGuard(record.guards, rule.key) {
					t.Errorf("%s:%d %s 中的 %s 未受 ModuleEnabled(%q) 守卫（实际守卫：%v）",
						rule.file, record.line, rule.function, call, rule.key, record.guards)
				}
			}
			if !found {
				t.Errorf("%s 的 %s 中找不到 %s 调用（装配点被删或改名）", rule.file, rule.function, call)
			}
		}
	}
}

func moduleHasGuard(guards []string, key string) bool {
	for _, guard := range guards {
		if guard == key {
			return true
		}
	}
	return false
}

// 反向钩子装配与档位联动（REQ-11）：档位关闭的域，defaultHooks 不注册其钩子实现，
// Registry 字段保持 nil——钩子体不执行，站点流量的常驻清理循环不启动。
// 反例：若装配改回无条件注册，本用例会在关闭态下读到非 nil 字段而失败。
func TestModuleAssemblyHooksFollowModuleFlags(t *testing.T) {
	original := EnabledModules
	setAll := func(enabled bool) {
		next := make(map[string]bool, len(moduleContractKeys))
		for _, key := range moduleContractKeys {
			next[key] = enabled
		}
		EnabledModules = next
	}
	setAll(false)
	defer func() { EnabledModules = original }()

	svc := &Service{}
	registry := svc.defaultHooks()
	if registry.AfterTask != nil || registry.Portrait != nil || registry.Workbench != nil || registry.Team != nil || registry.SiteTraffic != nil {
		t.Fatalf("全部域关闭时钩子必须保持 nil（关闭态走 Noop），got %+v", *registry)
	}

	setAll(true)
	registry = svc.defaultHooks()
	if registry.AfterTask == nil || registry.Portrait == nil || registry.Workbench == nil || registry.Team == nil || registry.SiteTraffic == nil {
		t.Fatalf("全部域开启时钩子必须全部注册，got %+v", *registry)
	}
}
