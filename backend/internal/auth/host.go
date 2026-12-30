package auth

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const DefaultBrandName = "影策"

// Host 由组合根注入，避免 auth → service 回环。
type Host interface {
	RequireAdmin(user *model.User) error
	EncryptSecret(value string) (string, error)
	DecryptSecret(value string) (string, error)
	SettingsEncryptionKey() ([]byte, error)
	BrandName() string
	EnsureSignupBonus(repo *repository.Repository, userID string) error
	// BindReferral 记录注册来源推广码；推广码无效或写入失败不影响注册。
	BindReferral(inviteeID string, code string)
	RecordActivity(userID string, event string, count int)
	AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
	RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration
	// EnqueueEmail 把耗时的邮件投递交给后台 worker；返回错误表示 worker 已停止接收。
	EnqueueEmail(task func()) error
}

type nopHost struct{}

func (nopHost) RequireAdmin(user *model.User) error {
	if user == nil {
		return kernel.Unauthorized("请先登录")
	}
	return kernel.Unauthorized("当前宿主未配置管理员鉴权")
}
func (nopHost) EncryptSecret(value string) (string, error) {
	if strings.TrimSpace(value) != "" {
		return "", errors.New("当前宿主未配置密钥加密服务")
	}
	return value, nil
}
func (nopHost) DecryptSecret(value string) (string, error) {
	return value, nil
}
func (nopHost) SettingsEncryptionKey() ([]byte, error)                 { return nil, nil }
func (nopHost) BrandName() string                                      { return DefaultBrandName }
func (nopHost) EnsureSignupBonus(*repository.Repository, string) error { return nil }
func (nopHost) BindReferral(string, string)                            {}
func (nopHost) RecordActivity(string, string, int)                     {}
func (nopHost) AllowRequest(context.Context, string, int, time.Duration) (bool, error) {
	return true, nil
}
func (nopHost) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return 0
}
func (nopHost) EnqueueEmail(task func()) error {
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("async email task panic: %v", recovered)
			}
		}()
		task()
	}()
	return nil
}

type Service struct {
	repo                *repository.Repository
	host                Host
	mailSender          func(EmailSettingValue, string, string, string) error
	turnstileHTTPClient *http.Client
	geetestHTTPClient   *http.Client
	emailCodeMu         sync.Mutex
	emailTaskMu         sync.Mutex
	emailTaskSlotsOnce  sync.Once
	emailTaskSlots      chan struct{}
	registrationMu      sync.Mutex
	libtvMu             sync.Mutex
	libtv               *libTVRuntime
	sms                 SMSDelivery
	wechatHTTPClient    *http.Client
}

// SetTurnstileHTTPClient is intended for tests and controlled embedders. The
// production path uses a short-lived client with a fixed Cloudflare endpoint.
func (s *Service) SetTurnstileHTTPClient(client *http.Client) {
	if s == nil {
		return
	}
	s.turnstileHTTPClient = client
}

func (s *Service) SetGeetestHTTPClient(client *http.Client) {
	if s != nil {
		s.geetestHTTPClient = client
	}
}

type SMSDelivery interface {
	Available(string) (bool, error)
	SendCode(context.Context, string, string, string) error
}

func (s *Service) SetSMSDelivery(delivery SMSDelivery) { s.sms = delivery }

func New(repo *repository.Repository, host Host, mailSender func(EmailSettingValue, string, string, string) error) *Service {
	if host == nil {
		host = nopHost{}
	}
	return &Service{repo: repo, host: host, mailSender: mailSender}
}

func (s *Service) SetMailSender(fn func(EmailSettingValue, string, string, string) error) {
	if s == nil {
		return
	}
	s.mailSender = fn
}
