package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const DefaultBrandName = "影策"

// EncryptedSettingPrefix 是设置密钥密文的前缀。
//
// 宿主 app 的 encryptedSettingPrefix 与它逐字一致（app 侧有具名断言钉住这条不变量）：
// 两个 Host 实现共用同一密文格式，切换实现不会让已落库的密钥读不出来。
const EncryptedSettingPrefix = "enc:v1:"

// appearanceSettingKey 是外观设置在系统设置表里的 key，与宿主 app 的同名常量一致。
const appearanceSettingKey = "appearance"

// Host 由组合根注入，避免 auth → service 回环。
type Host interface {
	RequireAdmin(user *model.User) error
	EncryptSecret(value string) (string, error)
	DecryptSecret(value string) (string, error)
	SettingsEncryptionKey() ([]byte, error)
	BrandName() string
	EnsureSignupBonus(userID string) error
	// BindReferral 记录注册来源推广码；推广码无效或写入失败不影响注册。
	BindReferral(inviteeID string, code string)
	RecordActivity(userID string, event string, count int)
	AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
	RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration
}

// Noop 是鉴权切面的默认实现：宿主没有装配任何鉴权能力时用它。
//
// 全部方法都是无副作用的空操作——管理员校验放行、密钥原样返回、限流不拦截。
// 关掉鉴权切面（宿主装配 Noop）时，auth 域自身的登录 / 注册 / currentUser 逻辑照常运行，
// 只是不再有管理员门禁、密钥加密、赠金、推广、活跃度与限流。
type Noop struct{}

// nopHost 保留为包内别名：既有包内测试与 brandHost 继续按原名嵌入，行为不变。
type nopHost = Noop

func (Noop) RequireAdmin(user *model.User) error { return nil }
func (Noop) EncryptSecret(value string) (string, error) {
	return value, nil
}
func (Noop) DecryptSecret(value string) (string, error) {
	return value, nil
}
func (Noop) SettingsEncryptionKey() ([]byte, error) { return nil, nil }
func (Noop) BrandName() string                      { return DefaultBrandName }
func (Noop) EnsureSignupBonus(string) error         { return nil }
func (Noop) BindReferral(string, string)            {}
func (Noop) RecordActivity(string, string, int)     {}
func (Noop) AllowRequest(context.Context, string, int, time.Duration) (bool, error) {
	return true, nil
}
func (Noop) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return 0
}

// RateLimiter 是限流能力在 auth 侧的窄面：Direct 只依赖这两个方法。
//
// 宿主把限流切面实现装进来（关掉限流时宿主装不限流的实现），auth 不认识宿主的任何类型。
type RateLimiter interface {
	AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
	RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration
}

// SecretKey 是设置加密密钥的来源。
//
// 由宿主注入：密钥文件的发布与并发读取逻辑只留在宿主一份，auth 不重复实现。
type SecretKey interface {
	SettingsEncryptionKey() ([]byte, error)
}

// Direct 是 Host 的第二个完整实现：不嵌入 Noop，10 个方法逐个实现。
//
// 与宿主适配器（app 的 authHost）的区别在于装配面：
//   - 管理员校验、设置密钥加解密、品牌名在本包内自持实现，不回调宿主；
//   - 注册赠金、推广绑定、活跃度、限流属于别的域，由宿主注入窄能力（字段为 nil = 该域未装配）。
//
// 宿主切换实现时 auth 的调用面（登录 / 注册 / currentUser / 管理员校验）零改动。
type Direct struct {
	// Repo 读取外观品牌名等平台设置；nil 时品牌名回落到 DefaultBrandName。
	Repo *repository.Repository
	// Key 是设置加密密钥的来源；nil 时加解密明确报错，不静默放行。
	Key SecretKey
	// Limiter 是限流实现；nil 表示本次装配没有限流场景（不拦截、不等待）。
	Limiter RateLimiter
	// Bonus / Referral / Activity 是宿主注入的域能力；nil 表示该域未装配。
	Bonus    func(userID string) error
	Referral func(inviteeID string, code string)
	Activity func(userID string, event string, count int)
}

// RequireAdmin 校验管理员身份：未登录 401，非管理员 403。
//
// 与宿主 app.Service.RequireAdmin 的判定与文案逐字一致，换实现不改变管理员校验行为。
func (d Direct) RequireAdmin(user *model.User) error {
	if user == nil {
		return kernel.Unauthorized("请先登录")
	}
	if user.Role != model.UserRoleAdmin {
		return kernel.Forbidden("需要管理员权限")
	}
	return nil
}

// SettingsEncryptionKey 返回设置加密密钥；未装配密钥来源时明确报错。
func (d Direct) SettingsEncryptionKey() ([]byte, error) {
	if d.Key == nil {
		return nil, errors.New("存储加密密钥来源未装配")
	}
	return d.Key.SettingsEncryptionKey()
}

// EncryptSecret 用 AES-GCM 加密设置密钥，密文格式与宿主实现逐字一致：
// EncryptedSettingPrefix + base64(nonce || ciphertext)。
func (d Direct) EncryptSecret(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	key, err := d.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nil, nonce, []byte(value), nil)
	return EncryptedSettingPrefix + base64.RawStdEncoding.EncodeToString(append(nonce, ciphertext...)), nil
}

// DecryptSecret 解密设置密钥；非密文原样返回，密文损坏或密钥不匹配明确报错。
func (d Direct) DecryptSecret(value string) (string, error) {
	if !strings.HasPrefix(value, EncryptedSettingPrefix) {
		return value, nil
	}
	payload, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, EncryptedSettingPrefix))
	if err != nil {
		return "", errors.New("OSS 密钥密文格式无效")
	}
	key, err := d.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(payload) < gcm.NonceSize() {
		return "", errors.New("OSS 密钥密文长度无效")
	}
	plaintext, err := gcm.Open(nil, payload[:gcm.NonceSize()], payload[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("OSS 密钥解密失败，请检查存储加密密钥")
	}
	return string(plaintext), nil
}

// BrandName 读取外观设置里的品牌名；未配置或读取失败时回落到默认品牌名。
func (d Direct) BrandName() string {
	if d.Repo == nil {
		return DefaultBrandName
	}
	setting, err := d.Repo.SystemSetting(appearanceSettingKey)
	if err != nil || setting == nil {
		return DefaultBrandName
	}
	var value struct {
		BrandName string `json:"brandName"`
	}
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return DefaultBrandName
	}
	if name := strings.TrimSpace(value.BrandName); name != "" {
		return name
	}
	return DefaultBrandName
}

// EnsureSignupBonus 发放注册赠金；赠金域未装配时没有赠金场景。
func (d Direct) EnsureSignupBonus(userID string) error {
	if d.Bonus == nil {
		return nil
	}
	return d.Bonus(userID)
}

// BindReferral 记录注册来源推广码；推广域未装配时不记录（不影响注册）。
func (d Direct) BindReferral(inviteeID string, code string) {
	if d.Referral == nil {
		return
	}
	d.Referral(inviteeID, code)
}

// RecordActivity 记录活跃度；统计域未装配时不记录。
func (d Direct) RecordActivity(userID string, event string, count int) {
	if d.Activity == nil {
		return
	}
	d.Activity(userID, event, count)
}

// AllowRequest 走注入的限流实现；未装配限流时不拦截。
func (d Direct) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if d.Limiter == nil {
		return true, nil
	}
	return d.Limiter.AllowRequest(ctx, key, limit, window)
}

// RequestRetryAfter 走注入的限流实现；未装配限流时不需要等待。
func (d Direct) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	if d.Limiter == nil {
		return 0
	}
	return d.Limiter.RequestRetryAfter(ctx, key, window)
}

type Service struct {
	repo                *repository.Repository
	host                Host
	mailSender          func(EmailSettingValue, string, string, string) error
	turnstileHTTPClient *http.Client
	geetestHTTPClient   *http.Client
	emailCodeMu         sync.Mutex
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
		host = Noop{}
	}
	return &Service{repo: repo, host: host, mailSender: mailSender}
}

func (s *Service) SetMailSender(fn func(EmailSettingValue, string, string, string) error) {
	if s == nil {
		return
	}
	s.mailSender = fn
}

type brandHost struct {
	nopHost
	name string
}

func (h brandHost) BrandName() string {
	if strings.TrimSpace(h.name) == "" {
		return DefaultBrandName
	}
	return h.name
}
