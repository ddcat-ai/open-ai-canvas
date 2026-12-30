package app

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/logging"
	"yingce/backend/internal/model"
)

// ModelCatalogSource 标识创作目录来自系统渠道模型。
type ModelCatalogSource string

const (
	// ModelCatalogSourceSystem 表示目录由脱敏后的系统渠道与渠道模型组成。
	ModelCatalogSourceSystem ModelCatalogSource = "system"
)

// ModelCatalogResponse 是创作端模型选择的统一读模型。
// Channels 为唯一数据源；Models 固定为空，两个集合始终序列化为数组。
type ModelCatalogResponse struct {
	Source   ModelCatalogSource     `json:"source"`
	Models   []PublicLogicalModel   `json:"models"`
	Channels []PublicChannelCatalog `json:"channels"`
	// DisplayGroupOrder 是一级目录的展示顺序；未配置时为空，前台按名称排序。
	DisplayGroupOrder []string `json:"displayGroupOrder,omitempty"`
}

// PublicModelAvailability is the historical signal shown next to a model
// without changing the binary current availability decision above it.
// Rate24h is nil for no-data or insufficient-sample windows.
// RecentResults keeps the legacy bool-only view for callers that read a single
// channel model. RecentRuns additionally carries a snapshot-local sequence so
// clients can merge the latest recorded runs of several channel models.
type PublicModelAvailability struct {
	Rate24h       *float64                         `json:"rate24h"`
	SampleCount   int                              `json:"sampleCount24h"`
	Trend7d       []PublicModelAvailabilityDay     `json:"trend7d"`
	RecentResults []bool                           `json:"recentResults"`
	RecentRuns    []PublicModelAvailabilityRun     `json:"recentRuns"`
	DataState     PublicModelAvailabilityDataState `json:"dataState"`
	ComputedAt    time.Time                        `json:"computedAt"`
	DataThrough   *time.Time                       `json:"dataThrough,omitempty"`
}

// PublicModelAvailabilityRun is one recorded create outcome. Seq is a
// snapshot-local ordinal over all runs returned by the same catalog response;
// it increases with call time and breaks equal timestamps by the internal log
// ID on the server. Clients sort merged runs by Seq to keep the whole-group
// latest order without receiving user identity or raw log IDs. RecentRuns (and
// the legacy RecentResults) are ordered oldest to newest.
type PublicModelAvailabilityRun struct {
	Success bool  `json:"success"`
	Seq     int64 `json:"seq"`
}

type PublicModelAvailabilityDataState string

const (
	PublicModelAvailabilityReady        PublicModelAvailabilityDataState = "ready"
	PublicModelAvailabilityInsufficient PublicModelAvailabilityDataState = "insufficient"
	PublicModelAvailabilityNoData       PublicModelAvailabilityDataState = "no_data"
)

type PublicModelAvailabilityDay struct {
	Day         string                           `json:"day"`
	Rate        *float64                         `json:"rate"`
	SampleCount int                              `json:"sampleCount"`
	DataState   PublicModelAvailabilityDataState `json:"dataState"`
}

// PublicChannelCatalog 公开的渠道目录信息（脱敏）
type PublicChannelCatalog struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	DisplayName string               `json:"displayName"`
	SortOrder   int                  `json:"sortOrder"`
	Models      []PublicChannelModel `json:"models"`
}

// PublicChannelModel 公开的渠道模型信息（脱敏）
type PublicChannelModel struct {
	ID               string                        `json:"id"`
	ModelKey         string                        `json:"modelKey"`
	Category         string                        `json:"category"`
	ChannelLabel     string                        `json:"channelLabel"`
	Tags             []model.ChannelModelTag       `json:"tags"`
	Description      string                        `json:"description"`
	DisplayName      string                        `json:"displayName"`
	SortOrder        int                           `json:"sortOrder"`
	Icon             string                        `json:"icon"`
	Capability       string                        `json:"capability"`
	Protocol         model.ChannelInterfaceType    `json:"protocol"`
	TextWire         string                        `json:"textWire,omitempty"`
	CapabilityConfig map[string]any                `json:"capabilityConfig,omitempty"`
	DefaultOptions   map[string]any                `json:"defaultOptions,omitempty"`
	PriceTiers       []PublicChannelModelPriceTier `json:"priceTiers"`
	PricingMode      string                        `json:"pricingMode"`
	DisplayPrice     *int64                        `json:"displayPrice,omitempty"`
	PriceLabel       string                        `json:"priceLabel"`
	Available        bool                          `json:"available"`
	Availability     *PublicModelAvailability      `json:"availability,omitempty"`
	// ReferenceVideoBilling 仅视频模型可能为 true：挂参考视频的请求按带参考视频价格另计费。
	ReferenceVideoBilling bool `json:"referenceVideoBilling"`
}

// PublicChannelModelPriceTier 公开的渠道模型价格档（脱敏）
type PublicChannelModelPriceTier struct {
	ImagePricing                     *model.ImagePricing `json:"imagePricing,omitempty"`
	ID                               string              `json:"id"`
	Selector                         map[string]string   `json:"selector,omitempty"`
	Resolution                       string              `json:"resolution"`
	VideoSeconds                     int                 `json:"videoSeconds"`
	BillingMode                      string              `json:"billingMode"`
	PriceCurrency                    string              `json:"priceCurrency"`
	UnitPriceMicrocredits            int64               `json:"unitPriceMicrocredits"`
	UnitPriceCredits                 string              `json:"priceCredits,omitempty"`
	InputTokenPriceMicrocredits      int64               `json:"inputTokenPriceMicrocredits"`
	InputTokenPriceCredits           string              `json:"inputPriceCredits,omitempty"`
	OutputTokenPriceMicrocredits     int64               `json:"outputTokenPriceMicrocredits"`
	OutputTokenPriceCredits          string              `json:"outputPriceCredits,omitempty"`
	CachedTokenPriceMicrocredits     int64               `json:"cachedTokenPriceMicrocredits"`
	CachedTokenPriceCredits          string              `json:"cachedPriceCredits,omitempty"`
	CacheWriteTokenPriceMicrocredits int64               `json:"cacheWriteTokenPriceMicrocredits"`
	CacheWriteTokenPriceCredits      string              `json:"cacheWritePriceCredits,omitempty"`
	// TokenPriceRules 是启用中的分时与上下文规则（东八区），单价与基础价同样已换算为当前分组实扣微积分。
	TokenPriceRules []model.TokenPriceRule `json:"tokenPriceRules,omitempty"`
	// 带参考视频的价格只在模型开启参考视频计费时发布，否则为 0。
	ReferenceVideoUnitPriceMicrocredits        int64 `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64 `json:"referenceVideoOutputTokenPriceMicrocredits"`
}

// ModelCatalog 的创作端目录始终来自系统渠道模型，不反查逻辑模型或路由。
// 系统渠道目录只负责安全发布可解释的读模型；任务创建仍会用持久化能力与价格档再次强校验。
// access 决定可见渠道和展示价格；价格档单价已按用户分组换算为实际扣费的微积分。
func (s *Service) ModelCatalog(access *userGroupAccess, intent *ModelRequestIntent) (*ModelCatalogResponse, error) {
	// 两个集合都初始化成非 nil 空切片：空目录要发 []，不能因为“没有模型”而丢掉字段。
	response := &ModelCatalogResponse{Models: []PublicLogicalModel{}, Channels: []PublicChannelCatalog{}}
	channels, err := s.publicSystemChannelCatalog(access, intent)
	if err != nil {
		return nil, err
	}
	response.Source = ModelCatalogSourceSystem
	response.Channels = append(response.Channels, channels...)
	if order, orderErr := s.publicModelGroupOrder(); orderErr == nil && len(order) > 0 {
		response.DisplayGroupOrder = order
	}
	if availability, availabilityErr := s.publicModelAvailability(response.Channels, time.Now().UTC()); availabilityErr != nil {
		// Historical analytics are additive. A delayed or unavailable log store
		// must not hide the existing catalog or change route selection behavior.
		slog.Warn("public model availability metrics unavailable", "error", availabilityErr)
	} else {
		attachPublicModelAvailability(response.Channels, availability)
	}
	return response, nil
}

// publicSystemChannelCatalog 组装普通用户可见的系统渠道读模型，不暴露密钥、Base URL 等执行凭证。
// 这是读展示路径：单个损坏模型被隔离并记录诊断；仓储查询失败仍整体返回错误，避免伪装成空目录。
func (s *Service) publicSystemChannelCatalog(access *userGroupAccess, intent *ModelRequestIntent) ([]PublicChannelCatalog, error) {
	if access == nil {
		return nil, Unauthorized("请先登录")
	}
	policy, err := s.creditPolicy()
	if err != nil {
		return nil, err
	}
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return nil, err
	}

	result := make([]PublicChannelCatalog, 0, len(channels))
	for _, channel := range channels {
		if !channel.Enabled || !access.allowsChannel(channel.ID) {
			continue
		}

		channelModels, err := s.repo.ChannelModels(channel.ID, false)
		if err != nil {
			return nil, err
		}

		publicModels := make([]PublicChannelModel, 0, len(channelModels))
		for _, cm := range channelModels {
			// 语音转文字（STT）模型供语音输入接口自动解析，不混入前台音频生成（TTS）模型列表。
			if !cm.Enabled || isAudioTranscriptionProtocol(cm.Protocol) {
				continue
			}

			// 目录是读路径：单个损坏模型应被隔离并记录诊断，不能拖垮其余可用模型；
			// 同一记录进入任务创建写路径时会失败关闭，不会绕过能力合同。
			if intent != nil {
				matched, matchErr := s.channelModelMatchesIntent(&cm, intent)
				if matchErr != nil {
					if logging.Every("catalog-omit:"+cm.ID, 10*time.Minute) {
						slog.Warn("system channel model omitted from catalog", "id", cm.ID, "reason", "invalid capability", "error", matchErr)
					}
					continue
				}
				if !matched {
					continue
				}
			}

			publicModel, sanitizeErr := s.sanitizeChannelModel(&cm)
			if sanitizeErr == nil {
				sanitizeErr = s.applyGroupCatalogPricing(policy, access, &cm, &publicModel)
			}
			if sanitizeErr != nil {
				if logging.Every("catalog-omit:"+cm.ID, 10*time.Minute) {
					slog.Warn("system channel model omitted from catalog", "id", cm.ID, "error", sanitizeErr)
				}
				continue
			}
			publicModel.ChannelLabel = firstNonEmpty(publicModel.ChannelLabel, channel.Name)
			publicModels = append(publicModels, publicModel)
		}

		if len(publicModels) > 0 {
			result = append(result, PublicChannelCatalog{
				ID:          channel.ID,
				Name:        "",
				DisplayName: "",
				SortOrder:   channel.SortOrder,
				Models:      publicModels,
			})
		}
	}

	return result, nil
}

// sanitizeChannelModel 脱敏渠道模型，只保留用户可见且可执行的信息。
// 能力 JSON 无效时返回错误，由目录聚合层执行“隔离 + 告警”，禁止发布缺失能力合同的模型。
func (s *Service) sanitizeChannelModel(cm *model.ChannelModel) (PublicChannelModel, error) {
	if cm == nil {
		return PublicChannelModel{}, fmt.Errorf("渠道模型为空")
	}
	normalized, err := normalizedChannelModelCapability(cm, s.protocolRegistry())
	if err != nil {
		return PublicChannelModel{}, err
	}
	// 仓储层已预加载价格档；这里只发布当前启用且价格字段自洽的活动档位。
	priceTiers := cm.PriceTiers

	referenceVideoBilling := cm.Capability == "video" && cm.ReferenceVideoBilling
	publicTiers := make([]PublicChannelModelPriceTier, 0, len(priceTiers))
	for _, tier := range priceTiers {
		if !tier.Enabled || !tier.PriceConfigured || !ValidatePriceTierPrice(&tier, cm.Capability, cm.Protocol) {
			continue
		}
		selector, selectorErr := model.DecodeSKUSelector(tier.SelectorJSON)
		if selectorErr != nil {
			return PublicChannelModel{}, fmt.Errorf("解析渠道模型 %s 价格档 %s 选择器：%w", cm.ID, tier.ID, selectorErr)
		}
		if normalized != nil && normalized.Image != nil && normalized.Image.Parameters != nil {
			if validateImageParameterPriceSelector(normalized.Image.Parameters, selector) != nil {
				continue
			}
		}
		publicTiers = append(publicTiers, PublicChannelModelPriceTier{
			ImagePricing:                     tier.ImagePricing,
			ID:                               tier.ID,
			Selector:                         selector,
			Resolution:                       tier.Resolution,
			VideoSeconds:                     tier.VideoSeconds,
			BillingMode:                      tier.BillingMode,
			PriceCurrency:                    cm.PriceCurrency,
			UnitPriceMicrocredits:            tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:      tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:     tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:     tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
			TokenPriceRules:                  publicTokenPriceRules(cm.Capability, tier),
		})
		if referenceVideoBilling {
			publicTiers[len(publicTiers)-1].ReferenceVideoUnitPriceMicrocredits = tier.ReferenceVideoUnitPriceMicrocredits
			publicTiers[len(publicTiers)-1].ReferenceVideoOutputTokenPriceMicrocredits = tier.ReferenceVideoOutputTokenPriceMicrocredits
		}
	}

	// 展示价格和 Available 必须从同一批有效档位派生，不能回退旧标量价格制造“可用”假象。
	pricingMode, displayPrice, priceLabel := computeChannelModelPriceDisplay(cm, publicTiers)

	var capabilityConfig map[string]any
	if normalized != nil {
		capabilityConfig, err = modelCapabilityConfigToMap(normalized)
		if err != nil {
			return PublicChannelModel{}, fmt.Errorf("投影渠道模型能力配置失败：%w", err)
		}
	}
	var defaultOptions map[string]any
	if normalized != nil {
		spec, specErr := CapabilitySpecFromModelCapabilityConfig(normalized, cm.Capability)
		if specErr != nil {
			return PublicChannelModel{}, fmt.Errorf("投影渠道模型默认参数失败：%w", specErr)
		}
		defaultOptions, err = channelModelDefaultOptions(*cm, spec, normalized)
		if err != nil {
			return PublicChannelModel{}, err
		}
	}

	return PublicChannelModel{
		ID:               cm.ID,
		ModelKey:         cm.ModelKey,
		Category:         firstNonEmpty(cm.Category, "未分类"),
		ChannelLabel:     cm.ChannelLabel,
		Tags:             cm.Tags,
		Description:      cm.Description,
		DisplayName:      cm.DisplayName,
		SortOrder:        cm.SortOrder,
		Icon:             cm.Icon,
		Capability:       cm.Capability,
		Protocol:         cm.Protocol,
		TextWire:         s.textModelWire(cm.Capability, cm.Protocol),
		CapabilityConfig: capabilityConfig,
		DefaultOptions:   defaultOptions,
		PriceTiers:       publicTiers,
		PricingMode:      pricingMode,
		DisplayPrice:     displayPrice,
		PriceLabel:       priceLabel,
		Available:        len(publicTiers) > 0,

		ReferenceVideoBilling: referenceVideoBilling,
	}, nil
}

// applyGroupCatalogPricing 把公开价格档换算为当前分组实际扣费的微积分单价（含全局积分策略倍率），
// 与 newBillingOrderWithPriceTier 使用同一换算函数。分组缺少该货币兑换比例时整模型不发布。
func (s *Service) applyGroupCatalogPricing(policy CreditPolicy, access *userGroupAccess, cm *model.ChannelModel, publicModel *PublicChannelModel) error {
	for index := range publicModel.PriceTiers {
		tier := &publicModel.PriceTiers[index]
		pricing, prices, err := groupTierPricesWithPolicy(policy, access, cm, &model.ChannelModelPriceTier{
			UnitPriceMicrocredits: tier.UnitPriceMicrocredits, InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
		}, cm.ModelKey)
		if err != nil {
			return err
		}
		if tier.ImagePricing != nil {
			converted, convertErr := imagebilling.MapPrices(tier.ImagePricing, func(price int64) (int64, error) {
				value, err := pricing.convertPrice(price)
				if err != nil {
					return 0, err
				}
				return effectiveCatalogPrice(value, pricing.MultiplierBPS), nil
			})
			if convertErr != nil {
				return convertErr
			}
			tier.ImagePricing = converted
		}
		// 带参考视频价格复用同一换算：按秒价换算 Unit，Token 价换算 Output。
		_, referencePrices, err := groupTierPricesWithPolicy(policy, access, cm, &model.ChannelModelPriceTier{
			UnitPriceMicrocredits: tier.ReferenceVideoUnitPriceMicrocredits, OutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
		}, cm.ModelKey)
		if err != nil {
			return err
		}
		tier.ReferenceVideoUnitPriceMicrocredits = effectiveCatalogPrice(referencePrices.Unit, pricing.MultiplierBPS)
		tier.ReferenceVideoOutputTokenPriceMicrocredits = effectiveCatalogPrice(referencePrices.Output, pricing.MultiplierBPS)
		tier.UnitPriceMicrocredits = effectiveCatalogPrice(prices.Unit, pricing.MultiplierBPS)
		tier.InputTokenPriceMicrocredits = effectiveCatalogPrice(prices.Input, pricing.MultiplierBPS)
		tier.OutputTokenPriceMicrocredits = effectiveCatalogPrice(prices.Output, pricing.MultiplierBPS)
		tier.CachedTokenPriceMicrocredits = effectiveCatalogPrice(prices.Cached, pricing.MultiplierBPS)
		tier.CacheWriteTokenPriceMicrocredits = effectiveCatalogPrice(prices.CacheWrite, pricing.MultiplierBPS)
		for ruleIndex := range tier.TokenPriceRules {
			rule := &tier.TokenPriceRules[ruleIndex]
			_, rulePrices, ruleErr := groupTierPricesWithPolicy(policy, access, cm, &model.ChannelModelPriceTier{
				InputTokenPriceMicrocredits: rule.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: rule.OutputTokenPriceMicrocredits,
				CachedTokenPriceMicrocredits: rule.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: rule.CacheWriteTokenPriceMicrocredits,
			}, cm.ModelKey)
			if ruleErr != nil {
				return ruleErr
			}
			rule.InputTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.Input, pricing.MultiplierBPS)
			rule.OutputTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.Output, pricing.MultiplierBPS)
			rule.CachedTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.Cached, pricing.MultiplierBPS)
			rule.CacheWriteTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.CacheWrite, pricing.MultiplierBPS)
		}
	}
	publicModel.PricingMode, publicModel.DisplayPrice, publicModel.PriceLabel = computeChannelModelPriceDisplay(cm, publicModel.PriceTiers)
	return nil
}

// publicTokenPriceRules 只发布会参与计费的规则副本，避免后续换算改写仓储快照。
func publicTokenPriceRules(capability string, tier model.ChannelModelPriceTier) []model.TokenPriceRule {
	if capability != "text" || tier.BillingMode != "token" || !tier.TokenPriceRulesEnabled {
		return nil
	}
	rules := make([]model.TokenPriceRule, 0, len(tier.TokenPriceRules))
	for _, rule := range tier.TokenPriceRules {
		if rule.Enabled {
			rule.Weekdays = append([]int(nil), rule.Weekdays...)
			rules = append(rules, rule)
		}
	}
	if len(rules) == 0 {
		return nil
	}
	return rules
}

// effectiveCatalogPrice 是展示用单价：价格 × 倍率并向上取整。实际扣费在数量相乘后再取整，误差不超过 1 微积分。
func effectiveCatalogPrice(price int64, multiplierBPS int64) int64 {
	if price <= 0 {
		return price
	}
	amount, err := creditAmount(price, 1, multiplierBPS)
	if err != nil {
		return price
	}
	return amount
}

// computeChannelModelPriceDisplay 从已过滤的公开价格档生成展示信息。
// 无有效档位时明确标记未配置；多档位不猜测用户最终规格。
func computeChannelModelPriceDisplay(cm *model.ChannelModel, priceTiers []PublicChannelModelPriceTier) (string, *int64, string) {
	if len(priceTiers) == 0 {
		return "provider", nil, "未配置"
	}
	for _, tier := range priceTiers {
		if tier.BillingMode == imagebilling.Mode {
			return "provider", nil, "按图片用量计费"
		}
	}

	if len(priceTiers) == 1 {
		tier := priceTiers[0]
		price := getChannelTierDisplayPrice(tier)
		if price > 0 {
			return "provider", &price, ""
		}
	}

	// 多个价格档，显示"按渠道规格计费"
	return "provider", nil, "按渠道规格计费"
}

// getChannelTierDisplayPrice 获取渠道价格档的展示价格
func getChannelTierDisplayPrice(tier PublicChannelModelPriceTier) int64 {
	if tier.BillingMode == "fixed_request" || tier.BillingMode == "per_second" {
		return tier.UnitPriceMicrocredits
	}
	if tier.OutputTokenPriceMicrocredits > 0 {
		return tier.OutputTokenPriceMicrocredits
	}
	if tier.InputTokenPriceMicrocredits > 0 {
		return tier.InputTokenPriceMicrocredits
	}
	return 0
}

// channelModelMatchesIntent 使用与任务 admission 相同的服务端能力合同过滤目录。
// 音频能力当前没有可编辑的细分能力 JSON，只校验能力类型；其参数仍由 provider 专用校验负责。
func (s *Service) channelModelMatchesIntent(cm *model.ChannelModel, intent *ModelRequestIntent) (bool, error) {
	if cm == nil || intent == nil {
		return true, nil
	}
	if normalizeCapability(intent.Capability) != "" && normalizeCapability(cm.Capability) != normalizeCapability(intent.Capability) {
		return false, nil
	}
	if normalizeCapability(cm.Capability) == "audio" {
		return true, nil
	}
	config, err := normalizedChannelModelCapability(cm, s.protocolRegistry())
	if err != nil {
		return false, err
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(config, cm.Capability)
	if err != nil {
		return false, err
	}
	match := MatchCapability(spec, *intent)
	return match.Matched, nil
}

// modelCapabilityConfigToMap 将 ModelCapabilityConfig 转换为 map[string]any
func modelCapabilityConfigToMap(config *ModelCapabilityConfig) (map[string]any, error) {
	if config == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := json.Unmarshal(encoded, &result); err != nil {
		return nil, err
	}
	return result, nil
}
