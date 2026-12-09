// Command deploy-profile 把部署档位生成为编译期常量表，运行时不读文件。
//
// 用法：
//
//	go run ./cmd/deploy-profile -profile personal
//	go run ./cmd/deploy-profile -profile full
//	go run ./cmd/deploy-profile -profile full -check
//
// 读 deploy/profiles/<profile>.json，写两个产物：
//   - backend/internal/app/modules_generated.go（后端模块开关表）
//   - web/src/lib/deploy-modules.generated.ts（前端 define 常量）
//
// -check 只校验不写盘：按档案在内存里生成，与磁盘上的两个产物逐字节比对，
// 不一致时打印差异的模块 key 与文件名并以退出码 1 结束。
//
// 同一档位重跑产物逐字节一致：键序固定，内容不含时间戳或版本号。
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
)

// moduleKeys 是全仓统一的模块 key，顺序即产物中的输出顺序。
// 固定顺序（而非 map 遍历）保证同档位重跑逐字节一致。
var moduleKeys = []string{
	"drama",
	"ecommerce",
	"teams",
	"workbench",
	"traffic",
	"ark",
	"poselib",
	"inspiration",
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

	pf, err := loadProfile(root, name)
	if err != nil {
		return err
	}

	goBytes, err := goSource(pf)
	if err != nil {
		return err
	}
	tsBytes := tsSource(pf)
	artifacts := []generatedArtifact{
		{rel: filepath.Join("backend", "internal", "app", "modules_generated.go"), content: goBytes},
		{rel: filepath.Join("web", "src", "lib", "deploy-modules.generated.ts"), content: tsBytes},
	}

	if check {
		return checkGenerated(root, pf, artifacts)
	}

	for _, artifact := range artifacts {
		if err := writeGenerated(root, artifact.rel, artifact.content); err != nil {
			return err
		}
	}

	fmt.Printf("档位 %s：\n", pf.Profile)
	for _, key := range moduleKeys {
		fmt.Printf("  %-12s %t\n", key, pf.Modules[key])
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
	if err := validateModules(pf.Modules); err != nil {
		return profileFile{}, fmt.Errorf("%s：%w", relPath(root, path), err)
	}
	return pf, nil
}

// validateModules 要求恰好登记 moduleKeys 里的每个 key：多写或漏写都会让
// ModuleEnabled 的「未知 key 返回 false」静默关掉一个域，必须在生成期拦住。
func validateModules(modules map[string]bool) error {
	known := make(map[string]bool, len(moduleKeys))
	for _, key := range moduleKeys {
		known[key] = true
	}
	var unknown, missing []string
	for key := range modules {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	for _, key := range moduleKeys {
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
	return fmt.Errorf("%s（必须恰好登记这 %d 个模块 key）", strings.Join(parts, "；"), len(moduleKeys))
}

func goSource(pf profileFile) ([]byte, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by cmd/deploy-profile; DO NOT EDIT.\n")
	fmt.Fprintf(&buf, "// 部署档位：%s\n", pf.Profile)
	buf.WriteString("package app\n\n")
	buf.WriteString("// EnabledModules 是编译期模块开关表：装配点按 key 判断是否装配对应域。\n")
	buf.WriteString("// 运行时不读文件——档位在构建期定格（D-10：部署期 profile 决定「有什么」）。\n")
	buf.WriteString("var EnabledModules = map[string]bool{\n")
	for _, key := range moduleKeys {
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

func tsSource(pf profileFile) []byte {
	var buf bytes.Buffer
	buf.WriteString("// Code generated by cmd/deploy-profile; DO NOT EDIT.\n")
	fmt.Fprintf(&buf, "// 部署档位：%s\n", pf.Profile)
	fmt.Fprintf(&buf, "export const DEPLOY_PROFILE = %q;\n", pf.Profile)
	buf.WriteString("export const DEPLOY_MODULES = {\n")
	for _, key := range moduleKeys {
		fmt.Fprintf(&buf, "    %s: %t,\n", key, pf.Modules[key])
	}
	buf.WriteString("} as const;\n")
	return buf.Bytes()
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
func checkGenerated(root string, pf profileFile, artifacts []generatedArtifact) error {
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
		keys := differingModuleKeys(disk, pf)
		if len(keys) > 0 {
			fmt.Printf("[check] %s 不一致：模块 key 不同：%s\n", rel, strings.Join(keys, "、"))
			mismatches = append(mismatches, fmt.Sprintf("%s（模块 key 不同：%s）", rel, strings.Join(keys, "、")))
			continue
		}
		fmt.Printf("[check] %s 不一致：内容与档案不同（模块 key 取值一致）\n", rel)
		mismatches = append(mismatches, fmt.Sprintf("%s（内容与档案不同）", rel))
	}
	for _, key := range moduleKeys {
		fmt.Printf("[check] module %s=%t\n", key, pf.Modules[key])
	}
	if len(mismatches) > 0 {
		return fmt.Errorf("档位 %s 与磁盘产物不一致：%s", pf.Profile, strings.Join(mismatches, "；"))
	}
	return nil
}

// differingModuleKeys 比对磁盘产物与档案的模块取值，返回取值不同的 key（产物中缺失也算）。
func differingModuleKeys(disk []byte, pf profileFile) []string {
	flags := parseModuleFlags(disk)
	var diff []string
	for _, key := range moduleKeys {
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
