// 限流切面：AllowRequest 与 RequestRetryAfter 收敛成同一形态
// （接口 + Noop 默认实现 + 宿主装配点），形态与 internal/billing 一致（D-15）。
//
// auth.Host 的方法集不动（D-09 的既有 seam 保持原样），宿主只在装配点选实现：
// 关掉限流切面时登录限流不再拦截，主流程照常跑通。
package app

import (
	"context"
	"time"
)

// RateLimitAspect 是限流切面的稳定面：宿主只依赖这个接口，不依赖具体实现。
type RateLimitAspect interface {
	// AllowRequest 判断本次请求是否放行。
	AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
	// RequestRetryAfter 返回被限流后还需要等待多久。
	RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration
}

// noopRateLimitAspect 是限流切面的默认实现（关闭态）：不拦截、不等待。
type noopRateLimitAspect struct{}

func (noopRateLimitAspect) AllowRequest(context.Context, string, int, time.Duration) (bool, error) {
	return true, nil
}

func (noopRateLimitAspect) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return 0
}

// platformRateLimitAspect 是真实实现：委托运行时协调器（Redis 或本地降级），行为与接入切面前一致。
type platformRateLimitAspect struct{ svc *Service }

func (a platformRateLimitAspect) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	return a.svc.platformDomain().AllowRequest(ctx, key, limit, window)
}

func (a platformRateLimitAspect) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	return a.svc.platformDomain().RequestRetryAfter(ctx, key, window)
}

// rateLimitAspectFor 是限流切面的宿主装配点：显式注入优先，其次看切面开关，默认走真实实现。
func (s *Service) rateLimitAspectFor() RateLimitAspect {
	if s != nil && s.rateLimitAspect != nil {
		return s.rateLimitAspect
	}
	if !aspectEnabled("ratelimit") {
		return noopRateLimitAspect{}
	}
	return platformRateLimitAspect{svc: s}
}

// SetRateLimitAspect 供测试与受控嵌入方整体替换限流实现。
func (s *Service) SetRateLimitAspect(aspect RateLimitAspect) { s.rateLimitAspect = aspect }
