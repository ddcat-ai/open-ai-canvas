package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/mediaparse"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const mediaParseKey = "workbench.media-parse.v1"

type ParsePlatformRule struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Featured bool   `json:"featured"`
	Sort     int    `json:"sort"`
}

type MediaParseSettings struct {
	Enabled     bool                `json:"enabled"`
	Home        bool                `json:"home"`
	Endpoint    string              `json:"endpoint"`
	Billing     bool                `json:"billing"`
	Price       int64               `json:"priceMicrocredits"`
	Timeout     int                 `json:"timeoutSeconds"`
	PerMinute   int                 `json:"perMinute"`
	PerDay      int                 `json:"perDay"`
	QPS         int                 `json:"qps"`
	Concurrency int                 `json:"concurrency"`
	Rules       []ParsePlatformRule `json:"rules"`
}

type MediaParseSettingsRequest struct {
	Settings MediaParseSettings `json:"settings"`
	APIKey   string             `json:"apiKey"`
	ClearKey bool               `json:"clearKey"`
}
type mediaParseStored struct {
	MediaParseSettings
	Secret string `json:"secret,omitempty"`
}

type publicParsePlatform struct {
	mediaparse.Platform
	State    string `json:"state"`
	Featured bool   `json:"featured"`
}
type parsePublic struct {
	Enabled   bool                  `json:"enabled"`
	Home      bool                  `json:"home"`
	Price     int64                 `json:"priceMicrocredits"`
	Platforms []publicParsePlatform `json:"platforms"`
}

func (s *Service) mediaParseSettings() (mediaParseStored, error) {
	row, err := s.repo.SystemSettingOptional(mediaParseKey)
	if err != nil {
		return mediaParseStored{}, err
	}
	cfg := mediaParseStored{MediaParseSettings: MediaParseSettings{
		Home: true, Billing: true, Price: 100000,
		Timeout: 30, PerMinute: 10, PerDay: 100, QPS: 10, Concurrency: 1,
	}}
	if row != nil {
		if err = json.Unmarshal([]byte(row.ValueJSON), &cfg); err != nil {
			return mediaParseStored{}, err
		}
	}
	// 已配置的站点升级后不自动开放新平台。
	for i, p := range mediaparse.Catalog {
		if slices.ContainsFunc(cfg.Rules, func(r ParsePlatformRule) bool { return r.ID == p.ID }) {
			continue
		}
		state := "disabled"
		if row == nil {
			state = "enabled"
		}
		cfg.Rules = append(cfg.Rules, ParsePlatformRule{
			ID: p.ID, State: state, Sort: i + 1,
			Featured: slices.Contains([]string{"douyin", "xiaohongshu", "channels", "kuaishou", "wechat", "bilibili", "jimeng", "kling"}, p.ID),
		})
	}
	return cfg, nil
}

func (s *Service) parsePrice(cfg MediaParseSettings) (int64, error) {
	if cfg.Price < 0 || cfg.Price > 1_000_000_000_000 {
		return 0, NewAppError(503, "解析价格配置异常，请联系管理员")
	}
	if !cfg.Billing || cfg.Price == 0 {
		return 0, nil
	}
	active, err := s.FeatureEnabled(FeatureCredits)
	if !active || err != nil {
		return 0, err
	}
	return cfg.Price, nil
}
func (s *Service) PublicMediaParse() (parsePublic, error) {
	cfg, err := s.mediaParseSettings()
	pub := parsePublic{Platforms: []publicParsePlatform{}}
	if err != nil || !cfg.Enabled {
		return pub, err
	}
	pub.Enabled = true
	pub.Home = cfg.Home
	pub.Price, err = s.parsePrice(cfg.MediaParseSettings)
	if err != nil {
		return parsePublic{}, err
	}
	slices.SortStableFunc(cfg.Rules, func(a, b ParsePlatformRule) int { return a.Sort - b.Sort })
	for _, rule := range cfg.Rules {
		if rule.State == "disabled" {
			continue
		}
		for _, p := range mediaparse.Catalog {
			if p.ID == rule.ID {
				pub.Platforms = append(pub.Platforms, publicParsePlatform{p, rule.State, rule.Featured})
				break
			}
		}
	}
	return pub, nil
}
func (s *Service) AdminMediaParse(actor *model.User) (map[string]any, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	cfg, err := s.mediaParseSettings()
	if err != nil {
		return nil, err
	}
	credits, err := s.FeatureEnabled(FeatureCredits)
	if err != nil {
		return nil, err
	}
	return map[string]any{"settings": cfg.MediaParseSettings, "hasKey": cfg.Secret != "", "platforms": mediaparse.Catalog, "creditsEnabled": credits}, nil
}

func parseEndpoint(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	raw = strings.TrimSuffix(raw, "/api/v1/parse")
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil || strings.ContainsAny(raw, "?#") {
		return "", BadAuthRequest("请输入服务根地址，不能包含账号、参数或密钥")
	}
	if _, err = ValidateCustomRelayURL(raw); err != nil {
		return "", err
	}
	return raw, nil
}
func (s *Service) SaveMediaParse(actor *model.User, req MediaParseSettingsRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	cfg := req.Settings
	if cfg.Price < 0 || cfg.Price > 1_000_000_000_000 || cfg.Timeout < 3 || cfg.Timeout > 120 ||
		cfg.PerMinute < 1 || cfg.PerMinute > 6000 || cfg.QPS < 1 || cfg.QPS > 1000 ||
		cfg.PerDay < 1 || cfg.PerDay > 1000000 || cfg.Concurrency < 1 || cfg.Concurrency > 100 {
		return BadAuthRequest("请检查积分价格、超时和请求限制")
	}
	known := map[string]bool{}
	for _, platform := range mediaparse.Catalog {
		known[platform.ID] = true
	}
	available := 0
	for _, rule := range cfg.Rules {
		if !known[rule.ID] || !slices.Contains([]string{"enabled", "maintenance", "disabled"}, rule.State) || rule.Sort < 0 || rule.Sort > 9999 {
			return BadAuthRequest("平台配置无效，请刷新后重试")
		}
		delete(known, rule.ID)
		if rule.State != "disabled" {
			available++
		}
	}
	if len(known) > 0 || cfg.Enabled && available == 0 {
		return BadAuthRequest("请检查平台列表，启用工具时至少展示一个平台")
	}
	old, err := s.mediaParseSettings()
	if err != nil {
		return err
	}
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	if cfg.Enabled || cfg.Endpoint != "" && cfg.Endpoint != old.Endpoint {
		cfg.Endpoint, err = parseEndpoint(cfg.Endpoint)
		if err != nil {
			return err
		}
	}
	key := strings.TrimSpace(req.APIKey)
	if len(key) > 4096 || strings.ContainsAny(key, "\r\n") || req.ClearKey && key != "" {
		return BadAuthRequest("密钥设置无效")
	}
	secret := old.Secret
	switch {
	case req.ClearKey:
		secret = ""
	case key != "":
		if cfg.Endpoint == "" {
			return BadAuthRequest("请先填写服务地址")
		}
		secret, err = s.encryptSettingSecret(key)
		if err != nil {
			return err
		}
	case old.Endpoint != cfg.Endpoint && secret != "":
		return BadAuthRequest("更换服务地址时请重新填写密钥，或勾选清除密钥")
	}
	raw, err := json.Marshal(mediaParseStored{cfg, secret})
	if err != nil {
		return err
	}
	if err = s.repo.SaveSystemSetting(&model.SystemSetting{Key: mediaParseKey, ValueJSON: string(raw), UpdatedBy: actor.ID}); err != nil {
		return err
	}
	return s.appendAdminAudit(actor, "media_parse.update", "system_setting", mediaParseKey, "更新素材解析设置", map[string]any{"enabled": cfg.Enabled, "billing": cfg.Billing, "priceMicrocredits": cfg.Price, "home": cfg.Home, "platformCount": available})
}

func mediaParseClient(seconds int) *http.Client {
	client := *OutboundHTTPClient(time.Duration(seconds) * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

// TestMediaParse 只访问健康检查接口，不携带密钥或触发作品解析。
func (s *Service) TestMediaParse(ctx context.Context, actor *model.User, endpoint string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	base, err := parseEndpoint(endpoint)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
	if err != nil {
		return BadAuthRequest("请检查服务地址")
	}
	resp, err := mediaParseClient(8).Do(req)
	if err != nil {
		return BadAuthRequest("连接失败，请检查地址和网络")
	}
	defer resp.Body.Close()
	var status struct {
		Status string `json:"status"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&status) != nil || status.Status != "ok" {
		return BadAuthRequest("未收到正常的健康检查响应")
	}
	return nil
}

func (s *Service) AdminMediaParseHistory(actor *model.User, page int, user, platform, status string) (repository.MediaParseHistory, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return repository.MediaParseHistory{}, err
	}
	if page < 1 || page > 1000000 || len(user) > 160 || len(platform) > 100 || len(status) > 16 {
		return repository.MediaParseHistory{}, BadAuthRequest("查询范围无效")
	}
	return s.repo.MediaParseHistory(page, strings.TrimSpace(user), platform, status)
}
