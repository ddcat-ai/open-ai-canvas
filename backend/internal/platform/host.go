package platform

import (
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const TaskWorkerConcurrency = 8

// Host 由组合根注入，避免 platform → app 回环。
type Host interface {
	RequireAdmin(user *model.User) error
	AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error
	ChannelConcurrencyLimit(channelID string) (int, error)
}

type nopHost struct{}

func (nopHost) RequireAdmin(*model.User) error { return kernel.Unauthorized("请先登录") }
func (nopHost) AppendAudit(*model.User, string, string, string, string, any) error {
	return kernel.Unauthorized("请先登录")
}
func (nopHost) ChannelConcurrencyLimit(string) (int, error) {
	return 0, nil
}

type Service struct {
	repo               *repository.Repository
	host               Host
	Coordinator        *Coordinator
	concurrencyCache   *BoundedReadCache[string, RuntimeTaskPolicy]
	runtimePolicyCache *BoundedReadCache[string, RuntimePolicySetting]
}

func New(repo *repository.Repository, coordinator *Coordinator, host Host) *Service {
	if host == nil {
		host = nopHost{}
	}
	return &Service{
		repo:               repo,
		host:               host,
		Coordinator:        coordinator,
		concurrencyCache:   NewBoundedReadCache[string, RuntimeTaskPolicy](1, 1024, 1, 2*time.Second),
		runtimePolicyCache: NewBoundedReadCache[string, RuntimePolicySetting](1, 8192, 1, 2*time.Second),
	}
}

func (s *Service) requireAdmin(user *model.User) error {
	if s == nil || s.host == nil {
		return kernel.Unauthorized("请先登录")
	}
	return s.host.RequireAdmin(user)
}

func (s *Service) appendAdminAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	if s == nil || s.host == nil {
		return kernel.Unauthorized("请先登录")
	}
	return s.host.AppendAudit(actor, action, targetType, targetID, summary, metadata)
}
