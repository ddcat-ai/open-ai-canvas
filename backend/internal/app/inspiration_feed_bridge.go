package app

import (
	"context"
	"time"

	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/model"
)

type (
	InspirationFeed               = inspirations.Feed
	InspirationFeedAdminStatus    = inspirations.AdminStatus
	InspirationFeedSettingsUpdate = inspirations.SettingsUpdate
)

type inspirationFeedAdminGate struct{ svc *Service }

func (g inspirationFeedAdminGate) RequireAdmin(user *model.User) error {
	if g.svc == nil {
		return Unauthorized("请先登录")
	}
	return g.svc.RequireAdmin(user)
}

func (g inspirationFeedAdminGate) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	if g.svc == nil {
		return Unauthorized("请先登录")
	}
	return g.svc.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

// inspirationFeedLock 用协调器保证多实例部署里只有一个实例在同步上新；没有 Redis 的单实例部署是进程内互斥。
func (s *Service) inspirationFeedLock(ctx context.Context, key string, ttl time.Duration) (func(), bool, error) {
	return s.coordinator.Acquire(ctx, key, 1, ttl)
}

// inspirationFeedDomain 返回已装配的灵感流域实现；nil 表示该叶子域已关闭
// （调用方必须先按 nil 短路，见各委托方法），不做惰性兜底装配。
func (s *Service) inspirationFeedDomain() *inspirations.Service {
	return s.inspirationFeed
}

func (s *Service) startInspirationFeedWorker() {
	if s.inspirationFeed == nil {
		return
	}
	s.inspirationFeedDomain().StartSyncWorker()
}

func (s *Service) InspirationFeed() (*InspirationFeed, error) {
	if s.inspirationFeed == nil {
		return nil, nil
	}
	return s.inspirationFeedDomain().Feed()
}

func (s *Service) AdminInspirationFeed(actor *model.User) (*InspirationFeedAdminStatus, error) {
	if s.inspirationFeed == nil {
		return nil, nil
	}
	return s.inspirationFeedDomain().AdminStatus(actor)
}

func (s *Service) UpdateInspirationFeedSettings(actor *model.User, input InspirationFeedSettingsUpdate) (*InspirationFeedAdminStatus, error) {
	if s.inspirationFeed == nil {
		return nil, nil
	}
	return s.inspirationFeedDomain().UpdateSettings(actor, input)
}

func (s *Service) SyncInspirationFeed(ctx context.Context, actor *model.User) (*InspirationFeedAdminStatus, error) {
	if s.inspirationFeed == nil {
		return nil, nil
	}
	return s.inspirationFeedDomain().SyncNow(ctx, actor)
}
