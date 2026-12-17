package app

import (
	"context"
	"errors"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
)

const SessionCookieName = auth.SessionCookieName

type (
	EmailCodeCooldownError      = auth.EmailCodeCooldownError
	RegisterRequest             = auth.RegisterRequest
	LoginRequest                = auth.LoginRequest
	LoginContext                = auth.LoginContext
	PublicAuthSettings          = auth.PublicAuthSettings
	AuthSessionResult           = auth.AuthSessionResult
	AuthUser                    = auth.AuthUser
	RegistrationSettingRequest  = auth.RegistrationSettingRequest
	PublicRegistrationSetting   = auth.PublicRegistrationSetting
	CaptchaSettingRequest       = auth.CaptchaSettingRequest
	PublicCaptchaSetting        = auth.PublicCaptchaSetting
	EmailCodeRequest            = auth.EmailCodeRequest
	PasswordResetRequest        = auth.PasswordResetRequest
	EmailSettingRequest         = auth.EmailSettingRequest
	PublicEmailSetting          = auth.PublicEmailSetting
	EmailLogQuery               = auth.EmailLogQuery
	EmailLogPage                = auth.EmailLogPage
	LinuxDOSettingRequest       = auth.LinuxDOSettingRequest
	PublicLinuxDOSetting        = auth.PublicLinuxDOSetting
	LinuxDOCallbackResult       = auth.OAuthCallbackResult
	LibTVSettingRequest         = auth.LibTVSettingRequest
	PublicLibTVSetting          = auth.PublicLibTVSetting
	LibTVConnectStartRequest    = auth.LibTVConnectStartRequest
	LibTVConnectStartResult     = auth.LibTVConnectStartResult
	LibTVConnectCompleteRequest = auth.LibTVConnectCompleteRequest
	LibTVImportRequest          = auth.LibTVImportRequest
	LibTVImportResult           = auth.LibTVImportResult
	LibTVCanvasConnection       = auth.LibTVCanvasConnection
	LibTVCanvasNode             = auth.LibTVCanvasNode
	LibTVImportIssue            = auth.LibTVImportIssue
	LibTVImportMetadata         = auth.LibTVImportMetadata
	LibTVImportWarning          = auth.LibTVImportWarning
	TapNowImportRequest         = auth.TapNowImportRequest
	TapNowImportResult          = auth.TapNowImportResult
	TapNowCanvasConnection      = auth.TapNowCanvasConnection
	TapNowCanvasNode            = auth.TapNowCanvasNode
	TapNowImportIssue           = auth.TapNowImportIssue
	TapNowImportMetadata        = auth.TapNowImportMetadata
	TapNowImportWarning         = auth.TapNowImportWarning
	JimengImportRequest         = auth.JimengImportRequest
	JimengImportResult          = auth.JimengImportResult
	JimengCanvasConnection      = auth.JimengCanvasConnection
	JimengCanvasNode            = auth.JimengCanvasNode
	JimengImportIssue           = auth.JimengImportIssue
	JimengImportMetadata        = auth.JimengImportMetadata
	JimengImportWarning         = auth.JimengImportWarning
	JimengMedia                 = auth.JimengMedia
	JimengMediaRequest          = auth.JimengMediaRequest
	JimengResolvedMedia         = auth.JimengResolvedMedia
)

type authHost struct {
	svc *Service
}

func (h authHost) RequireAdmin(user *model.User) error {
	if h.svc == nil {
		return nil
	}
	return h.svc.RequireAdmin(user)
}

func (h authHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil {
		return value, nil
	}
	return h.svc.encryptSettingSecret(value)
}

func (h authHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil {
		return value, nil
	}
	return h.svc.decryptSettingSecret(value)
}

func (h authHost) SettingsEncryptionKey() ([]byte, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.settingsEncryptionKey()
}

func (h authHost) BrandName() string {
	if h.svc == nil {
		return auth.DefaultBrandName
	}
	return h.svc.appearanceBrandName()
}

func (h authHost) EnsureSignupBonus(userID string) error {
	if h.svc == nil {
		return nil
	}
	return h.svc.ensureSignupBonus(userID)
}

func (h authHost) BindReferral(inviteeID string, code string) {
	if h.svc == nil {
		return
	}
	h.svc.bindReferral(inviteeID, code)
}
func (h authHost) RecordActivity(userID string, event string, count int) {
	if h.svc == nil {
		return
	}
	h.svc.recordActivity(userID, event, count)
}

func (h authHost) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if h.svc == nil {
		return true, nil
	}
	return h.svc.rateLimitAspectFor().AllowRequest(ctx, key, limit, window)
}

func (h authHost) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	if h.svc == nil {
		return 0
	}
	return h.svc.rateLimitAspectFor().RequestRetryAfter(ctx, key, window)
}

// authHostFor 是鉴权切面（auth.Host）的宿主装配点：
//   - 显式注入（SetAuthHost）→ 注入值；
//   - CANVAS_ASPECTS_OFF 含 auth → auth.Noop（切面关闭：不做管理员门禁、不加密、不限流）；
//   - CANVAS_AUTH_HOST=direct → auth.Direct（第二个完整实现）；
//   - 缺省 → authHost{svc: s}（现状行为）。
//
// 换实现时 auth 与 handler 的调用面零改动。
func (s *Service) authHostFor() auth.Host {
	if s == nil {
		return auth.Noop{}
	}
	if s.authHost != nil {
		return s.authHost
	}
	if !aspectEnabled("auth") {
		return auth.Noop{}
	}
	if authHostMode == "direct" {
		return auth.Direct{
			Repo:     s.repo,
			Key:      settingsKeySource{svc: s},
			Limiter:  s.rateLimitAspectFor(),
			Bonus:    s.ensureSignupBonus,
			Referral: s.bindReferral,
			Activity: s.recordActivity,
		}
	}
	return authHost{svc: s}
}

// settingsKeySource 把宿主的设置密钥能力适配成 auth.SecretKey：
// 密钥文件的发布与并发读取逻辑只留在宿主一份，auth 不重复实现。
type settingsKeySource struct{ svc *Service }

func (k settingsKeySource) SettingsEncryptionKey() ([]byte, error) {
	if k.svc == nil {
		return nil, errors.New("存储加密密钥来源未装配")
	}
	return k.svc.settingsEncryptionKey()
}

// SetAuthHost 供测试与受控嵌入方整体替换鉴权 Host 实现。
func (s *Service) SetAuthHost(host auth.Host) { s.authHost = host }

func (s *Service) authDomain() *auth.Service {
	if s == nil {
		return auth.New(nil, nil, nil)
	}
	if s.auth != nil {
		return s.auth
	}
	domain := auth.New(s.repo, s.authHostFor(), nil)
	s.applyNotifyAspect(domain)
	return domain
}

// AuthProvider 是认证切面的稳定面：宿主只依赖这三个入口，
// handler 层的 currentUser / 登录 / 注册调用面不因实现替换而变化。
type AuthProvider interface {
	Register(req RegisterRequest) (*AuthSessionResult, error)
	Login(req LoginRequest) (*AuthSessionResult, error)
	CurrentUser(cookieValue string) (*model.User, error)
}

// defaultAuthProvider 把认证切面委托给既有 authDomain()（现状行为，零语义变化）。
// 它调用 authDomain() 而不是 s.Register/s.Login/s.CurrentUser，避免经切面回环造成无限递归。
type defaultAuthProvider struct{ svc *Service }

func (p defaultAuthProvider) Register(req RegisterRequest) (*AuthSessionResult, error) {
	return p.svc.authDomain().Register(req)
}

func (p defaultAuthProvider) Login(req LoginRequest) (*AuthSessionResult, error) {
	return p.svc.authDomain().Login(req)
}

func (p defaultAuthProvider) CurrentUser(cookieValue string) (*model.User, error) {
	return p.svc.authDomain().CurrentUser(cookieValue)
}

func (s *Service) PublicAuthSettings() (*PublicAuthSettings, error) {
	return s.authDomain().PublicAuthSettings()
}

func (s *Service) Register(req RegisterRequest) (*AuthSessionResult, error) {
	return s.authProviderFor().Register(req)
}

func (s *Service) Login(req LoginRequest) (*AuthSessionResult, error) {
	return s.authProviderFor().Login(req)
}

func (s *Service) LoginRateLimitSubject(account string) (string, error) {
	return s.authDomain().LoginRateLimitSubject(account)
}

func (s *Service) Logout(cookieValue string, contexts ...LoginContext) error {
	return s.authDomain().Logout(cookieValue, contexts...)
}

func (s *Service) LogoutForExpectedUser(cookieValue, expectedUserID string, contexts ...LoginContext) error {
	return s.authDomain().LogoutForExpectedUser(cookieValue, expectedUserID, contexts...)
}

func (s *Service) CurrentUser(cookieValue string) (*model.User, error) {
	return s.authProviderFor().CurrentUser(cookieValue)
}

func (s *Service) PublicAuthUser(user *model.User) (AuthUser, error) {
	return s.authDomain().PublicAuthUser(user)
}

func (s *Service) AdminRegistrationSetting(actor *model.User) (*PublicRegistrationSetting, error) {
	return s.authDomain().AdminRegistrationSetting(actor)
}

func (s *Service) UpdateRegistrationSetting(actor *model.User, req RegistrationSettingRequest) (*PublicRegistrationSetting, error) {
	return s.authDomain().UpdateRegistrationSetting(actor, req)
}

func (s *Service) AdminCaptchaSetting(actor *model.User) (*PublicCaptchaSetting, error) {
	return s.authDomain().AdminCaptchaSetting(actor)
}

func (s *Service) UpdateCaptchaSetting(actor *model.User, req CaptchaSettingRequest) (*PublicCaptchaSetting, error) {
	return s.authDomain().UpdateCaptchaSetting(actor, req)
}

func (s *Service) RegistrationEnabled() (bool, error) {
	return s.authDomain().RegistrationEnabled()
}

func (s *Service) SendPasswordResetEmailCode(req EmailCodeRequest) error {
	return s.authDomain().SendPasswordResetEmailCode(req)
}

func (s *Service) ResetPassword(req PasswordResetRequest) error {
	return s.authDomain().ResetPassword(req)
}

func (s *Service) AdminEmailSetting(actor *model.User) (*PublicEmailSetting, error) {
	return s.authDomain().AdminEmailSetting(actor)
}

func (s *Service) UpdateEmailSetting(actor *model.User, req EmailSettingRequest) (*PublicEmailSetting, error) {
	return s.authDomain().UpdateEmailSetting(actor, req)
}

func (s *Service) EmailEnabled() (bool, error) {
	return s.authDomain().EmailEnabled()
}

func (s *Service) SendRegistrationEmailCode(req EmailCodeRequest) error {
	return s.authDomain().SendRegistrationEmailCode(req)
}

func (s *Service) VerifyRegistrationEmailCode(email string, rawCode string) (*model.EmailVerificationCode, error) {
	return s.authDomain().VerifyRegistrationEmailCode(email, rawCode)
}

func (s *Service) AdminLinuxDOSetting(actor *model.User) (*PublicLinuxDOSetting, error) {
	return s.authDomain().AdminLinuxDOSetting(actor)
}

func (s *Service) UpdateLinuxDOSetting(actor *model.User, req LinuxDOSettingRequest) (*PublicLinuxDOSetting, error) {
	return s.authDomain().UpdateLinuxDOSetting(actor, req)
}

func (s *Service) LinuxDOEnabled() bool {
	return s.authDomain().LinuxDOEnabled()
}

func (s *Service) BeginLinuxDOLogin(nextPath string, acceptedTerms bool) (string, error) {
	return s.authDomain().BeginLinuxDOLogin(nextPath, acceptedTerms)
}

func (s *Service) CompleteLinuxDOLogin(stateValue string, code string, cookieValue string, contexts ...LoginContext) (*LinuxDOCallbackResult, error) {
	return s.authDomain().CompleteLinuxDOLogin(stateValue, code, cookieValue, contexts...)
}

func (s *Service) BeginOIDCLogin(ctx context.Context, next string, acceptedTerms bool) (string, string, error) {
	return s.authDomain().BeginOIDCLogin(ctx, next, acceptedTerms)
}

func (s *Service) CompleteOIDCLogin(ctx context.Context, state, code string, login LoginContext) (*auth.OAuthCallbackResult, error) {
	return s.authDomain().CompleteOIDCLogin(ctx, state, code, login)
}

func (s *Service) AdminLibTVSetting(actor *model.User) (*PublicLibTVSetting, error) {
	return s.authDomain().AdminLibTVSetting(actor)
}

func (s *Service) UpdateLibTVSetting(actor *model.User, req LibTVSettingRequest) (*PublicLibTVSetting, error) {
	return s.authDomain().UpdateLibTVSetting(actor, req)
}

func (s *Service) TestLibTV(actor *model.User, projectUUID string) error {
	return s.authDomain().TestLibTV(actor, projectUUID)
}

func (s *Service) ImportLibTV(userID, canvasProjectID, projectUUID string) (*LibTVImportResult, error) {
	return s.authDomain().ImportLibTV(userID, canvasProjectID, projectUUID)
}

func (s *Service) StartLibTVOAuth(actor *model.User, req LibTVConnectStartRequest) (*LibTVConnectStartResult, error) {
	return s.authDomain().StartLibTVOAuth(actor, req)
}

func (s *Service) CompleteLibTVOAuth(actor *model.User, req LibTVConnectCompleteRequest) (*PublicLibTVSetting, error) {
	return s.authDomain().CompleteLibTVOAuth(actor, req)
}

func (s *Service) CompleteLibTVOAuthCallback(code, state, errorCode, errorDescription string) (string, int, error) {
	return s.authDomain().CompleteLibTVOAuthCallback(code, state, errorCode, errorDescription)
}

func (s *Service) DisconnectLibTV(actor *model.User) (*PublicLibTVSetting, error) {
	return s.authDomain().DisconnectLibTV(actor)
}

func (s *Service) ImportTapNow(userID, canvasProjectID, shareID string) (*TapNowImportResult, error) {
	return s.authDomain().ImportTapNow(userID, canvasProjectID, shareID)
}

func (s *Service) ImportJimeng(userID, canvasProjectID, projectID string) (*JimengImportResult, error) {
	return s.authDomain().ImportJimeng(userID, canvasProjectID, projectID)
}

func (s *Service) ResolveJimengMedia(userID, canvasProjectID, projectID string, resourceIDs []string) ([]JimengResolvedMedia, error) {
	return s.authDomain().ResolveJimengMedia(userID, canvasProjectID, projectID, resourceIDs)
}

func hashPassword(password string) (string, error) {
	return auth.HashPassword(password)
}

func normalizeUsername(value string) string {
	return auth.NormalizeUsername(value)
}

func normalizeEmail(value string) string {
	return auth.NormalizeEmail(value)
}

func normalizeDisplayName(value string, fallback string) string {
	return auth.NormalizeDisplayName(value, fallback)
}

func validateUsername(value string) error {
	return auth.ValidateUsername(value)
}

func validatePassword(value string) error {
	return auth.ValidatePassword(value)
}

func validateEmail(value string) error {
	return auth.ValidateEmail(value)
}

func hashToken(token string) string {
	return auth.HashToken(token)
}

func randomToken() string {
	return auth.RandomToken()
}

func (s *Service) AdminEmailLogs(actor *model.User, query EmailLogQuery, page, pageSize int) (*EmailLogPage, error) {
	return s.authDomain().AdminEmailLogs(actor, query, page, pageSize)
}

func (s *Service) SendTestEmail(actor *model.User, recipient string) error {
	return s.authDomain().SendTestEmail(actor, recipient)
}
