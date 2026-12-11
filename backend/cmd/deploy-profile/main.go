// Command deploy-profile 把部署档位生成为编译期常量表，运行时不读文件。
//
// 用法：
//
//	go run ./cmd/deploy-profile -profile personal
//	go run ./cmd/deploy-profile -profile full
//	go run ./cmd/deploy-profile -profile full -check
//
// 读两处：
//   - deploy/plugins/<id>/manifest.json —— **插件清单是唯一事实源**：有哪些插件、它们怎么依赖；
//   - deploy/profiles/<profile>.json —— 这次部署启用哪些插件（只声明选择，不声明事实）。
//
// 写两个产物：
//   - backend/internal/app/modules_generated.go（后端模块开关表）
//   - web/src/lib/deploy-modules.generated.ts（前端 define 常量）
//
// 模块 key 集合来自清单，不再硬编码在代码里；档位里的启用集合会按清单的 dependencies
// 取传递闭包（≈ mvn pom：配置了才有，依赖自动带上；依赖缺失即构建失败）。
//
// 依赖边有两个来源，取并集去重：
//   - 清单里手写的 dependencies；
//   - 由能力声明推导的边：插件 requires.capabilities 里的能力，其提供方插件自动成为依赖
//     （能力 → 提供方是清单里 contributes.capabilities 声明出来的，不是手写的插件↔插件边）。
//
// 能力没有提供方 = 构建失败（缺依赖不能构建），报出缺哪个能力、哪个插件需要它。
//
// -check 只校验不写盘：按档案在内存里生成，与磁盘上的两个产物逐字节比对，
// 不一致时打印差异的模块 key 与文件名并以退出码 1 结束。
//
// 同一档位重跑产物逐字节一致：键序固定（按 id 排序），内容不含时间戳或版本号。
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	agentruntime "yingce/backend/internal/agent/runtime"
)

// pluginManifest 是 deploy/plugins/<id>/manifest.json 的形态。
// 只取生成器需要的字段：其余字段（sourcePaths / exclusions / domains）由判据脚本与
// 域架构门禁消费，同一份清单，多方读同一个事实。
type pluginManifest struct {
	APIVersion   string              `json:"apiVersion"`
	ID           string              `json:"id"`
	Kind         string              `json:"kind"`
	Name         string              `json:"name"`
	Dependencies []json.RawMessage   `json:"dependencies"`
	Contributes  manifestContributes `json:"contributes"`
	Requires     manifestRequires    `json:"requires"`
}

// manifestContributes 是 contributes 段里生成器要用到的部分。
type manifestContributes struct {
	Capabilities []pluginCapability `json:"capabilities"`
}

// manifestRequires 是清单里「我需要什么能力」：只有能力 id，提供方由能力声明推出。
type manifestRequires struct {
	Capabilities []string `json:"capabilities"`
}

// pluginCapability 是一条能力声明：id 是稳定标识；feature 绑回既有运行期开关 key，
// 为空表示装配型能力（没有运行期开关，只随档位装载）。
type pluginCapability struct {
	ID      string `json:"id"`
	Feature string `json:"feature"`
}

// pluginDependency 是一条依赖声明。清单里两种写法都接受：
//   - "workbench"（简写：必需依赖）
//   - {"id": "workbench", "optional": true}（可选依赖：装了就带上，没装不阻断）
type pluginDependency struct {
	ID       string `json:"id"`
	Optional bool   `json:"optional"`
}

// registry 是插件清单的全量视图：插件 id 集合 + 档位模块 key 集合 + 依赖边 + 能力声明。
type registry struct {
	// keys 是**档位模块 key**（kind: feature 的清单）：档位档案与模块表只用它。
	keys []string
	// pluginKeys 是**全部插件 id**（含 kind: core-plugin）：插件树用它。
	pluginKeys []string
	manifest   map[string]pluginManifest
	deps       map[string][]pluginDependency
	capability map[string][]pluginCapability // 插件 id → 它提供的能力
	requires   map[string][]string           // 插件 id → 它需要的能力 id
	provider   map[string]string             // 能力 id → 提供方插件 id
}

// profileFile 是 deploy/profiles/<profile>.json 的形态。
type profileFile struct {
	Profile string          `json:"profile"`
	Modules map[string]bool `json:"modules"`
}

func main() {
	profile := flag.String("profile", "", "部署档位名，对应 deploy/profiles/<profile>.json")
	check := flag.Bool("check", false, "只校验磁盘上的两个产物是否与档位档案逐字节一致，不写盘")
	flag.Parse()

	if err := run(*profile, *check); err != nil {
		fmt.Fprintln(os.Stderr, "deploy-profile:", err)
		os.Exit(1)
	}
}

// generatedArtifact 是一件生成物：相对仓库根的路径 + 按档案应生成的内容。
type generatedArtifact struct {
	rel     string
	content []byte
}

func run(profile string, check bool) error {
	root, err := resolveRepoRoot()
	if err != nil {
		return err
	}
	name := strings.TrimSpace(profile)
	if name == "" {
		return fmt.Errorf("缺少 -profile；可用档位：%s", strings.Join(availableProfiles(root), "、"))
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("档位名非法：%q（只能是 deploy/profiles 下的文件名，不含路径分隔符）", profile)
	}

	reg, err := loadRegistry(root)
	if err != nil {
		return err
	}

	pf, err := loadProfile(root, name)
	if err != nil {
		return err
	}
	if err := validateModules(pf.Modules, reg.keys); err != nil {
		return fmt.Errorf("%s：%w", filepath.Join("deploy", "profiles", name+".json"), err)
	}

	// 启用集合取依赖闭包：档位声明的是「这次要什么」，闭包把它依赖的一并带上。
	enabled, err := resolveClosure(reg, pf.Modules)
	if err != nil {
		return err
	}
	resolved := profileFile{Profile: pf.Profile, Modules: enabled}

	goBytes, err := goSource(resolved, reg.keys)
	if err != nil {
		return err
	}
	tsBytes := tsSource(resolved, reg)
	artifacts := []generatedArtifact{
		{rel: filepath.Join("backend", "internal", "app", "modules_generated.go"), content: goBytes},
		{rel: filepath.Join("web", "src", "lib", "deploy-modules.generated.ts"), content: tsBytes},
	}

	if check {
		return checkGenerated(root, resolved, reg.keys, artifacts)
	}

	for _, artifact := range artifacts {
		if err := writeGenerated(root, artifact.rel, artifact.content); err != nil {
			return err
		}
	}

	fmt.Printf("档位 %s：\n", pf.Profile)
	for _, key := range reg.keys {
		state := "关"
		if enabled[key] {
			state = "开"
		}
		origin := ""
		if !pf.Modules[key] && enabled[key] {
			origin = "（由依赖带入）"
		}
		fmt.Printf("  %-12s %s%s\n", key, state, origin)
	}
	return nil
}

// resolveRepoRoot 定位仓库根：从当前工作目录向上找「含 backend/go.mod 的目录」。
// go run 时 cwd 是 backend/，其父目录即仓库根；cwd 不可用时退回生成器源码所在目录。
// 不硬编码绝对路径，换机器或换检出位置都能用。
func resolveRepoRoot() (string, error) {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		starts = append(starts, filepath.Dir(file))
	}
	for _, start := range starts {
		if root, ok := findRepoRoot(start); ok {
			return root, nil
		}
	}
	return "", fmt.Errorf("未找到仓库根：需要包含 backend/go.mod 的目录（已从 %s 向上查找）", strings.Join(starts, "、"))
}

func findRepoRoot(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, "backend", "go.mod")); err == nil && !info.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// availableProfiles 列出 deploy/profiles 下可用档位名，排序后用于错误提示。
func availableProfiles(root string) []string {
	entries, err := os.ReadDir(filepath.Join(root, "deploy", "profiles"))
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		names = append(names, strings.TrimSuffix(entry.Name(), ".json"))
	}
	sort.Strings(names)
	return names
}

// loadRegistry 读 deploy/plugins/<id>/manifest.json，返回插件清单的全量视图。
// 清单是模块 key 的唯一来源：代码里不再硬编码任何 key 列表。
func loadRegistry(root string) (registry, error) {
	dir := filepath.Join(root, "deploy", "plugins")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return registry{}, fmt.Errorf("读取插件清单目录失败：%w", err)
	}
	reg := registry{
		manifest:   map[string]pluginManifest{},
		deps:       map[string][]pluginDependency{},
		capability: map[string][]pluginCapability{},
		requires:   map[string][]string{},
		provider:   map[string]string{},
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		rel := filepath.Join("deploy", "plugins", entry.Name(), "manifest.json")
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return registry{}, fmt.Errorf("读取 %s 失败：%w", rel, err)
		}
		var manifest pluginManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return registry{}, fmt.Errorf("解析 %s 失败：%w", rel, err)
		}
		if manifest.ID == "" {
			return registry{}, fmt.Errorf("%s 缺少 id 字段", rel)
		}
		if manifest.ID != entry.Name() {
			return registry{}, fmt.Errorf("%s 的 id 是 %q，与目录名 %q 不一致", rel, manifest.ID, entry.Name())
		}
		if !strings.HasPrefix(manifest.APIVersion, "yingce.plugin/") {
			return registry{}, fmt.Errorf("%s 的 apiVersion 是 %q，应为 yingce.plugin/vN", rel, manifest.APIVersion)
		}
		if manifest.Kind != "feature" && manifest.Kind != "core-plugin" {
			return registry{}, fmt.Errorf("%s 的 kind 是 %q，只允许 feature 或 core-plugin", rel, manifest.Kind)
		}
		deps, err := parseDependencies(manifest.Dependencies)
		if err != nil {
			return registry{}, fmt.Errorf("%s：%w", rel, err)
		}
		capabilities, err := parseCapabilities(rel, manifest.Contributes.Capabilities)
		if err != nil {
			return registry{}, err
		}
		requires, err := parseRequires(rel, manifest.Requires.Capabilities)
		if err != nil {
			return registry{}, err
		}
		if _, dup := reg.manifest[manifest.ID]; dup {
			return registry{}, fmt.Errorf("插件 id %q 重复", manifest.ID)
		}
		for _, capability := range capabilities {
			if owner, exists := reg.provider[capability.ID]; exists {
				return registry{}, fmt.Errorf("%s 的能力 %q 已有提供方 %q，不能再由 %q 提供（能力 id 必须全局唯一）", rel, capability.ID, owner, manifest.ID)
			}
			reg.provider[capability.ID] = manifest.ID
		}
		reg.manifest[manifest.ID] = manifest
		reg.deps[manifest.ID] = deps
		reg.capability[manifest.ID] = capabilities
		reg.requires[manifest.ID] = requires
		reg.pluginKeys = append(reg.pluginKeys, manifest.ID)
	}
	if err := reg.deriveDependencies(); err != nil {
		return registry{}, err
	}
	if len(reg.pluginKeys) == 0 {
		return registry{}, fmt.Errorf("插件清单目录 %s 下没有任何插件", filepath.ToSlash(filepath.Join("deploy", "plugins")))
	}
	// 档位模块位只给 kind: feature 的清单。核心插件（kind: core-plugin）随部署常驻：
	// 它没有「关档即不装配」这层语义（关掉 Agent 执行体等于关掉 Agent 能力，
	// 而 Agent 是任何档位都要的），它的可切换性在运行期。
	// 所以它不占档位模块位：档位档案、模块表与模块计数都只认 feature 类清单。
	for _, key := range reg.pluginKeys {
		if reg.manifest[key].Kind == "feature" {
			reg.keys = append(reg.keys, key)
		}
	}
	if len(reg.keys) == 0 {
		return registry{}, fmt.Errorf("插件清单目录 %s 下没有任何业务插件（kind: feature）", filepath.ToSlash(filepath.Join("deploy", "plugins")))
	}
	sort.Strings(reg.pluginKeys)
	sort.Strings(reg.keys)
	return reg, nil
}

// parseDependencies 解析清单里的依赖声明：简写字符串或 {id, optional} 对象都接受。
func parseDependencies(raw []json.RawMessage) ([]pluginDependency, error) {
	deps := make([]pluginDependency, 0, len(raw))
	for _, item := range raw {
		var asString string
		if err := json.Unmarshal(item, &asString); err == nil {
			deps = append(deps, pluginDependency{ID: asString})
			continue
		}
		var asObject pluginDependency
		if err := json.Unmarshal(item, &asObject); err != nil {
			return nil, fmt.Errorf("依赖声明格式不认识：%s（应为 \"<插件 id>\" 或 {\"id\":\"<插件 id>\",\"optional\":true}）", string(item))
		}
		if asObject.ID == "" {
			return nil, fmt.Errorf("依赖声明缺少 id：%s", string(item))
		}
		deps = append(deps, asObject)
	}
	return deps, nil
}

// parseCapabilities 解析清单里的能力声明（contributes.capabilities）。
// 每条能力必须有能力 id；feature 为空 = 装配型能力（没有运行期开关，只随档位装载）。
func parseCapabilities(rel string, raw []pluginCapability) ([]pluginCapability, error) {
	capabilities := make([]pluginCapability, 0, len(raw))
	seen := map[string]bool{}
	for index, capability := range raw {
		id := strings.TrimSpace(capability.ID)
		if id == "" {
			return nil, fmt.Errorf("%s 的第 %d 条能力缺少 id", rel, index+1)
		}
		if seen[id] {
			return nil, fmt.Errorf("%s 的能力 id %q 重复", rel, id)
		}
		seen[id] = true
		capabilities = append(capabilities, pluginCapability{ID: id, Feature: strings.TrimSpace(capability.Feature)})
	}
	return capabilities, nil
}

// parseRequires 解析清单里的能力需求（requires.capabilities）：只有能力 id。
func parseRequires(rel string, raw []string) ([]string, error) {
	requires := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for index, capabilityID := range raw {
		id := strings.TrimSpace(capabilityID)
		if id == "" {
			return nil, fmt.Errorf("%s 的 requires.capabilities 第 %d 条不是能力 id", rel, index+1)
		}
		if seen[id] {
			return nil, fmt.Errorf("%s 的能力需求 %q 重复", rel, id)
		}
		seen[id] = true
		requires = append(requires, id)
	}
	return requires, nil
}

// deriveDependencies 把「能力需求」推成插件间依赖边，并与清单里手写的 dependencies 取并集去重。
// 能力没有提供方 = 构建失败：报出缺哪个能力、哪个插件需要它（缺依赖不能等到线上才发现）。
func (reg *registry) deriveDependencies() error {
	derived := map[string][]pluginDependency{}
	for _, key := range reg.pluginKeys {
		for _, capabilityID := range reg.requires[key] {
			owner, exists := reg.provider[capabilityID]
			if !exists {
				return fmt.Errorf("插件 %q 需要的能力 %q 没有任何插件提供（核心能力不进 requires.capabilities）", key, capabilityID)
			}
			if owner == key {
				continue // 自依赖不是依赖边
			}
			derived[key] = append(derived[key], pluginDependency{ID: owner})
		}
	}
	for _, key := range reg.pluginKeys {
		reg.deps[key] = mergeDependencies(reg.deps[key], derived[key])
	}
	return nil
}

// mergeDependencies 合并两组依赖：按 id 去重，必需依赖优先（可选依赖遇到同名必需依赖时升级为必需）。
func mergeDependencies(base []pluginDependency, derived []pluginDependency) []pluginDependency {
	merged := make([]pluginDependency, 0, len(base)+len(derived))
	index := map[string]int{}
	for _, dep := range append(append([]pluginDependency{}, base...), derived...) {
		if at, exists := index[dep.ID]; exists {
			if !dep.Optional {
				merged[at].Optional = false
			}
			continue
		}
		index[dep.ID] = len(merged)
		merged = append(merged, dep)
	}
	return merged
}

// resolveClosure 按清单的 dependencies 取传递闭包：
//   - 档位里显式启用的插件是根；
//   - 根的必需依赖自动带上（≈ mvn pom 的传递依赖）；
//   - 依赖指向不存在的插件 = 构建失败（缺依赖不能构建），可选依赖不存在时跳过；
//   - 依赖环按已访问集合收敛，不无限展开。
func resolveClosure(reg registry, enabled map[string]bool) (map[string]bool, error) {
	resolved := map[string]bool{}
	visiting := map[string]bool{}

	var visit func(id string, required bool, from string) error
	visit = func(id string, required bool, from string) error {
		if _, ok := reg.manifest[id]; !ok {
			if required {
				return fmt.Errorf("依赖的插件 %q 不存在（来自 %s）", id, from)
			}
			return nil
		}
		if resolved[id] || visiting[id] {
			return nil
		}
		visiting[id] = true
		for _, dep := range reg.deps[id] {
			if err := visit(dep.ID, !dep.Optional, id); err != nil {
				return err
			}
		}
		visiting[id] = false
		resolved[id] = true
		return nil
	}

	for _, key := range reg.keys {
		if !enabled[key] {
			continue
		}
		if err := visit(key, true, "档位配置"); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

func loadProfile(root, name string) (profileFile, error) {
	path := filepath.Join(root, "deploy", "profiles", name+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			available := availableProfiles(root)
			if len(available) == 0 {
				return profileFile{}, fmt.Errorf("未找到档位文件 %s，且 deploy/profiles 下没有可用档位", relPath(root, path))
			}
			return profileFile{}, fmt.Errorf("未知档位 %q：%s 不存在；可用档位：%s", name, relPath(root, path), strings.Join(available, "、"))
		}
		return profileFile{}, fmt.Errorf("读取 %s 失败：%w", relPath(root, path), err)
	}

	var pf profileFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return profileFile{}, fmt.Errorf("解析 %s 失败：%w", relPath(root, path), err)
	}
	if pf.Profile != name {
		return profileFile{}, fmt.Errorf("%s 的 profile 字段是 %q，应与档位名 %q 一致", relPath(root, path), pf.Profile, name)
	}
	return pf, nil
}

// validateModules 要求恰好登记清单里的每个插件 key：多写或漏写都会让
// ModuleEnabled 的「未知 key 返回 false」静默关掉一个域，必须在生成期拦住。
// key 集合来自插件清单，不来自代码里的硬编码列表。
func validateModules(modules map[string]bool, keys []string) error {
	known := make(map[string]bool, len(keys))
	for _, key := range keys {
		known[key] = true
	}
	var unknown, missing []string
	for key := range modules {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	for _, key := range keys {
		if _, ok := modules[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(unknown) == 0 && len(missing) == 0 {
		return nil
	}
	sort.Strings(unknown)
	sort.Strings(missing)
	var parts []string
	if len(unknown) > 0 {
		parts = append(parts, "未知模块 key："+strings.Join(unknown, "、"))
	}
	if len(missing) > 0 {
		parts = append(parts, "缺少模块 key："+strings.Join(missing, "、"))
	}
	return fmt.Errorf("%s（必须恰好登记清单里的这 %d 个插件 key）", strings.Join(parts, "；"), len(keys))
}

func goSource(pf profileFile, keys []string) ([]byte, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by cmd/deploy-profile; DO NOT EDIT.\n")
	fmt.Fprintf(&buf, "// 部署档位：%s\n", pf.Profile)
	buf.WriteString("package app\n\n")
	buf.WriteString("// EnabledModules 是编译期模块开关表：装配点按 key 判断是否装配对应域。\n")
	buf.WriteString("// 运行时不读文件——档位在构建期定格（D-10：部署期 profile 决定「有什么」）。\n")
	buf.WriteString("// key 集合来自 deploy/plugins/*/manifest.json（插件清单是唯一事实源）。\n")
	buf.WriteString("var EnabledModules = map[string]bool{\n")
	for _, key := range keys {
		fmt.Fprintf(&buf, "\t%q: %t,\n", key, pf.Modules[key])
	}
	buf.WriteString("}\n\n")
	buf.WriteString("// ModuleEnabled 供装配点与测试查询；未知 key 返回 false（保守：未登记的域不装配）。\n")
	buf.WriteString("func ModuleEnabled(key string) bool {\n")
	buf.WriteString("\treturn EnabledModules[key]\n")
	buf.WriteString("}\n")

	src, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("格式化生成的 Go 常量表失败：%w", err)
	}
	return src, nil
}

func tsSource(pf profileFile, reg registry) []byte {
	var buf bytes.Buffer
	buf.WriteString("// Code generated by cmd/deploy-profile; DO NOT EDIT.\n")
	fmt.Fprintf(&buf, "// 部署档位：%s\n", pf.Profile)
	fmt.Fprintf(&buf, "export const DEPLOY_PROFILE = %q;\n", pf.Profile)
	buf.WriteString("export const DEPLOY_MODULES = {\n")
	for _, key := range reg.keys {
		fmt.Fprintf(&buf, "    %s: %t,\n", key, pf.Modules[key])
	}
	buf.WriteString("} as const;\n")
	// 插件树：节点是插件，能力是节点内的条目，依赖边是节点之间的关系。
	// 边由能力声明推导（requires.capabilities → 能力提供方），不是手写的插件↔插件边。
	// 「本档位是否装载」读上面的 DEPLOY_MODULES（键 = 插件 id），本常量只描述结构；
	// 核心插件（kind: core-plugin）随部署常驻，不在 DEPLOY_MODULES 里（它不占档位模块位）。
	// 候选执行体与默认执行体来自运行期注册表（单一来源）：改了注册表忘了重新生成，
	// 构建期的逐字对账就会红。
	// 排版按 prettier 的展开规则写死：对象与数组都换行展开，前端格式化检查不改它。
	buf.WriteString("export const DEPLOY_PLUGIN_TREE = {\n")
	fmt.Fprintf(&buf, "    defaultExecutionBody: %q,\n", agentruntime.DefaultRuntime())
	buf.WriteString("    executionBodies: [\n")
	for _, descriptor := range agentruntime.ListRuntimeDescriptors() {
		fmt.Fprintf(&buf, "        { key: %q, displayName: %q, type: %q, integration: %q },\n", descriptor.Key, descriptor.DisplayName, descriptor.Type, descriptor.Integration)
	}
	buf.WriteString("    ],\n")
	buf.WriteString("    nodes: [\n")
	for _, key := range reg.pluginKeys {
		plugin := reg.manifest[key]
		name := plugin.Name
		if name == "" {
			name = plugin.ID
		}
		fmt.Fprintf(&buf, "        {\n")
		fmt.Fprintf(&buf, "            id: %q,\n", plugin.ID)
		fmt.Fprintf(&buf, "            kind: %q,\n", plugin.Kind)
		fmt.Fprintf(&buf, "            name: %q,\n", name)
		fmt.Fprintf(&buf, "            capabilities: %s,\n", tsCapabilityList(reg.capability[key]))
		fmt.Fprintf(&buf, "            dependencies: %s,\n", tsDependencyList(sortedDependencies(reg.deps[key])))
		buf.WriteString("        },\n")
	}
	buf.WriteString("    ],\n")
	buf.WriteString("} as const;\n")
	// 能力 → 插件的归属映射（同一份声明派生出来的，不另手写第二份）。
	buf.WriteString("\n")
	buf.WriteString("/** 能力（运行期开关）→ 拥有它的插件 id。由清单的 contributes.capabilities 派生。 */\n")
	fmt.Fprintf(&buf, "export const DEPLOY_CAPABILITY_OWNERS = %s as const;\n", tsCapabilityOwnerMap(reg))
	return buf.Bytes()
}

// tsCapabilityOwnerMap 渲染「能力（运行期开关）→ 拥有它的插件」映射。
//
// 为什么要有它：「这个能力属于哪个插件」这件事只在清单里声明一次
// （contributes.capabilities[].feature），前端不许再手写第二份
// （D-03：插件清单是唯一事实源）。功能开放页原先给每行手写 module 字段，
// 与清单各存一份，改一处忘另一处就会漂 ⇒ 由这里导出，前端直接读。
//
// 只收开关型能力（带 feature 的）；装配型能力没有运行期开关，不进映射。
func tsCapabilityOwnerMap(reg registry) string {
	owners := map[string]string{}
	for _, key := range reg.pluginKeys {
		for _, capability := range reg.capability[key] {
			if capability.Feature == "" {
				continue
			}
			owners[capability.Feature] = key
		}
	}
	if len(owners) == 0 {
		return "{}"
	}
	features := make([]string, 0, len(owners))
	for feature := range owners {
		features = append(features, feature)
	}
	sort.Strings(features)
	items := make([]string, 0, len(features))
	for _, feature := range features {
		items = append(items, fmt.Sprintf("    %s: %q,", feature, owners[feature]))
	}
	return "{\n" + strings.Join(items, "\n") + "\n}"
}

// tsCapability 渲染一条能力：开关型带 feature（绑回既有运行期开关），装配型不带。
func tsCapability(capability pluginCapability) string {
	if capability.Feature == "" {
		return fmt.Sprintf("{ id: %q }", capability.ID)
	}
	return fmt.Sprintf("{ id: %q, feature: %q }", capability.ID, capability.Feature)
}

// tsCapabilityList 渲染能力清单。排版照 prettier 的规则：空数组一行、一个元素一行、
// 两个及以上元素换行展开——这样前端格式化检查不会改写生成物。
func tsCapabilityList(capabilities []pluginCapability) string {
	if len(capabilities) == 0 {
		return "[]"
	}
	if len(capabilities) == 1 {
		return fmt.Sprintf("[%s]", tsCapability(capabilities[0]))
	}
	items := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		items = append(items, fmt.Sprintf("                %s,", tsCapability(capability)))
	}
	return "[\n" + strings.Join(items, "\n") + "\n            ]"
}

// tsDependencyList 渲染依赖边清单，排版规则同 tsCapabilityList。
func tsDependencyList(dependencies []pluginDependency) string {
	if len(dependencies) == 0 {
		return "[]"
	}
	if len(dependencies) == 1 {
		return fmt.Sprintf("[%q]", dependencies[0].ID)
	}
	items := make([]string, 0, len(dependencies))
	for _, dependency := range dependencies {
		items = append(items, fmt.Sprintf("                %q,", dependency.ID))
	}
	return "[\n" + strings.Join(items, "\n") + "\n            ]"
}

// sortedDependencies 按依赖 id 排序：同一份清单每次生成的产物必须逐字节一致。
func sortedDependencies(deps []pluginDependency) []pluginDependency {
	sorted := append([]pluginDependency{}, deps...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	return sorted
}

// writeGenerated 只在内容变化时落盘：同档位重跑不改写文件，便于用「未变化」自证幂等。
// 目标目录不存在即失败，不静默创建——仓库根定位错了要立刻报错。
func writeGenerated(root, rel string, content []byte) error {
	path := filepath.Join(root, rel)
	dir := filepath.Dir(path)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("目标目录不存在：%s（仓库根定位或目录结构不符）", relPath(root, dir))
	}
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		fmt.Printf("未变化：%s\n", relPath(root, path))
		return nil
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败：%w", relPath(root, path), err)
	}
	fmt.Printf("已写入：%s\n", relPath(root, path))
	return nil
}

func relPath(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

// moduleFlagPattern 抓产物里的模块开关项：Go 侧是 "drama": true，TS 侧是 drama: true。
// 两种产物共用一条正则——诊断差异时只需要「key → 取值」，不需要重写产物格式。
var moduleFlagPattern = regexp.MustCompile(`"?([A-Za-z_][A-Za-z0-9_]*)"?\s*:\s*(true|false)`)

// checkGenerated 按档案在内存里生成两个产物，与磁盘上的文件逐字节比对：
// 一致返回 nil，不一致打印差异的模块 key 与文件名并返回错误（调用方以退出码 1 结束）。
// 它不写盘——门禁跑完不能改工作区。
func checkGenerated(root string, pf profileFile, keys []string, artifacts []generatedArtifact) error {
	fmt.Printf("[check] 档位 %s\n", pf.Profile)
	var mismatches []string
	for _, artifact := range artifacts {
		path := filepath.Join(root, artifact.rel)
		rel := relPath(root, path)
		disk, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("[check] %s 不一致：读取失败：%v\n", rel, err)
			mismatches = append(mismatches, fmt.Sprintf("%s（读取失败：%v）", rel, err))
			continue
		}
		if bytes.Equal(disk, artifact.content) {
			fmt.Printf("[check] %s 一致\n", rel)
			continue
		}
		diff := differingModuleKeys(disk, pf, keys)
		if len(diff) > 0 {
			fmt.Printf("[check] %s 不一致：模块 key 不同：%s\n", rel, strings.Join(diff, "、"))
			mismatches = append(mismatches, fmt.Sprintf("%s（模块 key 不同：%s）", rel, strings.Join(diff, "、")))
			continue
		}
		fmt.Printf("[check] %s 不一致：内容与档案不同（模块 key 取值一致）\n", rel)
		mismatches = append(mismatches, fmt.Sprintf("%s（内容与档案不同）", rel))
	}
	for _, key := range keys {
		fmt.Printf("[check] module %s=%t\n", key, pf.Modules[key])
	}
	if len(mismatches) > 0 {
		return fmt.Errorf("档位 %s 与磁盘产物不一致：%s", pf.Profile, strings.Join(mismatches, "；"))
	}
	return nil
}

// differingModuleKeys 比对磁盘产物与档案的模块取值，返回取值不同的 key（产物中缺失也算）。
func differingModuleKeys(disk []byte, pf profileFile, keys []string) []string {
	flags := parseModuleFlags(disk)
	var diff []string
	for _, key := range keys {
		got, ok := flags[key]
		if !ok {
			diff = append(diff, fmt.Sprintf("%s（产物中缺失）", key))
			continue
		}
		if got != pf.Modules[key] {
			diff = append(diff, fmt.Sprintf("%s（产物 %t，档案 %t）", key, got, pf.Modules[key]))
		}
	}
	return diff
}

// parseModuleFlags 从产物内容里取出 key → 取值映射。
func parseModuleFlags(content []byte) map[string]bool {
	flags := map[string]bool{}
	for _, match := range moduleFlagPattern.FindAllStringSubmatch(string(content), -1) {
		flags[match[1]] = match[2] == "true"
	}
	return flags
}
