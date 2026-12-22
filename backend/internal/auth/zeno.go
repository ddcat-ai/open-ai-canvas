package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
)

const ZenoProvider = "zeno"

type ZenoOAuthConfig struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	RechargeURL  string
}

type ZenoOAuthUser struct {
	ID       int64   `json:"id"`
	Email    string  `json:"email"`
	Username string  `json:"username"`
	Balance  float64 `json:"balance"`
	Status   string  `json:"status"`
	Role     string  `json:"role"`
}

type ZenoLoginResult struct {
	Callback *OAuthCallbackResult
	UserID   string
	ZenoUser ZenoOAuthUser
	Keys     map[string]string
}

func ReadZenoOAuthConfig() ZenoOAuthConfig {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_ZENO_OAUTH_BASE_URL")), "/")
	recharge := strings.TrimSpace(os.Getenv("CANVAS_ZENO_RECHARGE_URL"))
	if recharge == "" && base != "" {
		recharge = base + "/purchase"
	}
	return ZenoOAuthConfig{
		BaseURL:      base,
		ClientID:     strings.TrimSpace(os.Getenv("CANVAS_ZENO_OAUTH_CLIENT_ID")),
		ClientSecret: strings.TrimSpace(os.Getenv("CANVAS_ZENO_OAUTH_CLIENT_SECRET")),
		RedirectURL:  strings.TrimSpace(os.Getenv("CANVAS_ZENO_OAUTH_REDIRECT_URL")),
		RechargeURL:  recharge,
	}
}

func (cfg ZenoOAuthConfig) Enabled() bool {
	return cfg.ClientID != "" &&
		cfg.ClientSecret != "" &&
		validZenoURL(cfg.BaseURL) &&
		validZenoURL(cfg.RedirectURL)
}

func validZenoURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

func ZenoOAuthEnabled() bool {
	return ReadZenoOAuthConfig().Enabled()
}

func zenoHTTPClient() *http.Client {
	client := outbound.OutboundHTTPClient(15 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func (s *Service) BeginZenoLogin(next string) (target, state string, err error) {
	cfg := ReadZenoOAuthConfig()
	if !cfg.Enabled() {
		return "", "", kernel.Forbidden("Zeno 授权登录尚未配置")
	}
	count, err := s.repo.UserCount()
	if err != nil {
		return "", "", err
	}
	if count == 0 {
		return "", "", kernel.Forbidden("请先创建本地管理员账号，再开放 Zeno 授权登录")
	}
	state = RandomToken()
	record := model.OAuthState{
		ID:            kernel.NewID(),
		Provider:      ZenoProvider,
		StateHash:     HashToken(state),
		NextPath:      safeOAuthNext(next),
		AcceptedTerms: true,
		ExpiresAt:     time.Now().Add(10 * time.Minute),
	}
	if err := s.repo.CreateOAuthState(&record); err != nil {
		return "", "", err
	}
	authorizeURL, err := url.Parse(cfg.BaseURL + "/ext/oauth/authorize")
	if err != nil {
		return "", "", kernel.NewAppError(http.StatusBadGateway, "Zeno 授权地址无效")
	}
	q := authorizeURL.Query()
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURL)
	q.Set("state", state)
	authorizeURL.RawQuery = q.Encode()
	return authorizeURL.String(), state, nil
}

func (s *Service) CompleteZenoLogin(ctx context.Context, stateValue, code string, login LoginContext) (result *ZenoLoginResult, err error) {
	event := NewLoginLog(ZenoProvider, "login", login)
	defer func() {
		if err != nil {
			err = s.recordLoginFailure(event, err)
		}
	}()
	if stateValue == "" || code == "" {
		return nil, kernel.BadAuthRequest("Zeno 授权回调缺少必要参数")
	}
	cfg := ReadZenoOAuthConfig()
	if !cfg.Enabled() {
		return nil, kernel.Forbidden("Zeno 授权登录尚未配置")
	}
	state, err := s.repo.ConsumeOAuthState(ZenoProvider, HashToken(stateValue))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.BadAuthRequest("Zeno 授权状态无效或已过期，请重试")
	}
	if err != nil {
		return nil, err
	}

	exchangeURL := cfg.BaseURL + "/ext-api/oauth/exchange"
	if _, err := outbound.ValidateOutboundURL(exchangeURL); err != nil {
		return nil, kernel.NewAppError(http.StatusBadGateway, "Zeno 授权端点地址受限")
	}

	reqBody, err := json.Marshal(map[string]string{
		"client_id":     cfg.ClientID,
		"client_secret": cfg.ClientSecret,
		"code":          code,
		"redirect_uri":  cfg.RedirectURL,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, exchangeURL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-OAuth-Client-Id", cfg.ClientID)
	req.Header.Set("X-OAuth-Client-Secret", cfg.ClientSecret)

	resp, err := zenoHTTPClient().Do(req)
	if err != nil {
		return nil, kernel.NewAppError(http.StatusBadGateway, "无法连接 Zeno 授权服务，请稍后重试")
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, kernel.NewAppError(http.StatusBadGateway, "读取 Zeno 授权响应失败")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, kernel.NewAppError(http.StatusBadGateway, "Zeno 授权码校验失败或已过期，请重试")
	}

	var envelope struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			User ZenoOAuthUser     `json:"user"`
			Keys map[string]string `json:"keys"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Code != 0 || envelope.Data.User.ID <= 0 {
		return nil, kernel.NewAppError(http.StatusBadGateway, "Zeno 授权响应格式无效")
	}
	zenoUser := envelope.Data.User
	if !strings.EqualFold(strings.TrimSpace(zenoUser.Status), "active") {
		return nil, kernel.Forbidden("当前 Zeno 账号状态异常，无法登录")
	}
	if len(envelope.Data.Keys) == 0 {
		return nil, kernel.NewAppError(http.StatusBadGateway, "未能从 Zeno 同步模型密钥，请重试")
	}

	subject := strconv.FormatInt(zenoUser.ID, 10)
	normalizedEmail := NormalizeEmail(zenoUser.Email)
	preferredUsername := strings.TrimSpace(zenoUser.Username)
	if preferredUsername == "" && normalizedEmail != "" {
		preferredUsername = strings.Split(normalizedEmail, "@")[0]
	}
	displayName := preferredUsername
	if displayName == "" {
		displayName = "zeno_" + subject
	}

	user, err := s.resolveOrCreateZenoUser(event, subject, preferredUsername, displayName, normalizedEmail)
	if err != nil {
		return nil, err
	}
	loginLogUser(event, user)
	if user.Status != model.UserStatusActive {
		return nil, kernel.Forbidden("该账号已被禁用")
	}
	now := time.Now()
	user.LastLoginAt = &now
	user.UpdatedAt = now
	if err := s.repo.UpdateUserLoginTime(user.ID, now); err != nil {
		return nil, err
	}
	session, err := s.createAuthSession(user, event)
	if err != nil {
		return nil, err
	}
	return &ZenoLoginResult{
		Callback: &OAuthCallbackResult{Session: session, Next: safeOAuthNext(state.NextPath)},
		UserID:   user.ID,
		ZenoUser: zenoUser,
		Keys:     envelope.Data.Keys,
	}, nil
}

func (s *Service) resolveOrCreateZenoUser(event *model.LoginLog, subject, username, displayName, normalizedEmail string) (*model.User, error) {
	identity, err := s.repo.UserIdentity(ZenoProvider, subject)
	if err == nil {
		user, uErr := s.repo.User(identity.UserID)
		if uErr != nil {
			return nil, uErr
		}
		identity.ProviderUsername = username
		identity.UpdatedAt = time.Now()
		if saveErr := s.repo.Save(identity); saveErr != nil {
			return nil, saveErr
		}
		return user, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// If an existing verified account (or admin) already shares the same email on 影绘,
	// bind this Zeno identity to it so the user preserves existing canvases & role.
	if normalizedEmail != "" && ValidateEmail(normalizedEmail) == nil {
		existing, eErr := s.repo.UserByEmail(normalizedEmail)
		if eErr == nil && existing != nil && (existing.EmailVerifiedAt != nil || existing.Role == model.UserRoleAdmin) {
			link := &model.UserIdentity{
				ID:               kernel.NewID(),
				UserID:           existing.ID,
				Provider:         ZenoProvider,
				Subject:          subject,
				ProviderUsername: username,
			}
			if saveErr := s.repo.Save(link); saveErr != nil {
				return nil, saveErr
			}
			return existing, nil
		} else if eErr != nil && !errors.Is(eErr, gorm.ErrRecordNotFound) {
			return nil, eErr
		}
	}

	event.Source = "registration"
	profile := oauthProfile{
		provider: ZenoProvider,
		subject:  subject,
		username: username,
		name:     displayName,
		email:    normalizedEmail,
	}
	user, newIdentity, err := s.newOAuthUser(profile)
	if err != nil {
		return nil, err
	}
	if user.Email != "" {
		now := time.Now()
		user.EmailVerifiedAt = &now
	}
	if err := s.repo.CreateOAuthUser(user, newIdentity); err != nil {
		return nil, err
	}
	return user, nil
}
