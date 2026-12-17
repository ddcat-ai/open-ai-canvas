package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	agentruntime "yingce/backend/internal/agent/runtime"
)

// writeManifest 在临时仓库根下写一份插件清单：读清单、算闭包、生成产物都只认目录里的事实。
func writeManifest(t *testing.T, root, id, content string) {
	t.Helper()
	dir := filepath.Join(root, "deploy", "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建插件目录失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(content), 0o644); err != nil {
		t.Fatalf("写插件清单失败：%v", err)
	}
}

// nodeBlock 从生成的插件树里取出某个节点的文本块（到该节点的收尾行为止）。
func nodeBlock(source, id string) string {
	start := strings.Index(source, `id: "`+id+`"`)
	if start < 0 {
		return ""
	}
	rest := source[start:]
	if end := strings.Index(rest, "\n        },"); end >= 0 {
		return rest[:end]
	}
	return rest
}

// TestPluginDependencyClosure：能力声明推出的依赖边进闭包，且出现在生成物里。
// 电商 Agent 需要「图片生成」能力 → 提供方创建台自动成为它的构建期依赖（清单里没有手写的插件依赖边）。
func TestPluginDependencyClosure(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "workbench", `{
  "apiVersion": "yingce.plugin/v3",
  "id": "workbench",
  "kind": "feature",
  "name": "创建台",
  "dependencies": [],
  "contributes": {
    "capabilities": [{ "id": "image-generation", "feature": "imageWorkbenchEnabled" }]
  }
}`)
	writeManifest(t, root, "ecommerce", `{
  "apiVersion": "yingce.plugin/v3",
  "id": "ecommerce",
  "kind": "feature",
  "name": "电商 Agent",
  "dependencies": [],
  "requires": {
    "capabilities": ["image-generation"]
  },
  "contributes": {
    "capabilities": [{ "id": "ecommerce-agent", "feature": "ecommerceEnabled" }]
  }
}`)

	reg, err := loadRegistry(root)
	if err != nil {
		t.Fatalf("读插件清单失败：%v", err)
	}
	enabled := map[string]bool{"ecommerce": true, "workbench": false}
	if err := validateModules(enabled, reg.keys); err != nil {
		t.Fatalf("档位档案校验失败：%v", err)
	}
	resolved, err := resolveClosure(reg, enabled)
	if err != nil {
		t.Fatalf("求依赖闭包失败：%v", err)
	}
	if !resolved["ecommerce"] {
		t.Fatalf("闭包里没有档位显式启用的电商：%v", resolved)
	}
	if !resolved["workbench"] {
		t.Fatalf("能力推导出的依赖边没进闭包（电商需要图片生成 → 创建台）：%v", resolved)
	}

	source := string(tsSource(profileFile{Profile: "test", Modules: resolved}, reg))
	node := nodeBlock(source, "ecommerce")
	if node == "" {
		t.Fatalf("生成物里没有电商节点：\n%s", source)
	}
	if !strings.Contains(node, `"workbench"`) {
		t.Fatalf("生成物里「电商 Agent 依赖 创建台」这条边查不到：\n%s", source)
	}
}

// TestPluginCapabilityMissingProvider：需要的能力没有提供方时构建失败，并指名缺哪个能力、哪个插件需要它。
func TestPluginCapabilityMissingProvider(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "ecommerce", `{
  "apiVersion": "yingce.plugin/v3",
  "id": "ecommerce",
  "kind": "feature",
  "name": "电商 Agent",
  "dependencies": [],
  "requires": {
    "capabilities": ["image-generation"]
  },
  "contributes": {
    "capabilities": [{ "id": "ecommerce-agent", "feature": "ecommerceEnabled" }]
  }
}`)

	_, err := loadRegistry(root)
	if err == nil {
		t.Fatal("能力没有提供方时构建必须失败（缺依赖不能等到线上才发现）")
	}
	message := err.Error()
	if !strings.Contains(message, "image-generation") {
		t.Fatalf("报错必须指名缺哪个能力：%v", err)
	}
	if !strings.Contains(message, "ecommerce") {
		t.Fatalf("报错必须指名哪个插件需要它：%v", err)
	}
}

// repoRoot 定位仓库根（测试的工作目录是包目录 backend/cmd/deploy-profile）。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("取工作目录失败：%v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "backend", "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("未找到仓库根：需要包含 backend/go.mod 的目录")
		}
		dir = parent
	}
}

// TestPluginModuleKeys：档位模块位只给业务插件（kind: feature）。
// 核心插件（kind: core-plugin）随部署常驻：不进档位档案、不进模块表、不占模块位。
func TestPluginModuleKeys(t *testing.T) {
	root := repoRoot(t)
	reg, err := loadRegistry(root)
	if err != nil {
		t.Fatalf("读插件清单失败：%v", err)
	}
	modules := map[string]bool{}
	for _, key := range reg.keys {
		modules[key] = true
		if kind := reg.manifest[key].Kind; kind != "feature" {
			t.Fatalf("档位模块 %s 的 kind 是 %s：档位模块位只给 feature 类清单", key, kind)
		}
	}
	for _, key := range reg.pluginKeys {
		kind := reg.manifest[key].Kind
		if kind == "feature" && !modules[key] {
			t.Fatalf("业务插件 %s 不在档位模块 key 集合里", key)
		}
		if kind == "core-plugin" && modules[key] {
			t.Fatalf("核心插件 %s 占了档位模块位：它随部署常驻", key)
		}
	}
	// 两份档位档案仍然恰好登记每个模块 key：核心插件不进档案（档案与模块集合不是两套清单）。
	for _, name := range []string{"full", "personal"} {
		pf, err := loadProfile(root, name)
		if err != nil {
			t.Fatalf("读档位档案 %s 失败：%v", name, err)
		}
		if err := validateModules(pf.Modules, reg.keys); err != nil {
			t.Fatalf("档位 %s：%v", name, err)
		}
		for _, key := range reg.pluginKeys {
			if reg.manifest[key].Kind != "core-plugin" {
				continue
			}
			if _, ok := pf.Modules[key]; ok {
				t.Fatalf("档位 %s 登记了核心插件 %s：核心插件不占档位模块位", name, key)
			}
		}
	}
}

// TestPluginTreeDefault：生成的树常量里的默认执行体 == 运行期默认值。
// 这条链是「运行期默认值 → 生成器 → 签入生成物」，任何一环断了都红。
func TestPluginTreeDefault(t *testing.T) {
	root := repoRoot(t)
	reg, err := loadRegistry(root)
	if err != nil {
		t.Fatalf("读插件清单失败：%v", err)
	}
	source := string(tsSource(profileFile{Profile: "full", Modules: map[string]bool{}}, reg))

	matched := regexp.MustCompile(`defaultExecutionBody:\s*"([^"]*)"`).FindStringSubmatch(source)
	if matched == nil {
		t.Fatalf("生成的树常量里没有 defaultExecutionBody：\n%s", source)
	}
	if matched[1] != agentruntime.DefaultRuntime() {
		t.Fatalf("树常量里的默认执行体是 %q，运行期默认值是 %q：默认只能有一个来源", matched[1], agentruntime.DefaultRuntime())
	}

	// 候选执行体也来自同一处注册表（清单里不列候选）：逐个比对 key 集合。
	block := regexp.MustCompile(`executionBodies:\s*\[([\s\S]*?)\n\s*\],`).FindStringSubmatch(source)
	if block == nil {
		t.Fatalf("生成的树常量里没有 executionBodies：\n%s", source)
	}
	generated := map[string]bool{}
	for _, key := range regexp.MustCompile(`key:\s*"([^"]+)"`).FindAllStringSubmatch(block[1], -1) {
		generated[key[1]] = true
	}
	for _, descriptor := range agentruntime.ListRuntimeDescriptors() {
		if !generated[descriptor.Key] {
			t.Fatalf("树常量里没有候选执行体 %q", descriptor.Key)
		}
		delete(generated, descriptor.Key)
	}
	if len(generated) > 0 {
		t.Fatalf("树常量里有多余的候选执行体：%v", generated)
	}
}
