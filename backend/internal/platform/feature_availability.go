package platform

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const featureAvailabilitySettingKey = "feature_availability"

const (
	FeatureShortDrama            = "shortDrama"
	FeatureTaskCenter            = "taskCenter"
	FeatureCredits               = "credits"
	FeatureTeams                 = "teams"
	FeatureCustomChannels        = "customChannels"
	FeatureFrontendModels        = "frontendModels"
	FeaturePluginCenter          = "pluginCenter"
	FeatureSystemPlugins         = "systemPluginsVisibleToUsers"
	FeatureInspirationSources    = "inspirationSourcesVisible"
	FeatureTimelineTranscription = "timelineTranscription"
	FeatureImageWorkbench        = "imageWorkbench"
	FeatureVideoWorkbench        = "videoWorkbench"
	FeatureSubscriptions         = "subscriptions"
	FeatureEcommerce             = "ecommerce"
	FeatureEcommerceVideo        = "ecommerceVideo"
	FeatureSiteAssistant         = "siteAssistant"

	HomeHallModeInspirations = "inspirations"
	HomeHallModeDiscover     = "discover"
	HomeHallModeBoth         = "both"
)

func IsValidHomeHallMode(mode string) bool {
	switch strings.TrimSpace(mode) {
	case HomeHallModeInspirations, HomeHallModeDiscover, HomeHallModeBoth:
		return true
	default:
		return false
	}
}

type FeatureAvailability struct {
	WelcomeEnabled               bool            `json:"welcomeEnabled"`
	ShortDramaEnabled            bool            `json:"shortDramaEnabled"`
	TaskCenterEnabled            bool            `json:"taskCenterEnabled"`
	CreditsEnabled               bool            `json:"creditsEnabled"`
	TeamsEnabled                 bool            `json:"teamsEnabled"`
	CustomChannelsEnabled        bool            `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool            `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool            `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool            `json:"systemPluginsVisibleToUsers"`
	InspirationSourcesVisible    bool            `json:"inspirationSourcesVisible"`
	TimelineTranscriptionEnabled bool            `json:"timelineTranscriptionEnabled"`
	ImageWorkbenchEnabled        bool            `json:"imageWorkbenchEnabled"`
	VideoWorkbenchEnabled        bool            `json:"videoWorkbenchEnabled"`
	SubscriptionsEnabled         bool            `json:"subscriptionsEnabled"`
	EcommerceEnabled             bool            `json:"ecommerceEnabled"`
	EcommerceVideoEnabled        bool            `json:"ecommerceVideoEnabled"`
	SiteAssistantEnabled         bool            `json:"siteAssistantEnabled"`
	EcommerceTryOnFunctions      map[string]bool `json:"ecommerceTryOnFunctions"`
	HomeHallMode                 string          `json:"homeHallMode"`
}

// TryOnFunctionEnabled leaves newly registered functions open unless explicitly disabled.
func (f FeatureAvailability) TryOnFunctionEnabled(id string) bool {
	enabled, exists := f.EcommerceTryOnFunctions[id]
	return !exists || enabled
}

type PublicFeatureAvailability struct {
	FeatureAvailability
	Configured bool      `json:"configured"`
	UpdatedBy  string    `json:"updatedBy,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt,omitempty"`
}

func DefaultFeatureAvailability() FeatureAvailability {
	// 缺少配置时沿用产品默认值。团队空间须由管理员明确开启。
	return FeatureAvailability{
		WelcomeEnabled:               true,
		ShortDramaEnabled:            true,
		TaskCenterEnabled:            true,
		CreditsEnabled:               true,
		TeamsEnabled:                 false,
		CustomChannelsEnabled:        true,
		FrontendModelsEnabled:        false,
		PluginCenterEnabled:          true,
		SystemPluginsVisibleToUsers:  true,
		InspirationSourcesVisible:    true,
		TimelineTranscriptionEnabled: true,
		ImageWorkbenchEnabled:        false,
		VideoWorkbenchEnabled:        false,
		SubscriptionsEnabled:         true,
		EcommerceEnabled:             false,
		EcommerceVideoEnabled:        false,
		SiteAssistantEnabled:         false,
		EcommerceTryOnFunctions:      map[string]bool{},
		HomeHallMode:                 HomeHallModeInspirations,
	}
}

func (s *Service) FeatureAvailability() (*PublicFeatureAvailability, error) {
	setting, value, err := s.readFeatureAvailability()
	if err != nil {
		return nil, err
	}
	return publicFeatureAvailability(setting, value), nil
}

func (s *Service) AdminFeatureAvailability(actor *model.User) (*PublicFeatureAvailability, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	return s.FeatureAvailability()
}

func (s *Service) UpdateFeatureAvailability(actor *model.User, value FeatureAvailability) (*PublicFeatureAvailability, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	current, before, err := s.readFeatureAvailability()
	if err != nil {
		return nil, err
	}
	if value.EcommerceTryOnFunctions == nil {
		value.EcommerceTryOnFunctions = before.EcommerceTryOnFunctions
	}
	if strings.TrimSpace(value.HomeHallMode) == "" {
		value.HomeHallMode = before.HomeHallMode
		if !IsValidHomeHallMode(value.HomeHallMode) {
			value.HomeHallMode = HomeHallModeInspirations
		}
	} else if !IsValidHomeHallMode(value.HomeHallMode) {
		return nil, kernel.BadAuthRequest("首页发现板块模式无效")
	} else {
		value.HomeHallMode = strings.TrimSpace(value.HomeHallMode)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	setting := model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.repo.SaveSystemSetting(&setting); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "feature_availability.update", "system_setting", featureAvailabilitySettingKey, "更新功能开放配置", map[string]any{"before": before, "after": value}); err != nil {
		return nil, err
	}
	return publicFeatureAvailability(&setting, value), nil
}

func (s *Service) FeatureEnabled(feature string) (bool, error) {
	_, value, err := s.readFeatureAvailability()
	if err != nil {
		return false, err
	}
	return value.Enabled(feature)
}

func (value FeatureAvailability) Enabled(feature string) (bool, error) {
	switch feature {
	case FeatureShortDrama:
		return value.ShortDramaEnabled, nil
	case FeatureTaskCenter:
		return value.TaskCenterEnabled, nil
	case FeatureCredits:
		return value.CreditsEnabled, nil
	case FeatureTeams:
		return value.TeamsEnabled, nil
	case FeatureCustomChannels:
		return value.CustomChannelsEnabled, nil
	case FeatureFrontendModels:
		return value.FrontendModelsEnabled, nil
	case FeaturePluginCenter:
		return value.PluginCenterEnabled, nil
	case FeatureSystemPlugins:
		return value.SystemPluginsVisibleToUsers, nil
	case FeatureInspirationSources:
		return value.InspirationSourcesVisible, nil
	case FeatureTimelineTranscription:
		return value.TimelineTranscriptionEnabled, nil
	case FeatureImageWorkbench:
		return value.ImageWorkbenchEnabled, nil
	case FeatureVideoWorkbench:
		return value.VideoWorkbenchEnabled, nil
	case FeatureSubscriptions:
		return value.SubscriptionsEnabled, nil
	case FeatureEcommerce:
		return value.EcommerceEnabled, nil
	case FeatureEcommerceVideo:
		return value.EcommerceVideoEnabled, nil
	case FeatureSiteAssistant:
		return value.SiteAssistantEnabled, nil
	default:
		return false, errors.New("未知功能开放配置")
	}
}

func (s *Service) TryOnFunctionEnabled(id string) (bool, error) {
	_, value, err := s.readFeatureAvailability()
	if err != nil {
		return false, err
	}
	return value.TryOnFunctionEnabled(id), nil
}

func (s *Service) RequireFeature(feature string) error {
	enabled, err := s.FeatureEnabled(feature)
	if err != nil {
		return err
	}
	if enabled {
		return nil
	}
	switch feature {
	case FeatureShortDrama:
		return kernel.Forbidden("短剧创作暂未开放")
	case FeatureTaskCenter:
		return kernel.Forbidden("任务中心暂未开放")
	case FeatureCredits:
		return kernel.Forbidden("积分功能暂未开放")
	case FeatureTeams:
		err := kernel.Forbidden("团队空间暂未开放")
		err.Reason = "team_feature_disabled"
		return err
	case FeatureCustomChannels:
		return kernel.Forbidden("自定义渠道暂未开放")
	case FeatureFrontendModels:
		return kernel.Forbidden("前台模型目录暂未开放")
	case FeaturePluginCenter:
		return kernel.Forbidden("插件中心暂未开放")
	case FeatureSystemPlugins:
		return kernel.Forbidden("系统插件暂未向普通用户展示")
	case FeatureInspirationSources:
		return kernel.Forbidden("素材来源说明暂未开放")
	case FeatureTimelineTranscription:
		return kernel.Forbidden("字幕转写暂未开放")
	case FeatureImageWorkbench:
		return kernel.Forbidden("生图暂未开放")
	case FeatureVideoWorkbench:
		return kernel.Forbidden("视频暂未开放")
	case FeatureSubscriptions:
		return kernel.Forbidden("订阅套餐暂未开放")
	case FeatureEcommerce:
		return kernel.Forbidden("电商创作暂未开放")
	case FeatureEcommerceVideo:
		return kernel.Forbidden("电商视频暂未开放")
	default:
		return kernel.Forbidden("该功能暂未开放")
	}
}

func (s *Service) readFeatureAvailability() (*model.SystemSetting, FeatureAvailability, error) {
	setting, err := s.repo.SystemSetting(featureAvailabilitySettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, DefaultFeatureAvailability(), nil
	}
	if err != nil {
		return nil, FeatureAvailability{}, err
	}
	// 升级时缺少的字段沿用各自的产品默认值。
	value := DefaultFeatureAvailability()
	if strings.TrimSpace(setting.ValueJSON) == "" || json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return nil, FeatureAvailability{}, errors.New("功能开放配置格式无效")
	}
	if value.EcommerceTryOnFunctions == nil {
		value.EcommerceTryOnFunctions = map[string]bool{}
	}
	if !IsValidHomeHallMode(value.HomeHallMode) {
		value.HomeHallMode = HomeHallModeInspirations
	}
	return setting, value, nil
}

func publicFeatureAvailability(setting *model.SystemSetting, value FeatureAvailability) *PublicFeatureAvailability {
	result := &PublicFeatureAvailability{FeatureAvailability: value, Configured: setting != nil}
	if setting != nil {
		result.UpdatedBy = setting.UpdatedBy
		result.UpdatedAt = setting.UpdatedAt
	}
	return result
}

// PublicFeatureAvailability projects the persisted feature flags without
// exposing the platform service internals to compatibility callers.
func ProjectFeatureAvailability(setting *model.SystemSetting, value FeatureAvailability) *PublicFeatureAvailability {
	return publicFeatureAvailability(setting, value)
}
