package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 系统渠道代理的 API Key 鉴权通道：Authorization: Bearer yck-... 与 session cookie 并存。
// 通道默认关闭；只落库哈希，明文只在签发时返回一次，且不进入日志、错误文案或 URL。

const (
	// apiKeyAuthSettingKey 是 API Key 鉴权配置的 SystemSetting 键。
	apiKeyAuthSettingKey = "system_proxy_api_key_auth"
	// apiKeyUsageSettingPrefix 是「每把 Key 最近使用时间」的 SystemSetting 键前缀。
	// 与授权记录分开存：写使用时间不会覆盖管理面刚写入的吊销结果。
	apiKeyUsageSettingPrefix = "system_proxy_api_key_usage:"
	// APIKeyPrefix 是 API Key 明文前缀。
	APIKeyPrefix = "yck-"
	// apiKeySecretBytes 是随机串字节数，hex 编码后长度翻倍。
	apiKeySecretBytes = 32
	// apiKeyMinSecretLength 与 apiKeyMaxLength 是形状校验边界。
	apiKeyMinSecretLength = 32
	apiKeyMaxLength       = 128
	// apiKeyMaxRateLimitPerMinute 是单把 Key 的每分钟调用上限上限。
	apiKeyMaxRateLimitPerMinute = 10000
	// apiKeyUsageWriteInterval 是同一把 Key 的使用时间落库间隔，避免每次调用都写库。
	apiKeyUsageWriteInterval = time.Minute
)

// errAPIKeyInvalid 是不区分失败原因的固定错误：格式错误、Key 不存在、Key 被停用都返回
// 同一句，避免调用方用错误文案区分「哪个字段错」。
var errAPIKeyInvalid = errors.New("API Key 无效")

// APIKeyAuthGrant 是一条 Key 授权记录；只保存哈希，不保存明文。
type APIKeyAuthGrant struct {
	KeyHash   string `json:"keyHash"`
	UserID    string `json:"userId"`
	Label     string `json:"label,omitempty"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"createdAt,omitempty"`
	// Channels 是这把 Key 可用的系统渠道；为空表示跟随全局渠道开关，不额外收紧。
	Channels []string `json:"channels,omitempty"`
	// RateLimitPerMinute 是这把 Key 自己的每分钟调用上限；0 表示沿用按 user.ID 的既有统一限流。
	RateLimitPerMinute int `json:"rateLimitPerMinute,omitempty"`
}

// APIKeyAuthSetting 是 API Key 鉴权配置。Enabled 与 Channels 缺省都是关闭，
// 因此未配置时 Bearer 头不生效，行为与只认 session cookie 的现状一致。
type APIKeyAuthSetting struct {
	Enabled  bool              `json:"enabled"`
	Channels map[string]bool   `json:"channels,omitempty"`
	Keys     []APIKeyAuthGrant `json:"keys,omitempty"`
}

// AdminAPIKeyItem 是管理面看到的 Key 元数据：只有元数据，没有明文也没有哈希。
type AdminAPIKeyItem struct {
	ID                 string   `json:"id"`
	Label              string   `json:"label"`
	UserID             string   `json:"userId"`
	Channels           []string `json:"channels"`
	Enabled            bool     `json:"enabled"`
	CreatedAt          string   `json:"createdAt"`
	LastUsedAt         string   `json:"lastUsedAt,omitempty"`
	RateLimitPerMinute int      `json:"rateLimitPerMinute"`
}

// AdminAPIKeyList 是管理面看到的渠道 API Key 清单。
type AdminAPIKeyList struct {
	// Enabled 是 API Key 通道的总开关；缺省关闭。
	Enabled bool `json:"enabled"`
	// ChannelEnabled 是渠道级开关（渠道 ID → 是否开启）；缺省关闭。
	ChannelEnabled map[string]bool   `json:"channelEnabled"`
	Keys           []AdminAPIKeyItem `json:"keys"`
}

// AdminAPIKeyIssued 是签发结果：明文只在这里出现一次。
type AdminAPIKeyIssued struct {
	// Plaintext 是明文 Key：只在签发响应里出现一次，服务端不再保存。
	Plaintext string          `json:"key"`
	Item      AdminAPIKeyItem `json:"item"`
}

// apiKeyUsageThrottle 记录每把 Key 最近一次落库使用时间的时间点。
var apiKeyUsageThrottle = struct {
	sync.Mutex
	stamps map[string]time.Time
}{stamps: map[string]time.Time{}}

// APIKeyHash 返回 API Key 的存储形态：与 session token 相同的 sha256 + hex。
func APIKeyHash(rawKey string) string { return hashToken(rawKey) }

// NewAPIKey 生成一把新的 API Key。
func NewAPIKey() (string, error) {
	var secret [apiKeySecretBytes]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	return APIKeyPrefix + hex.EncodeToString(secret[:]), nil
}

// apiKeyPublicID 派生管理面用的公开句柄：它由哈希单向派生，既不是明文，也不是存储的哈希本身，
// 不能反推哈希，也不能用于鉴权。历史授权记录没有单独的 ID 字段，用同一套派生保持句柄稳定。
func apiKeyPublicID(keyHash string) string {
	sum := sha256.Sum256([]byte("canvas-system-channel-api-key-id:" + keyHash))
	return "key_" + hex.EncodeToString(sum[:12])
}

// validAPIKeyFormat 只做形状校验：前缀、长度与字符集。空白、超长、缺前缀和空串一律拒绝。
func validAPIKeyFormat(rawKey string) bool {
	if !strings.HasPrefix(rawKey, APIKeyPrefix) || len(rawKey) > apiKeyMaxLength {
		return false
	}
	secret := rawKey[len(APIKeyPrefix):]
	if len(secret) < apiKeyMinSecretLength {
		return false
	}
	for i := 0; i < len(secret); i++ {
		ch := secret[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') {
			return false
		}
	}
	return true
}

func parseAPIKeyAuthSetting(raw string) (APIKeyAuthSetting, error) {
	if strings.TrimSpace(raw) == "" {
		return APIKeyAuthSetting{}, nil
	}
	setting := APIKeyAuthSetting{}
	if err := json.Unmarshal([]byte(raw), &setting); err != nil {
		return APIKeyAuthSetting{}, err
	}
	return setting, nil
}

func encodeAPIKeyAuthSetting(setting APIKeyAuthSetting) (string, error) {
	encoded, err := json.Marshal(setting)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (s *Service) apiKeyAuthSetting() (APIKeyAuthSetting, error) {
	record, err := s.repo.SystemSettingOptional(apiKeyAuthSettingKey)
	if err != nil {
		return APIKeyAuthSetting{}, err
	}
	if record == nil {
		return APIKeyAuthSetting{}, nil
	}
	return parseAPIKeyAuthSetting(record.ValueJSON)
}

func (s *Service) saveAPIKeyAuthSetting(setting APIKeyAuthSetting) error {
	encoded, err := encodeAPIKeyAuthSetting(setting)
	if err != nil {
		return err
	}
	return s.repo.SaveSystemSetting(&model.SystemSetting{Key: apiKeyAuthSettingKey, ValueJSON: encoded})
}

// verifyAPIKeyInSetting 在已解析的配置里校验一把 Key。
// 全量遍历加常量时间比较，不提前返回，避免用响应时间区分「Key 不存在」和「Key 被停用」。
func verifyAPIKeyInSetting(setting APIKeyAuthSetting, rawKey string) (APIKeyAuthGrant, bool, error) {
	if !setting.Enabled {
		// 通道关闭时不校验任何 Key，避免成为「Key 是否存在」的判定口。
		return APIKeyAuthGrant{}, false, nil
	}
	if !validAPIKeyFormat(rawKey) {
		return APIKeyAuthGrant{}, false, errAPIKeyInvalid
	}
	candidate := APIKeyHash(rawKey)
	matched := APIKeyAuthGrant{}
	authorized := 0
	for _, grant := range setting.Keys {
		if subtle.ConstantTimeCompare([]byte(grant.KeyHash), []byte(candidate)) != 1 {
			continue
		}
		matched = grant
		if grant.Enabled && strings.TrimSpace(grant.UserID) != "" {
			authorized = 1
		}
	}
	if authorized != 1 {
		return APIKeyAuthGrant{}, false, errAPIKeyInvalid
	}
	return matched, true, nil
}

// VerifyAPIKey 校验一把 API Key。enabled 表示 API Key 通道是否开启；
// 通道关闭时直接返回 enabled=false 且不校验 Key。
func (s *Service) VerifyAPIKey(rawKey string) (userID string, enabled bool, err error) {
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return "", false, err
	}
	grant, ok, err := verifyAPIKeyInSetting(setting, rawKey)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}
	return grant.UserID, true, nil
}

// apiKeyAuthChannelEnabled 在已解析的配置里判断某个渠道是否开启。
// 总开关与渠道位都必须显式打开，缺配置即失败关闭。
func apiKeyAuthChannelEnabled(setting APIKeyAuthSetting, channelID string) bool {
	if !setting.Enabled {
		return false
	}
	return setting.Channels[strings.TrimSpace(channelID)]
}

// APIKeyAuthChannelEnabled 判断某个系统渠道是否开启 API Key 鉴权。
func (s *Service) APIKeyAuthChannelEnabled(channelID string) bool {
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return false
	}
	return apiKeyAuthChannelEnabled(setting, channelID)
}

// apiKeyGrantAllowsChannel 判断这把 Key 是否绑定了本次渠道。
// 没绑定渠道的 Key 跟随全局渠道开关，不额外收紧。
func apiKeyGrantAllowsChannel(grant APIKeyAuthGrant, channelID string) bool {
	if len(grant.Channels) == 0 {
		return true
	}
	channelID = strings.TrimSpace(channelID)
	for _, bound := range grant.Channels {
		if strings.TrimSpace(bound) == channelID {
			return true
		}
	}
	return false
}

// APIKeyAuthUser 按 API Key 解析系统渠道代理的调用者。
// 业务判定都在这一层：Key 必须有效、未吊销、绑定本次渠道，且没有超过这把 Key 自己的调用频次上限；
// 账号必须处于启用状态。通道总开关与渠道位由既有判定负责，默认关闭语义不变。
func (s *Service) APIKeyAuthUser(ctx context.Context, rawKey string, channelID string) (*model.User, error) {
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return nil, err
	}
	grant, authorized, err := verifyAPIKeyInSetting(setting, rawKey)
	if err != nil {
		return nil, err
	}
	if !authorized {
		return nil, errAPIKeyInvalid
	}
	if !apiKeyGrantAllowsChannel(grant, channelID) {
		return nil, errAPIKeyInvalid
	}
	if grant.RateLimitPerMinute > 0 {
		allowed, err := s.AllowRequest(ctx, "system-proxy-api-key:"+apiKeyPublicID(grant.KeyHash), grant.RateLimitPerMinute, time.Minute)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, RateLimited("该 API Key 的调用频次已达上限")
		}
	}
	user, err := s.repo.User(grant.UserID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errAPIKeyInvalid
		}
		return nil, err
	}
	if user.Status != model.UserStatusActive {
		return nil, Forbidden("该账号已被禁用")
	}
	s.recordAPIKeyUsage(grant)
	return user, nil
}

// recordAPIKeyUsage 记录一把 Key 的最近使用时间。
// 与授权记录分开存，写使用时间不会覆盖管理面刚写入的吊销结果；写失败不影响鉴权结果。
func (s *Service) recordAPIKeyUsage(grant APIKeyAuthGrant) {
	id := apiKeyPublicID(grant.KeyHash)
	now := time.Now().UTC()
	apiKeyUsageThrottle.Lock()
	if stamp, ok := apiKeyUsageThrottle.stamps[id]; ok && now.Sub(stamp) < apiKeyUsageWriteInterval {
		apiKeyUsageThrottle.Unlock()
		return
	}
	apiKeyUsageThrottle.stamps[id] = now
	apiKeyUsageThrottle.Unlock()
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: apiKeyUsageSettingPrefix + id, ValueJSON: now.Format(time.RFC3339)}); err != nil {
		apiKeyUsageThrottle.Lock()
		delete(apiKeyUsageThrottle.stamps, id)
		apiKeyUsageThrottle.Unlock()
	}
}

// apiKeyUsageTimes 读取每把 Key 的最近使用时间。
func (s *Service) apiKeyUsageTimes() (map[string]string, error) {
	records, err := s.repo.SystemSettingsWithPrefix(apiKeyUsageSettingPrefix, 500)
	if err != nil {
		return nil, err
	}
	times := make(map[string]string, len(records))
	for _, record := range records {
		id := strings.TrimPrefix(record.Key, apiKeyUsageSettingPrefix)
		if id == "" {
			continue
		}
		times[id] = record.ValueJSON
	}
	return times, nil
}

// adminAPIKeyItem 把一条授权记录投影成管理面视图：只保留元数据，不带明文与哈希。
func adminAPIKeyItem(grant APIKeyAuthGrant, lastUsedAt string) AdminAPIKeyItem {
	channels := make([]string, 0, len(grant.Channels))
	for _, channelID := range grant.Channels {
		if trimmed := strings.TrimSpace(channelID); trimmed != "" {
			channels = append(channels, trimmed)
		}
	}
	return AdminAPIKeyItem{
		ID:                 apiKeyPublicID(grant.KeyHash),
		Label:              strings.TrimSpace(grant.Label),
		UserID:             grant.UserID,
		Channels:           channels,
		Enabled:            grant.Enabled,
		CreatedAt:          grant.CreatedAt,
		LastUsedAt:         lastUsedAt,
		RateLimitPerMinute: grant.RateLimitPerMinute,
	}
}

// AdminListAPIKeys 返回管理面视角的渠道 API Key 清单：只有元数据，没有明文与哈希。
func (s *Service) AdminListAPIKeys(actor *model.User) (*AdminAPIKeyList, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return nil, err
	}
	usage, err := s.apiKeyUsageTimes()
	if err != nil {
		return nil, err
	}
	channelEnabled := make(map[string]bool, len(setting.Channels))
	for channelID, enabled := range setting.Channels {
		channelEnabled[channelID] = enabled
	}
	items := make([]AdminAPIKeyItem, 0, len(setting.Keys))
	for _, grant := range setting.Keys {
		items = append(items, adminAPIKeyItem(grant, usage[apiKeyPublicID(grant.KeyHash)]))
	}
	return &AdminAPIKeyList{Enabled: setting.Enabled, ChannelEnabled: channelEnabled, Keys: items}, nil
}

// AdminIssueAPIKey 为指定用户签发一把渠道 API Key：明文只在本次响应里出现，落库只存哈希。
// 签发不会打开通道：总开关与渠道位仍需单独配置，Bearer 头默认不生效。
func (s *Service) AdminIssueAPIKey(actor *model.User, userID string, label string, channels []string, rateLimitPerMinute int) (*AdminAPIKeyIssued, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, BadAuthRequest("请选择这把 Key 的归属用户")
	}
	if _, err := s.repo.User(userID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("归属用户不存在")
		}
		return nil, err
	}
	boundChannels, err := s.normalizeAPIKeyChannels(channels)
	if err != nil {
		return nil, err
	}
	if rateLimitPerMinute < 0 || rateLimitPerMinute > apiKeyMaxRateLimitPerMinute {
		return nil, BadAuthRequest("调用频次上限超出允许范围")
	}
	rawKey, err := NewAPIKey()
	if err != nil {
		return nil, err
	}
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return nil, err
	}
	grant := APIKeyAuthGrant{
		KeyHash:            APIKeyHash(rawKey),
		UserID:             userID,
		Label:              strings.TrimSpace(label),
		Enabled:            true,
		CreatedAt:          time.Now().UTC().Format(time.RFC3339),
		Channels:           boundChannels,
		RateLimitPerMinute: rateLimitPerMinute,
	}
	setting.Keys = append(setting.Keys, grant)
	if err := s.saveAPIKeyAuthSetting(setting); err != nil {
		return nil, err
	}
	// 审计载荷只放归属与绑定渠道，不放明文与哈希。
	if err := s.appendAdminAudit(actor, "apikey.issue", "apikey", apiKeyPublicID(grant.KeyHash), "签发渠道 API Key："+strings.TrimSpace(label), map[string]any{"userId": userID, "channels": boundChannels}); err != nil {
		return nil, err
	}
	return &AdminAPIKeyIssued{Plaintext: rawKey, Item: adminAPIKeyItem(grant, "")}, nil
}

// AdminSetAPIKeyAuthEnabled 设置 API Key 通道的总开关。
// 缺省仍是关闭：不显式打开时 Bearer 头不生效，这里只是把「只能改库」变成管理台可操作。
func (s *Service) AdminSetAPIKeyAuthEnabled(actor *model.User, enabled bool) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return err
	}
	if setting.Enabled == enabled {
		return nil
	}
	setting.Enabled = enabled
	if err := s.saveAPIKeyAuthSetting(setting); err != nil {
		return err
	}
	return s.appendAdminAudit(actor, "apikey.toggle_auth", "system_channel_api_key", apiKeyAuthSettingKey, "调整 API Key 通道总开关", map[string]any{"enabled": enabled})
}

// AdminSetAPIKeyChannelEnabled 设置某个系统渠道的 API Key 通道开关。
// 渠道位缺省关闭：总开关与渠道位都打开时，这把 Key 才能在该渠道上生效。
func (s *Service) AdminSetAPIKeyChannelEnabled(actor *model.User, channelID string, enabled bool) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return BadAuthRequest("缺少渠道 ID")
	}
	if _, err := s.repo.AdminSystemChannel(channelID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return NotFound("系统渠道不存在")
		}
		return err
	}
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return err
	}
	if setting.Channels == nil {
		setting.Channels = map[string]bool{}
	}
	if setting.Channels[channelID] == enabled {
		return nil
	}
	setting.Channels[channelID] = enabled
	if err := s.saveAPIKeyAuthSetting(setting); err != nil {
		return err
	}
	return s.appendAdminAudit(actor, "apikey.toggle_channel", "channel", channelID, "调整系统渠道 API Key 通道开关", map[string]any{"enabled": enabled})
}

// AdminRevokeAPIKey 吊销一把渠道 API Key：置为不可用并写审计。已吊销的 Key 幂等返回。
func (s *Service) AdminRevokeAPIKey(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return BadAuthRequest("缺少 Key 标识")
	}
	setting, err := s.apiKeyAuthSetting()
	if err != nil {
		return err
	}
	index := -1
	for i, grant := range setting.Keys {
		if apiKeyPublicID(grant.KeyHash) == id {
			index = i
			break
		}
	}
	if index < 0 {
		return NotFound("渠道 API Key 不存在")
	}
	grant := setting.Keys[index]
	if !grant.Enabled {
		return nil
	}
	setting.Keys[index].Enabled = false
	if err := s.saveAPIKeyAuthSetting(setting); err != nil {
		return err
	}
	// 审计载荷只放归属用户，不放明文与哈希。
	return s.appendAdminAudit(actor, "apikey.revoke", "apikey", id, "吊销渠道 API Key："+strings.TrimSpace(grant.Label), map[string]any{"userId": grant.UserID})
}

// normalizeAPIKeyChannels 归一化 Key 的绑定渠道：去空去重，并确认渠道是系统渠道。
func (s *Service) normalizeAPIKeyChannels(channels []string) ([]string, error) {
	bound := make([]string, 0, len(channels))
	seen := map[string]bool{}
	for _, channelID := range channels {
		channelID = strings.TrimSpace(channelID)
		if channelID == "" || seen[channelID] {
			continue
		}
		if _, err := s.repo.AdminSystemChannel(channelID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, BadAuthRequest("绑定的系统渠道不存在：" + channelID)
			}
			return nil, err
		}
		seen[channelID] = true
		bound = append(bound, channelID)
	}
	return bound, nil
}
