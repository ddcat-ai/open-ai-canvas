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

// 本文件覆盖叶子域「可切换但不删除」的契约：姿势库 / 灵感 feed 两个叶子域是既有功能，
// **留在编译树内**，由部署档位闸决定是否装配（关档 = 路由不注册 / worker 不启动 /
// 前端不装载），不是把功能从产品里下线（见《影策插件化原则》P2）。
// 站点流量清理仍经 hooks.SiteTrafficCleaner 挂在 task_worker 清理循环（不摘）。
//
// 反例说明：若实现把两个包搬出编译树，TestLeafDomainTogglePackagesInTree 会失败；
// 若闸门没接上（档位关闭时域仍被装配），TestLeafDomainToggleGates 会失败。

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

// TestLeafDomainTogglePackagesInTree 断言两个叶子域包仍在编译树内（既有功能不因档位改造下线），
// 且每个包里确有 .go 文件；_detached 目录若存在也不得出现任何 .go 文件
// （对 go toolchain 不可见——那里只留搬移记录，不再有被搬走的域）。
func TestLeafDomainTogglePackagesInTree(t *testing.T) {
	for _, pkg := range []string{"poselibrary", "inspirations"} {
		dir := filepath.Join("..", pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("叶子域包 %s 必须留在编译树内（档位改造不删既有功能）：%v", dir, err)
		}
		hasGo := false
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".go") {
				hasGo = true
			}
		}
		if !hasGo {
			t.Errorf("叶子域包 %s 必须含 .go 文件（域实现留在树内）", dir)
		}
	}

	detachedDir := filepath.Join("..", "_detached")
	entries, err := os.ReadDir(detachedDir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", detachedDir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".go") {
			t.Errorf("_detached 不得包含 .go 文件（对 go toolchain 必须不可见），got %s", entry.Name())
		}
	}
}

// TestLeafDomainToggleGates 断言档位闸真的控制装配：域开启时实例已装配，
// 域关闭时实例为 nil 且委托方法按 nil 短路返回零值（不 panic、不落库）。
func TestLeafDomainToggleGates(t *testing.T) {
	svc := &Service{}
	if ModuleEnabled("poselib") {
		svc.assembleLeafDomains()
		if svc.poseLibrary == nil {
			t.Error("档位 poselib 开启时姿势库域必须已装配")
		}
		if svc.inspirationFeed == nil {
			t.Error("档位 inspiration 开启时灵感 feed 域必须已装配")
		}
	} else {
		svc.assembleLeafDomains()
		if svc.poseLibrary != nil {
			t.Error("档位 poselib 关闭时姿势库域不得装配（关档 = 不装配）")
		}
		if svc.inspirationFeed != nil {
			t.Error("档位 inspiration 关闭时灵感 feed 域不得装配（关档 = 不装配）")
		}
		leafDomainCall(t, "PoseLibraryCatalog", func() {
			page, err := svc.PoseLibraryCatalog(nil, PoseLibraryCatalogQuery{})
			if err != nil {
				t.Fatalf("关闭态的姿势库读取必须返回零值而不是错误：%v", err)
			}
			if page != nil {
				t.Errorf("关闭态的姿势库读取必须返回 nil 页，got %v", page)
			}
		})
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
