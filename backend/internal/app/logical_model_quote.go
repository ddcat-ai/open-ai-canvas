package app

import (
	"maps"
	"strings"

	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/model"
)

// LogicalModelQuote 是创作端当前参数命中的实际供应线路报价。
// Token 视频在上游返回真实 usage 前只能预估，创建任务仍以账务预留逻辑为准。
type LogicalModelQuote struct {
	ImageUsage         *ImageQuote         `json:"imageUsage,omitempty"`
	LogicalModelID     string              `json:"logicalModelId"`
	BillingMode        string              `json:"billingMode"`
	Quantity           int64               `json:"quantity"`
	AmountMicrocredits int64               `json:"amountMicrocredits"`
	Estimated          bool                `json:"estimated"`
	VideoTokenEstimate *VideoTokenEstimate `json:"videoTokenEstimate,omitempty"`
	// ReferenceVideo 仅在视频请求挂了参考视频时返回。
	ReferenceVideo *QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

type ImageQuote struct {
	InputImages     int64 `json:"inputImages"`
	MaxOutputImages int64 `json:"maxOutputImages"`
}

type ChannelModelQuoteRequest struct {
	ChannelID string             `json:"channelId"`
	ModelKey  string             `json:"modelKey"`
	Intent    ModelRequestIntent `json:"intent"`
}

// QuoteChannelModel uses the same admission/defaults/SKU selection as task
// creation, without reserving credits or submitting a provider request.
func (s *Service) QuoteChannelModel(userID string, req ChannelModelQuoteRequest) (*LogicalModelQuote, error) {
	if strings.TrimSpace(req.ChannelID) == "" || strings.TrimSpace(req.ModelKey) == "" {
		return nil, InvalidModelSelection("报价必须指定系统渠道和模型")
	}
	if err := validateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	input := quoteInput(req.Intent, req.ModelKey)
	config := input["config"].(map[string]any)
	config["channelId"] = req.ChannelID
	input, err = s.resolveSystemChannelModelSelection(access, input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	config = input["config"].(map[string]any)
	estimate := s.estimateQuoteBilling(input, req.Intent.Capability, stringValue(config["interfaceType"]))
	intent := ModelRequestIntentFromTaskInput(input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	order, err := s.newBillingOrderWithPriceTier(userID, "", "quote", req.ChannelID, req.ModelKey, req.Intent.Capability, "model_quote", requestedBillingQuantity(req.Intent.Capability, config), estimate, stringValue(config["priceTierId"]), intent)
	if err != nil {
		return nil, err
	}
	return quoteFromOrder("", order, estimate), nil
}

// 处理协议的源视频参与能力和规格匹配，报价时按正式任务的规则排除额外参考输入。
// 协议来自已解析的系统渠道或供应线路，不依赖用户填写的操作名称。
func (s *Service) estimateQuoteBilling(input map[string]any, capability, protocolID string) tokenBillingEstimate {
	if capability == "video" {
		if meta, ok := s.protocolMetadata(protocolID); ok && meta.Kind.IsProcessing() {
			input = maps.Clone(input)
			input["metadata"] = map[string]any{videoProcessingMetadataKey: true}
		}
	}
	return estimateTaskBillingTokens(input, capability)
}

func validateQuoteIntent(intent ModelRequestIntent) error {
	if intent.Capability != "text" && intent.Capability != "image" && intent.Capability != "video" && intent.Capability != "audio" {
		return BadAuthRequest("报价请求缺少有效的模型能力类型")
	}
	for _, count := range intent.Inputs {
		if count < 0 || count > 128 {
			return BadAuthRequest("报价参考素材数量必须为 0 到 128 的整数")
		}
	}
	if durations := intent.ReferenceVideoDurationsMs; len(durations) > 0 {
		if len(durations) != intent.Inputs["video"] {
			return BadAuthRequest("参考视频时长数量必须与参考视频数量一致")
		}
		for _, duration := range durations {
			if duration < 0 || duration > maxQuoteReferenceVideoMillis {
				return BadAuthRequest("参考视频时长必须为 0 到 3600000 的整数毫秒，0 表示时长未知")
			}
		}
	}
	return nil
}

// maxQuoteReferenceVideoMillis 限制报价声明的单个参考视频时长，避免溢出；真实任务另行实测。
const maxQuoteReferenceVideoMillis int64 = 3_600_000

// QuoteReferenceVideo 是挂参考视频时的报价构成，供创作端写出“生成 5 秒 + 参考视频 8 秒”。
type QuoteReferenceVideo struct {
	Count int `json:"count"`
	// Billed 表示采用参考输入定价。输入单价允许为零。
	Billed           bool    `json:"billed"`
	InputFree        bool    `json:"inputFree,omitempty"`
	GeneratedSeconds int64   `json:"generatedSeconds"`
	ReferenceSeconds float64 `json:"referenceSeconds"`
	// BilledSeconds 是按秒计费时计入数量的参考视频秒数（向上取整）；Token 计费为 0。
	BilledSeconds int64 `json:"billedSeconds"`
	// Estimated 表示存在未知时长，按已知合计与 15 秒中的较大值预估。
	Estimated bool `json:"estimated"`
}

func quoteReferenceVideo(order *model.BillingOrder, estimate tokenBillingEstimate) *QuoteReferenceVideo {
	references := estimate.ReferenceVideos
	// 按次计费与时长无关，没有“生成 N 秒 + 参考视频 M 秒”的构成可写。
	if order.Capability != "video" || references.Count == 0 || (order.BillingMode != "per_second" && order.BillingMode != "token") {
		return nil
	}
	detail := &QuoteReferenceVideo{Count: references.Count, Billed: order.ReferenceVideoBilled, ReferenceSeconds: float64(order.ReferenceVideoMillis) / 1000}
	switch order.BillingMode {
	case "per_second":
		if order.ReferenceVideoBilled {
			detail.InputFree = order.VideoInputUnitPriceMicrocredits == 0
			detail.BilledSeconds = (order.ReferenceVideoMillis + 999) / 1000
			detail.Estimated = references.Measure == nil && !references.RecordedKnown
		}
		detail.GeneratedSeconds = order.Quantity - detail.BilledSeconds
	case "token":
		detail.InputFree = order.ReferenceVideoBilled && order.InputTokenPriceMicrocredits == 0
		if estimate.Video != nil {
			detail.GeneratedSeconds = estimate.Video.OutputSeconds
			if order.ReferenceVideoBilled {
				detail.ReferenceSeconds = estimate.Video.ReferenceSeconds
				detail.Estimated = estimate.Video.ReferenceDurationEstimated
			}
		}
	}
	return detail
}

func quoteFromOrder(logicalModelID string, order *model.BillingOrder, estimate tokenBillingEstimate) *LogicalModelQuote {
	quote := &LogicalModelQuote{LogicalModelID: logicalModelID, BillingMode: order.BillingMode, Quantity: order.Quantity, AmountMicrocredits: order.AmountMicrocredits, Estimated: order.BillingMode == "token"}
	if order.BillingMode == "image_usage" {
		quote.Estimated = true
		quote.ImageUsage = &ImageQuote{InputImages: order.ImageInputImages, MaxOutputImages: order.ImageMaxOutputImages}
	}
	if order.BillingMode == "token" && order.Capability == "video" {
		quote.VideoTokenEstimate = estimate.Video
		if !order.ReferenceVideoBilled {
			// 与账单一致：参考视频不计费的模型只按生成时长估算。
			quote.VideoTokenEstimate = videoTokenEstimateWithoutReferences(estimate.Video)
		}
	}
	quote.ReferenceVideo = quoteReferenceVideo(order, estimate)
	// 报价中的参考时长来自客户端，提交时要实测；输出也可能按回执调整。
	variableSeconds := order.Capability == "video" && order.BillingMode == "per_second" &&
		order.ReferenceVideoBilled && order.VideoInputSeconds > 0 &&
		(order.VideoInputUnitPriceMicrocredits > 0 || order.UnitPriceMicrocredits > 0)
	if variableSeconds || (quote.ReferenceVideo != nil && quote.ReferenceVideo.Estimated) {
		quote.Estimated = true
	}
	return quote
}

func (s *Service) QuoteLogicalModel(userID string, logicalModelID string, intent ModelRequestIntent) (*LogicalModelQuote, error) {
	if err := validateQuoteIntent(intent); err != nil {
		return nil, err
	}
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	routed, err := s.ResolveLogicalModel(access, logicalModelID, intent)
	if err != nil {
		return nil, err
	}
	capability := normalizeCapability(intent.Capability)
	if capability == "" {
		return nil, BadAuthRequest("报价请求缺少模型能力类型")
	}
	resolvedIntent := intent
	resolvedIntent.Options = mergeIntentDefaults(intent.Options, routed.Defaults)
	input := quoteInput(resolvedIntent, routed.ChannelModel.ModelKey)
	providerModelKey := routed.ChannelModel.ProviderModelKey
	if routed.PriceTier != nil {
		providerModelKey = firstNonEmpty(routed.PriceTier.ProviderModelKey, providerModelKey)
	}
	input["config"].(map[string]any)["providerModelKey"] = providerModelKey
	config, _ := input["config"].(map[string]any)
	quantity := requestedBillingQuantity(capability, config)
	if capability != "video" && capability != "audio" {
		quantity = 1
	}
	tokenEstimate := s.estimateQuoteBilling(input, capability, string(routed.ChannelModel.Protocol))

	if routed.LogicalModel.PricePolicy == "channel" {
		priceTierID := ""
		if routed.PriceTier != nil {
			priceTierID = routed.PriceTier.ID
		}
		order, billingErr := s.newBillingOrderWithPriceTier(userID, "", "quote", routed.ChannelModel.ChannelID, routed.ChannelModel.ModelKey, capability, "model_quote", quantity, tokenEstimate, priceTierID, resolvedIntent)
		if billingErr != nil {
			return nil, billingErr
		}
		return quoteFromOrder(routed.LogicalModel.ID, order, tokenEstimate), nil
	}

	if routed.LogicalModel.PricePolicy != "unified" {
		return nil, BadAuthRequest("当前模型价格策略无效")
	}
	pricing, err := access.pricing(model.PriceCurrencyCredits, routed.LogicalModel.Code)
	if err != nil {
		return nil, err
	}
	groupBPS := pricing.MultiplierBPS
	amount := int64(0)
	switch routed.LogicalModel.BillingMode {
	case imagebilling.Mode:
		imageInputs, imageOutputs, imageErr := imageBillingReservation(resolvedIntent)
		if imageErr != nil {
			return nil, imageErr
		}
		amount, err = imagebilling.Reserve(routed.LogicalModel.ImagePricing, imageInputs, imageOutputs, groupBPS)
		quantity = imageOutputs
	case "fixed_request":
		quantity = 1
		amount, err = creditAmount(routed.LogicalModel.UnitPriceMicrocredits, 1, groupBPS)
	case "per_second":
		if (capability != "video" && capability != "audio") || quantity <= 0 {
			return nil, BadAuthRequest("当前模型按时长计费，但请求未提供有效时长")
		}
		amount, err = creditAmount(routed.LogicalModel.UnitPriceMicrocredits, quantity, groupBPS)
	case "token":
		if routed.ChannelModel.Capability != capability || !supportsTokenBilling(capability, routed.ChannelModel.Protocol) {
			return nil, BadAuthRequest("当前供应线路不支持前台模型的 Token 计费方式")
		}
		if capability == "video" && (routed.LogicalModel.InputPriceMicrocredits != 0 || routed.LogicalModel.CachedPriceMicrocredits != 0 || routed.LogicalModel.CacheWritePriceMicrocredits != 0) {
			return nil, BadAuthRequest("视频 Token 仅按视频用量定价，请将输入与缓存价格设为 0")
		}
		tokenPricing := &model.ChannelModel{
			InputTokenPriceMicrocredits:      routed.LogicalModel.InputPriceMicrocredits,
			OutputTokenPriceMicrocredits:     routed.LogicalModel.OutputPriceMicrocredits,
			CachedTokenPriceMicrocredits:     routed.LogicalModel.CachedPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: routed.LogicalModel.CacheWritePriceMicrocredits,
		}
		amount, err = tokenEstimateAmount(tokenPricing, tokenEstimate, groupBPS)
		quantity = tokenEstimate.InputTokens + tokenEstimate.OutputTokens
	default:
		return nil, BadAuthRequest("当前模型计费方式暂不支持")
	}
	if err != nil {
		return nil, err
	}
	if amount < 0 {
		return nil, BadAuthRequest("当前模型尚未配置有效的用户价格")
	}
	if capability == "video" && routed.LogicalModel.BillingMode == "token" {
		order := &model.BillingOrder{
			Capability: capability, BillingMode: routed.LogicalModel.BillingMode,
			Quantity: quantity, AmountMicrocredits: amount,
			OutputTokenPriceMicrocredits: routed.LogicalModel.OutputPriceMicrocredits,
		}
		snapshotUnifiedVideoTokens(order, tokenEstimate)
		return quoteFromOrder(routed.LogicalModel.ID, order, tokenEstimate), nil
	}
	quote := &LogicalModelQuote{
		LogicalModelID:     routed.LogicalModel.ID,
		BillingMode:        routed.LogicalModel.BillingMode,
		Quantity:           quantity,
		AmountMicrocredits: amount,
		Estimated:          routed.LogicalModel.BillingMode == "token",
	}
	if routed.LogicalModel.BillingMode == imagebilling.Mode {
		imageInputs, imageOutputs, imageErr := imageBillingReservation(resolvedIntent)
		if imageErr != nil {
			return nil, imageErr
		}
		quote.Estimated = true
		quote.ImageUsage = &ImageQuote{InputImages: imageInputs, MaxOutputImages: imageOutputs}
	}
	return quote, nil
}

func quoteInput(intent ModelRequestIntent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		config[key] = value
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	for kind, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if count := intent.Inputs[kind]; count > 0 {
			references := make([]any, count)
			if kind == "video" && len(intent.ReferenceVideoDurationsMs) == count {
				for index, duration := range intent.ReferenceVideoDurationsMs {
					references[index] = map[string]any{"durationMs": duration}
				}
			}
			input[key] = references
		}
	}
	return input
}

func inputConfigValue(input map[string]any, key string) any {
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return nil
	}
	return config[key]
}
