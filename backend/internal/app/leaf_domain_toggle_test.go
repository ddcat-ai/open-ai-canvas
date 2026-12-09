package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/hooks"
)

// 本文件覆盖票 01-10 T3 的叶子域物理搬出：姿势库 / 灵感流两个叶子域已从编译树移出，
// 搬移记录落在 internal/_detached/README.md；站点流量清理仍经 hooks.SiteTrafficCleaner 挂在
// task_worker 清理循环（不搬）。
//
// 反例说明：若实现把两个包放回 internal/（或往 _detached 里塞 .go 文件），
// TestLeafDomainTogglePackagesDetached 会失败。

// leafDomainCall 在叶子域关闭态下执行一次委托调用：panic 视为失败并带上方法名，
// 便于定位是哪条短路被删掉。返回值断言由各调用点自己写（不允许只断言"不抛异常"）。
func leafDomainCall(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("%s 在叶子域关闭态下 panic：%v（关闭态必须按 nil 短路返回零值）", name, recovered)
		}
	}()
	fn()
}

// TestLeafDomainTogglePackagesDetached 断言两个叶子域包已不在编译树，且 _detached
// 记录了搬移来源与回滚方式；_detached 内不得出现任何 .go 文件（对 go toolchain 不可见）。
func TestLeafDomainTogglePackagesDetached(t *testing.T) {
	detachedDir := filepath.Join("..", "_detached")
	body, err := os.ReadFile(filepath.Join(detachedDir, "README.md"))
	if err != nil {
		t.Fatalf("必须存在搬移记录 %s：%v", filepath.Join(detachedDir, "README.md"), err)
	}
	for _, required := range []string{"backend/internal/poselibrary", "backend/internal/inspirations", "git revert"} {
		if !strings.Contains(string(body), required) {
			t.Errorf("搬移记录必须写明 %q", required)
		}
	}

	for _, pkg := range []string{"poselibrary", "inspirations"} {
		dir := filepath.Join("..", pkg)
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("叶子域包 %s 必须已从编译树移出（stat err=%v）", dir, err)
		}
	}

	entries, err := os.ReadDir(detachedDir)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", detachedDir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".go") {
			t.Errorf("_detached 不得包含 .go 文件（对 go toolchain 必须不可见），got %s", entry.Name())
		}
	}
}

type recordingSiteTrafficCleaner struct{ contexts []context.Context }

func (r *recordingSiteTrafficCleaner) StartCleanup(ctx context.Context) {
	r.contexts = append(r.contexts, ctx)
}

// TestLeafDomainToggleSiteTrafficHook 断言站点流量清理钩子的关闭态与注册态：
// 零值 / nil Registry 返回 Noop 且调用不做任何事；注册假实现后参数原样穿透。
func TestLeafDomainToggleSiteTrafficHook(t *testing.T) {
	ctx := context.Background()

	zero := &hooks.Registry{}
	noop := zero.SiteTrafficFor()
	if noop == nil {
		t.Fatal("零值 Registry 的 SiteTrafficFor 必须返回 Noop，got nil 接口")
	}
	if got := fmt.Sprintf("%T", noop); got != "hooks.noopSiteTraffic" {
		t.Fatalf("零值 Registry 的 SiteTrafficFor 必须返回 noopSiteTraffic，got %s", got)
	}
	leafDomainCall(t, "noopSiteTraffic.StartCleanup", func() {
		noop.StartCleanup(ctx)
	})

	var nilRegistry *hooks.Registry
	if got := fmt.Sprintf("%T", nilRegistry.SiteTrafficFor()); got != "hooks.noopSiteTraffic" {
		t.Fatalf("nil Registry 的 SiteTrafficFor 必须返回 noopSiteTraffic，got %s", got)
	}

	fake := &recordingSiteTrafficCleaner{}
	registered := &hooks.Registry{SiteTraffic: fake}
	if registered.SiteTrafficFor() != hooks.SiteTrafficCleaner(fake) {
		t.Fatal("注册后 SiteTrafficFor 必须返回注册的实现本身")
	}
	registered.SiteTrafficFor().StartCleanup(ctx)
	if len(fake.contexts) != 1 {
		t.Fatalf("注册实现必须收到恰好一次调用，got %d", len(fake.contexts))
	}
	if fake.contexts[0] != ctx {
		t.Fatal("注册实现必须收到调用方传入的同一个 ctx")
	}

	// 宿主侧：defaultHooks() 必须注册站点流量适配器（不在此处调用，避免真的起清理循环）。
	if registry := (&Service{}).defaultHooks(); registry.SiteTraffic == nil {
		t.Fatal("defaultHooks() 必须注册 SiteTraffic 适配器")
	}
	if registry := (&Service{}).hooksRegistry(); registry.SiteTraffic == nil {
		t.Fatal("hooksRegistry() 必须带上 SiteTraffic 适配器")
	}
}
