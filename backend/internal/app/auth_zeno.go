package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/repository"
)

const zenoBalanceCacheTTL = 5 * time.Second

type zenoBalanceCacheEntry struct {
	balance   float64
	expiresAt time.Time
}

func (s *Service) BeginZenoLogin(next string) (target, state string, err error) {
	return s.authDomain().BeginZenoLogin(next)
}

func (s *Service) CompleteZenoLogin(ctx context.Context, stateValue, code string, login LoginContext) (*auth.OAuthCallbackResult, error) {
	res, err := s.authDomain().CompleteZenoLogin(ctx, stateValue, code, login)
	if err != nil {
		return nil, err
	}
	if err := s.saveUserZenoBinding(res.UserID, res.ZenoUser, res.Keys); err != nil {
		return nil, fmt.Errorf("保存 Zeno 密钥绑定失败：%w", err)
	}
	s.setZenoBalanceCache(res.ZenoUser.ID, res.ZenoUser.Balance)
	return res.Callback, nil
}

func (s *Service) saveUserZenoBinding(userID string, zenoUser auth.ZenoOAuthUser, keys map[string]string) error {
	rawKeys, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	cipher, err := s.encryptSettingSecret(string(rawKeys))
	if err != nil {
		return err
	}
	now := time.Now()
	binding := &model.UserZenoBinding{
		UserID:            userID,
		ZenoUserID:        zenoUser.ID,
		ZenoEmail:         strings.TrimSpace(zenoUser.Email),
		ZenoUsername:      strings.TrimSpace(zenoUser.Username),
		EncryptedKeysJSON: cipher,
		LastSyncedAt:      now,
		UpdatedAt:         now,
	}
	return s.repo.UpsertUserZenoBinding(binding)
}

func (s *Service) decodeUserZenoKeys(binding *model.UserZenoBinding) (map[string]string, error) {
	if binding == nil || strings.TrimSpace(binding.EncryptedKeysJSON) == "" {
		return nil, nil
	}
	plain, err := s.decryptSettingSecret(binding.EncryptedKeysJSON)
	if err != nil {
		return nil, err
	}
	var keys map[string]string
	if err := json.Unmarshal([]byte(plain), &keys); err != nil {
		return nil, err
	}
	return keys, nil
}

// isZenoSystemChannel returns true if the channel points to Zeno's API gateway.
func isZenoSystemChannel(channel *model.ModelChannel) bool {
	if channel == nil {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(channel.BaseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "api.zeno8ai.com" || host == "zeno8ai.com" || strings.HasSuffix(host, ".zeno8ai.com")
}

// zenoGroupForChannel maps a Zeno system channel in 影绘 to its Zeno Sub2API group name.
func zenoGroupForChannel(channel *model.ModelChannel) string {
	if !isZenoSystemChannel(channel) {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(channel.Name))
	switch {
	case strings.Contains(name, "claude") && (strings.Contains(name, "特惠") || strings.Contains(name, "kiro")):
		return "claude-kiro"
	case strings.Contains(name, "claude"):
		return "Claude"
	case strings.Contains(name, "gpt"):
		return "GPT"
	case strings.Contains(name, "gemini"):
		return "Gemini"
	case strings.Contains(name, "grok"):
		return "Grok"
	case strings.Contains(name, "image") || strings.Contains(name, "生图") || strings.Contains(name, "图片"):
		return "Image"
	case strings.Contains(name, "video") || strings.Contains(name, "视频"):
		return "Video"
	}
	// Fallback by API format if admin renamed the channel without keeping keywords
	switch strings.ToLower(strings.TrimSpace(channel.APIFormat)) {
	case "claude":
		return "claude-kiro"
	case "gemini":
		return "Gemini"
	}
	return ""
}

// resolveUserZenoAPIKey returns the user's own Zeno group API key if they have an active
// Zeno OAuth binding and the target channel is a Zeno system channel.
func (s *Service) resolveUserZenoAPIKey(userID string, channel *model.ModelChannel) (apiKey string, bound bool, err error) {
	userID = strings.TrimSpace(userID)
	if userID == "" || channel == nil {
		return "", false, nil
	}
	group := zenoGroupForChannel(channel)
	if group == "" {
		return "", false, nil
	}
	binding, err := s.repo.UserZenoBinding(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	keys, err := s.decodeUserZenoKeys(binding)
	if err != nil {
		return "", true, fmt.Errorf("解密用户 Zeno 密钥失败：%w", err)
	}
	if key := strings.TrimSpace(keys[group]); key != "" {
		return key, true, nil
	}
	// Fallback: if Claude full channel is requested and missing, try claude-kiro
	if group == "Claude" {
		if key := strings.TrimSpace(keys["claude-kiro"]); key != "" {
			return key, true, nil
		}
	}
	// Try one live sync from Zeno in case a new group was added after the user's last login
	if refreshed, syncErr := s.syncUserZenoKeys(context.Background(), binding); syncErr == nil {
		if key := strings.TrimSpace(refreshed[group]); key != "" {
			return key, true, nil
		}
	}
	return "", true, fmt.Errorf("未找到该模型分组（%s）对应的 Zeno 密钥，请重新使用 Zeno 授权登录", group)
}

// userUsesOwnZenoBilling reports whether the given user should bypass 影绘 credit
// reservation/deduction for a channel because their own Zeno API key pays Zeno directly.
func (s *Service) userUsesOwnZenoBilling(userID string, channelID string) (bool, error) {
	userID = strings.TrimSpace(userID)
	channelID = strings.TrimSpace(channelID)
	if userID == "" || channelID == "" {
		return false, nil
	}
	channel, err := s.SystemChannel(channelID)
	if err != nil {
		return false, nil
	}
	group := zenoGroupForChannel(channel)
	if group == "" {
		return false, nil
	}
	binding, err := s.repo.UserZenoBinding(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	keys, err := s.decodeUserZenoKeys(binding)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(keys[group]) != "" {
		return true, nil
	}
	if group == "Claude" && strings.TrimSpace(keys["claude-kiro"]) != "" {
		return true, nil
	}
	return false, nil
}

// ResolveSystemChannelForUser clones a system channel and substitutes the user's
// encrypted Zeno group key when the user is linked via Zeno SSO.
func (s *Service) ResolveSystemChannelForUser(userID string, channel *model.ModelChannel) (*model.ModelChannel, error) {
	if channel == nil {
		return nil, nil
	}
	apiKey, bound, err := s.resolveUserZenoAPIKey(userID, channel)
	if err != nil {
		return nil, err
	}
	if !bound || apiKey == "" {
		return channel, nil
	}
	cloned := *channel
	cloned.APIKey = apiKey
	return &cloned, nil
}

func (s *Service) setZenoBalanceCache(zenoUserID int64, balance float64) {
	if zenoUserID <= 0 {
		return
	}
	s.zenoBalanceMu.Lock()
	defer s.zenoBalanceMu.Unlock()
	if s.zenoBalanceCache == nil {
		s.zenoBalanceCache = make(map[int64]zenoBalanceCacheEntry)
	}
	s.zenoBalanceCache[zenoUserID] = zenoBalanceCacheEntry{
		balance:   balance,
		expiresAt: time.Now().Add(zenoBalanceCacheTTL),
	}
}

func (s *Service) fetchZenoLiveBalance(ctx context.Context, zenoUserID int64) (float64, bool) {
	if zenoUserID <= 0 {
		return 0, false
	}
	now := time.Now()
	s.zenoBalanceMu.Lock()
	cached, hasCached := s.zenoBalanceCache[zenoUserID]
	s.zenoBalanceMu.Unlock()
	if hasCached && now.Before(cached.expiresAt) {
		return cached.balance, true
	}

	cfg := auth.ReadZenoOAuthConfig()
	if !cfg.Enabled() {
		if hasCached {
			return cached.balance, true
		}
		return 0, false
	}

	endpoint := cfg.BaseURL + "/ext-api/oauth/balance?user_id=" + strconv.FormatInt(zenoUserID, 10)
	if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
		if hasCached {
			return cached.balance, true
		}
		return 0, false
	}

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		if hasCached {
			return cached.balance, true
		}
		return 0, false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-OAuth-Client-Id", cfg.ClientID)
	req.Header.Set("X-OAuth-Client-Secret", cfg.ClientSecret)

	client := outbound.OutboundHTTPClient(5 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[zeno-oauth] fetch balance failed for zeno_user_id=%d: %v", zenoUserID, err)
		if hasCached {
			return cached.balance, true
		}
		return 0, false
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil || resp.StatusCode != http.StatusOK {
		if hasCached {
			return cached.balance, true
		}
		return 0, false
	}

	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Balance float64 `json:"balance"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Code != 0 {
		if hasCached {
			return cached.balance, true
		}
		return 0, false
	}
	s.setZenoBalanceCache(zenoUserID, envelope.Data.Balance)
	return envelope.Data.Balance, true
}

func (s *Service) syncUserZenoKeys(ctx context.Context, binding *model.UserZenoBinding) (map[string]string, error) {
	if binding == nil || binding.ZenoUserID <= 0 {
		return nil, errors.New("missing zeno binding")
	}
	cfg := auth.ReadZenoOAuthConfig()
	if !cfg.Enabled() {
		return nil, errors.New("zeno oauth not configured")
	}
	endpoint := cfg.BaseURL + "/ext-api/oauth/sync-keys"
	if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]int64{"user_id": binding.ZenoUserID})
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OAuth-Client-Id", cfg.ClientID)
	req.Header.Set("X-OAuth-Client-Secret", cfg.ClientSecret)

	client := outbound.OutboundHTTPClient(8 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sync-keys http %d", resp.StatusCode)
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			User auth.ZenoOAuthUser `json:"user"`
			Keys map[string]string  `json:"keys"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Code != 0 || len(envelope.Data.Keys) == 0 {
		return nil, errors.New("invalid sync-keys response")
	}
	if err := s.saveUserZenoBinding(binding.UserID, envelope.Data.User, envelope.Data.Keys); err != nil {
		return nil, err
	}
	return envelope.Data.Keys, nil
}

func zenoBalanceMicrocredits(balance float64) int64 {
	if math.IsNaN(balance) || math.IsInf(balance, 0) || balance <= 0 {
		return 0
	}
	return int64(math.Round(balance * float64(CreditScale)))
}

func (s *Service) applyZenoWalletOverlay(userID string, summary *WalletHistorySummary) {
	if summary == nil || strings.TrimSpace(userID) == "" {
		return
	}
	binding, err := s.repo.UserZenoBinding(userID)
	if err != nil || binding == nil {
		return
	}
	cfg := auth.ReadZenoOAuthConfig()
	summary.ZenoManaged = true
	summary.ZenoEmail = binding.ZenoEmail
	summary.ZenoRechargeURL = cfg.RechargeURL
	if balance, ok := s.fetchZenoLiveBalance(context.Background(), binding.ZenoUserID); ok {
		summary.Account.AvailableMicrocredits = zenoBalanceMicrocredits(balance)
		summary.Account.ReservedMicrocredits = 0
		summary.Account.ImageAvailableMicrocredits = 0
		summary.Account.ImageReservedMicrocredits = 0
		summary.Account.VideoAvailableMicrocredits = 0
		summary.Account.VideoReservedMicrocredits = 0
	}
}

func (s *Service) applyZenoSpaceOverviewOverlay(userID string, overview *repository.SpaceCreditOverview) {
	if overview == nil || strings.TrimSpace(userID) == "" {
		return
	}
	binding, err := s.repo.UserZenoBinding(userID)
	if err != nil || binding == nil {
		return
	}
	cfg := auth.ReadZenoOAuthConfig()
	overview.ZenoManaged = true
	overview.ZenoEmail = binding.ZenoEmail
	overview.ZenoRechargeURL = cfg.RechargeURL
	if balance, ok := s.fetchZenoLiveBalance(context.Background(), binding.ZenoUserID); ok {
		overview.Personal.AvailableMicrocredits = zenoBalanceMicrocredits(balance)
		overview.Personal.ReservedMicrocredits = 0
	}
}
