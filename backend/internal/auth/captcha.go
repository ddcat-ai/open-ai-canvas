package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"

	"gorm.io/gorm"
)

// Keep the existing storage key so enabling another provider preserves saved
// Turnstile credentials without a database migration.
const captchaSettingKey = "turnstile"

const captchaVerifyTimeout = 5 * time.Second

type CaptchaProvider string

const (
	CaptchaNone      CaptchaProvider = "none"
	CaptchaTurnstile CaptchaProvider = "turnstile"
	CaptchaGeetest   CaptchaProvider = "geetest"
)

type CaptchaProof struct {
	TurnstileToken string        `json:"turnstileToken,omitempty"`
	Geetest        *GeetestProof `json:"geetest,omitempty"`
}

type EmailCodeRequest struct {
	CaptchaProof
	Context  context.Context `json:"-"`
	RemoteIP string          `json:"-"`
	Email    string          `json:"email"`
}

type CaptchaSettingRequest struct {
	Provider   CaptchaProvider `json:"provider"`
	SiteKey    string          `json:"siteKey"`
	SecretKey  string          `json:"secretKey"`
	CaptchaID  string          `json:"captchaId"`
	CaptchaKey string          `json:"captchaKey"`
}

type PublicCaptchaConfig struct {
	Provider  CaptchaProvider `json:"provider"`
	SiteKey   string          `json:"siteKey,omitempty"`
	CaptchaID string          `json:"captchaId,omitempty"`
}

type PublicCaptchaSetting struct {
	Provider      CaptchaProvider `json:"provider"`
	SiteKey       string          `json:"siteKey"`
	HasSecretKey  bool            `json:"hasSecretKey"`
	CaptchaID     string          `json:"captchaId"`
	HasCaptchaKey bool            `json:"hasCaptchaKey"`
	UpdatedBy     string          `json:"updatedBy"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

type captchaSettingValue struct {
	Provider   CaptchaProvider `json:"provider"`
	Enabled    *bool           `json:"enabled,omitempty"`
	SiteKey    string          `json:"siteKey"`
	SecretKey  string          `json:"secretKey"`
	CaptchaID  string          `json:"captchaId"`
	CaptchaKey string          `json:"captchaKey"`
}

func (s *Service) AdminCaptchaSetting(actor *model.User) (*PublicCaptchaSetting, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	setting, value, err := s.readCaptchaSetting()
	if err != nil {
		return nil, err
	}
	return publicCaptchaSetting(setting, value), nil
}

func (s *Service) UpdateCaptchaSetting(actor *model.User, req CaptchaSettingRequest) (*PublicCaptchaSetting, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if !validCaptchaProvider(req.Provider) {
		return nil, kernel.BadAuthRequest("请选择有效的人机验证服务")
	}
	current, previous, err := s.readCaptchaSetting()
	if err != nil {
		return nil, err
	}
	next := captchaSettingValue{
		Provider: req.Provider, SiteKey: strings.TrimSpace(req.SiteKey), SecretKey: strings.TrimSpace(req.SecretKey),
		CaptchaID: strings.TrimSpace(req.CaptchaID), CaptchaKey: strings.TrimSpace(req.CaptchaKey),
	}
	if next.SecretKey == "" {
		next.SecretKey = previous.SecretKey
	}
	if next.CaptchaKey == "" {
		next.CaptchaKey = previous.CaptchaKey
	}
	for _, field := range []struct {
		value string
		limit int
		label string
	}{{next.SiteKey, 256, "Turnstile 站点密钥"}, {next.SecretKey, 512, "Turnstile 密钥"}, {next.CaptchaID, 256, "极验验证 ID"}, {next.CaptchaKey, 512, "极验验证密钥"}} {
		if len(field.value) > field.limit || strings.IndexFunc(field.value, unicode.IsControl) >= 0 {
			return nil, kernel.BadAuthRequest(field.label + "无效")
		}
	}
	if next.Provider == CaptchaTurnstile && (next.SiteKey == "" || next.SecretKey == "") {
		return nil, kernel.BadAuthRequest("启用 Turnstile 前请输入站点密钥和密钥")
	}
	if next.Provider == CaptchaGeetest && (next.CaptchaID == "" || next.CaptchaKey == "") {
		return nil, kernel.BadAuthRequest("启用极验前请输入验证 ID 和验证密钥")
	}
	stored := next
	if next.SecretKey != "" {
		if stored.SecretKey, err = s.host.EncryptSecret(next.SecretKey); err != nil {
			return nil, err
		}
	} else {
		stored.SecretKey = ""
	}
	if next.CaptchaKey != "" {
		if stored.CaptchaKey, err = s.host.EncryptSecret(next.CaptchaKey); err != nil {
			return nil, err
		}
	} else {
		stored.CaptchaKey = ""
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	setting := model.SystemSetting{Key: captchaSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.repo.SaveSystemSetting(&setting); err != nil {
		return nil, err
	}
	return publicCaptchaSetting(&setting, next), nil
}

func validCaptchaProvider(provider CaptchaProvider) bool {
	return provider == CaptchaNone || provider == CaptchaTurnstile || provider == CaptchaGeetest
}

func (s *Service) readCaptchaSetting() (*model.SystemSetting, captchaSettingValue, error) {
	setting, err := s.repo.SystemSetting(captchaSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, captchaSettingValue{Provider: CaptchaNone}, nil
	}
	if err != nil {
		return nil, captchaSettingValue{}, err
	}
	var value *captchaSettingValue
	if strings.TrimSpace(setting.ValueJSON) == "" || json.Unmarshal([]byte(setting.ValueJSON), &value) != nil || value == nil {
		return nil, captchaSettingValue{}, errors.New("人机验证配置格式无效")
	}
	// Existing installations only stored enabled; an explicit provider is always
	// authoritative after the first save of the unified settings.
	if value.Provider == "" {
		if value.Enabled == nil {
			return nil, captchaSettingValue{}, errors.New("人机验证服务配置缺失")
		}
		value.Provider = CaptchaNone
		if *value.Enabled {
			value.Provider = CaptchaTurnstile
		}
	}
	value.Enabled = nil
	if !validCaptchaProvider(value.Provider) {
		return nil, captchaSettingValue{}, errors.New("人机验证服务配置无效")
	}
	if value.SecretKey, err = s.host.DecryptSecret(value.SecretKey); err != nil {
		return nil, captchaSettingValue{}, err
	}
	if value.CaptchaKey, err = s.host.DecryptSecret(value.CaptchaKey); err != nil {
		return nil, captchaSettingValue{}, err
	}
	return setting, *value, nil
}

func publicCaptchaSetting(setting *model.SystemSetting, value captchaSettingValue) *PublicCaptchaSetting {
	result := &PublicCaptchaSetting{Provider: value.Provider, SiteKey: value.SiteKey, HasSecretKey: value.SecretKey != "", CaptchaID: value.CaptchaID, HasCaptchaKey: value.CaptchaKey != ""}
	if setting != nil {
		result.UpdatedBy, result.CreatedAt, result.UpdatedAt = setting.UpdatedBy, setting.CreatedAt, setting.UpdatedAt
	}
	return result
}

func (s *Service) publicCaptchaConfig() (PublicCaptchaConfig, error) {
	_, value, err := s.readCaptchaSetting()
	if err != nil {
		return PublicCaptchaConfig{}, err
	}
	result := PublicCaptchaConfig{Provider: value.Provider}
	if value.Provider == CaptchaTurnstile {
		result.SiteKey = value.SiteKey
	}
	if value.Provider == CaptchaGeetest {
		result.CaptchaID = value.CaptchaID
	}
	return result, nil
}

func (s *Service) VerifyCaptcha(ctx context.Context, proof CaptchaProof, remoteIP string) error {
	_, value, err := s.readCaptchaSetting()
	if err != nil {
		return captchaUnavailable(err)
	}
	switch value.Provider {
	case CaptchaNone:
		return nil
	case CaptchaTurnstile:
		if value.SiteKey == "" || value.SecretKey == "" {
			return captchaUnavailable(errors.New("incomplete Turnstile configuration"))
		}
		return s.verifyTurnstile(ctx, value.SecretKey, proof.TurnstileToken, remoteIP)
	case CaptchaGeetest:
		if value.CaptchaID == "" || value.CaptchaKey == "" {
			return captchaUnavailable(errors.New("incomplete Geetest configuration"))
		}
		return s.verifyGeetest(ctx, value.CaptchaID, value.CaptchaKey, proof.Geetest)
	default:
		return captchaUnavailable(errors.New("unknown captcha provider"))
	}
}

func captchaUnavailable(cause error) error {
	return kernel.WrapAppError(503, "人机验证服务暂时不可用，请稍后重试", cause)
}

// Both providers use fixed endpoints. Never follow redirects carrying proofs or
// credentials, and never turn transport failures into a successful verification.
func postCaptchaVerification(ctx context.Context, client *http.Client, endpoint string, form url.Values, result any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, captchaVerifyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return captchaUnavailable(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	configured := *outbound.OutboundHTTPClient(captchaVerifyTimeout)
	if client != nil {
		configured = *client
	}
	configured.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := configured.Do(req)
	if err != nil {
		return captchaUnavailable(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return captchaUnavailable(errors.New("captcha verification returned non-success status"))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return captchaUnavailable(err)
	}
	if len(body) > 1<<20 || json.Unmarshal(body, result) != nil {
		return captchaUnavailable(errors.New("invalid captcha verification response"))
	}
	return nil
}
