package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/storage"
)

// spyRateLimitAspect 记录限流调用，用于证明宿主与 auth 两侧都经切面派发。
type spyRateLimitAspect struct {
	allowed bool
	calls   int
	retry   time.Duration
}

func (s *spyRateLimitAspect) AllowRequest(context.Context, string, int, time.Duration) (bool, error) {
	s.calls++
	return s.allowed, nil
}

func (s *spyRateLimitAspect) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return s.retry
}

// TestRateLimitAspect 断言限流切面的形态与装配点：
// 默认走运行时协调器（现状行为），关掉后不再拦截且主流程照常跑通，
// auth.Host 的限流方法与 handler 依赖的 Service 方法都经切面派发。
//
// 反例：若把限流方法从 auth.Host 删掉（破坏 D-09 既有 seam），或装配点改回直调协调器，
// 本用例会失败。
func TestRateLimitAspect(t *testing.T) {
	t.Run("assembly_point_selects_implementation", func(t *testing.T) {
		svc := &Service{}
		if _, ok := svc.rateLimitAspectFor().(platformRateLimitAspect); !ok {
			t.Fatalf("默认装配 = %T, want platformRateLimitAspect（现状行为）", svc.rateLimitAspectFor())
		}

		restore := withAspectsOff(t, "ratelimit")
		if _, ok := svc.rateLimitAspectFor().(noopRateLimitAspect); !ok {
			t.Fatalf("关掉限流切面后装配 = %T, want noopRateLimitAspect", svc.rateLimitAspectFor())
		}
		restore()

		spy := &spyRateLimitAspect{allowed: false, retry: 3 * time.Second}
		svc.SetRateLimitAspect(spy)
		if svc.rateLimitAspectFor() != RateLimitAspect(spy) {
			t.Fatalf("显式注入后装配 = %T, want spy", svc.rateLimitAspectFor())
		}
	})

	t.Run("aspect_off_never_blocks", func(t *testing.T) {
		restore := withAspectsOff(t, "ratelimit")
		defer restore()

		svc := &Service{}
		for attempt := 0; attempt < 5; attempt++ {
			allowed, err := svc.AllowRequest(context.Background(), "login:user", 1, time.Minute)
			if err != nil || !allowed {
				t.Fatalf("关掉限流后第 %d 次请求 = (%v, %v), want (true, nil)", attempt+1, allowed, err)
			}
		}
		if wait := svc.RequestRetryAfter(context.Background(), "login:user", time.Minute); wait != 0 {
			t.Fatalf("关掉限流后 RequestRetryAfter = %v, want 0", wait)
		}
	})

	t.Run("host_and_service_route_through_aspect", func(t *testing.T) {
		svc := &Service{}
		spy := &spyRateLimitAspect{allowed: false, retry: 5 * time.Second}
		svc.SetRateLimitAspect(spy)

		// handler 依赖的 Service 入口。
		if allowed, err := svc.AllowRequest(context.Background(), "k", 1, time.Minute); err != nil || allowed {
			t.Fatalf("Service.AllowRequest = (%v, %v), want 走切面返回 (false, nil)", allowed, err)
		}
		// auth.Host 侧（宿主适配器与第二实现都装同一个限流切面）。
		host := svc.authHostFor()
		if allowed, err := host.AllowRequest(context.Background(), "k", 1, time.Minute); err != nil || allowed {
			t.Fatalf("auth.Host.AllowRequest = (%v, %v), want 走切面返回 (false, nil)", allowed, err)
		}
		if wait := host.RequestRetryAfter(context.Background(), "k", time.Minute); wait != 5*time.Second {
			t.Fatalf("auth.Host.RequestRetryAfter = %v, want 5s（走切面）", wait)
		}

		original := authHostMode
		authHostMode = "direct"
		defer func() { authHostMode = original }()
		direct := svc.authHostFor()
		if _, ok := direct.(auth.Direct); !ok {
			t.Fatalf("CANVAS_AUTH_HOST=direct 装配 = %T, want auth.Direct", direct)
		}
		if allowed, err := direct.AllowRequest(context.Background(), "k", 1, time.Minute); err != nil || allowed {
			t.Fatalf("auth.Direct.AllowRequest = (%v, %v), want 走切面返回 (false, nil)", allowed, err)
		}
		if spy.calls != 3 {
			t.Fatalf("切面调用次数 = %d, want 3（Service + 宿主适配器 + 第二实现各一次）", spy.calls)
		}
	})
}

// TestAspectsOff 断言四个切面由同一个开关来源一起关掉，且关掉后主流程仍然跑通：
// 鉴权不再设门禁但 auth 域仍可装配、限流不再拦截、通知明确跳过、存储对象操作明确报错。
//
// 反例：若某个切面漏接开关（关掉后仍在拦截 / 仍在投递 / 静默成功），本用例会失败。
func TestAspectsOff(t *testing.T) {
	restore := withAspectsOff(t, "storage", "auth", "notify", "ratelimit")
	defer restore()

	svc := &Service{}

	if _, ok := svc.authHostFor().(auth.Noop); !ok {
		t.Fatalf("鉴权切面 = %T, want auth.Noop", svc.authHostFor())
	}
	if _, ok := svc.rateLimitAspectFor().(noopRateLimitAspect); !ok {
		t.Fatalf("限流切面 = %T, want noopRateLimitAspect", svc.rateLimitAspectFor())
	}
	if _, ok := svc.notifyAspectFor().(noopNotify); !ok {
		t.Fatalf("通知切面 = %T, want noopNotify", svc.notifyAspectFor())
	}
	if _, ok := storageAspectFor().(storage.Noop); !ok {
		t.Fatalf("存储切面 = %T, want storage.Noop", storageAspectFor())
	}

	// 鉴权关掉：不做管理员门禁，但 auth 域仍可装配并照常判定登录态（生成路径不受影响）。
	if err := svc.authHostFor().RequireAdmin(nil); err != nil {
		t.Fatalf("鉴权切面关闭时 RequireAdmin = %v, want nil", err)
	}
	if _, err := svc.authDomain().CurrentUser(""); err == nil {
		t.Fatal("鉴权切面关闭时 auth 域仍应拒绝空会话")
	}

	// 限流关掉：反复请求不再被拦截。
	for attempt := 0; attempt < 3; attempt++ {
		if allowed, err := svc.AllowRequest(context.Background(), "k", 1, time.Minute); err != nil || !allowed {
			t.Fatalf("限流切面关闭时第 %d 次请求 = (%v, %v), want (true, nil)", attempt+1, allowed, err)
		}
	}

	// 通知关掉：邮件明确跳过且不报错，短信明确不可用。
	before := NotifySkippedDeliveries()
	if err := svc.notifyAspectFor().MailSender()(auth.EmailSettingValue{}, "user@example.com", "标题", "正文"); err != nil {
		t.Fatalf("通知切面关闭时邮件投递 = %v, want nil（主流程不被打断）", err)
	}
	if NotifySkippedDeliveries() != before+1 {
		t.Fatal("通知切面关闭时跳过的邮件必须留痕")
	}

	// 存储关掉：对象操作明确报错，不静默成功。
	if _, err := putOSSObject(ossSettingValue{Provider: aliyunOSSProvider}, "key", "text/plain", 1, nil); !errors.Is(err, storage.ErrAspectDisabled) {
		t.Fatalf("存储切面关闭时 putOSSObject = %v, want storage.ErrAspectDisabled", err)
	}

	// 同一个开关来源：恢复后四个切面一起回到装配态。
	restore()
	if _, ok := svc.authHostFor().(authHost); !ok {
		t.Fatalf("恢复后鉴权切面 = %T, want authHost", svc.authHostFor())
	}
	if _, ok := svc.rateLimitAspectFor().(platformRateLimitAspect); !ok {
		t.Fatalf("恢复后限流切面 = %T, want platformRateLimitAspect", svc.rateLimitAspectFor())
	}
	if _, ok := svc.notifyAspectFor().(liveNotify); !ok {
		t.Fatalf("恢复后通知切面 = %T, want liveNotify", svc.notifyAspectFor())
	}
	if _, ok := storageAspectFor().(storage.Objects); !ok {
		t.Fatalf("恢复后存储切面 = %T, want storage.Objects", storageAspectFor())
	}
}
