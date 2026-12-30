package app

// 画布生成任务调度、输入水合与跨能力共享类型/辅助函数。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type canvasGenerationInput struct {
	Mode             string                 `json:"mode"`
	Prompt           string                 `json:"prompt"`
	Config           providerConfig         `json:"config"`
	Layering         *canvasImageLayering   `json:"layering,omitempty"`
	ReferenceImages  []providerMedia        `json:"referenceImages"`
	ReferenceVideos  []providerMedia        `json:"referenceVideos"`
	ReferenceAudios  []providerMedia        `json:"referenceAudios"`
	TextHistory      []providerTextMessage  `json:"textHistory"`
	Mask             *providerMedia         `json:"mask"`
	Metadata         map[string]interface{} `json:"metadata"`
	AgentRequests    *agentToolRequests     `json:"agentRequests"`
	TextOptions      canvasTextOptions      `json:"textOptions"`
	ImageCapability  *ImageCapabilityConfig `json:"-"`
	StreamText       bool                   `json:"-"` // 分镜请求使用上游 SSE 保活；最终结构仍在流结束后统一校验。
	MaxOutputTokens  int                    `json:"-"`
	OnTextDelta      func(string)           `json:"-"`
	OnReasoningDelta func(string)           `json:"-"`
	VideoCapability  *VideoCapabilityConfig `json:"-"`
	settings         canvasGenerationSettings
	settingsReady    bool
}

type canvasImageLayering struct {
	LayerCount        int      `json:"layerCount"`
	LayerDescriptions []string `json:"layerDescriptions,omitempty"`
}

type canvasTextOptions struct {
	Stream *bool `json:"stream"`
	// ThinkingLevel 是请求的思考档位（off/minimal/low/medium/high/max）或意图（auto/deep）；
	// 空值等同 auto。实际档位按模型能力归一，见 resolveThinkingLevel。
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
	// MaxOutputTokens 是本次调用的输出上限（思考 + 正文 + 工具参数）。
	// 画布 Agent 的每一步都带上限：不设时上游按"剩余上下文"放行，思考模型可以把单步
	// 拖到几分钟（实测 output_tokens 正好吃满可用预算、正文与工具调用皆空）；0 表示不限制。
	MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
	// ResponseFormat 声明期望的结构化输出模式（例如 "json_object"）；不支持该参数的通道自动回退。
	ResponseFormat string `json:"responseFormat,omitempty"`
}

type agentToolRequests struct {
	Canonical      *canonicalAgentRequest `json:"canonical,omitempty"`
	Responses      map[string]interface{} `json:"responses"`
	ChatCompletion map[string]interface{} `json:"chatCompletion"`
	Claude         map[string]interface{} `json:"claude"`
	Gemini         map[string]interface{} `json:"gemini"`
}

type providerTextMessage struct {
	Role               string `json:"role"`
	Content            string `json:"content"`
	AgentContextSource string `json:"agentContextSource,omitempty"`
}

type providerConfig struct {
	registry              *protocol.Registry
	videoResultParser     protocolPollParser
	pinned                bool
	releaseWithdrawn      bool
	mediaTransport        ReferenceMediaTransport // resolved from administrator settings; never deserialized from task input
	ChannelID             string                  `json:"channelId"`
	ChannelModelKey       string                  `json:"channelModelKey,omitempty"`
	PriceTierID           string                  `json:"priceTierId,omitempty"`
	ProviderModelKey      string                  `json:"providerModelKey,omitempty"`
	APIFormat             string                  `json:"apiFormat"`
	InterfaceType         string                  `json:"interfaceType"`
	BaseURL               string                  `json:"baseUrl"`
	APIKey                string                  `json:"apiKey"`
	SecretKey             string                  `json:"secretKey"`
	Headers               []OutboundHeader        `json:"headers"`
	Model                 string                  `json:"model"`
	Size                  string                  `json:"size"`
	Quality               string                  `json:"quality"`
	ImageResolution       string                  `json:"imageResolution"`
	ImageParameters       map[string]any          `json:"imageParameters,omitempty"`
	TransparentBackground string                  `json:"transparentBackground"`
	Count                 string                  `json:"count"`
	VideoSeconds          string                  `json:"videoSeconds"`
	VQuality              string                  `json:"vquality"`
	VideoGenerateAudio    string                  `json:"videoGenerateAudio"`
	VideoWatermark        string                  `json:"videoWatermark"`
	ArkPrivateAssetUpload string                  `json:"videoArkPrivateAssetUpload"`
	AudioVoice            string                  `json:"audioVoice"`
	VoiceProfileID        string                  `json:"voiceProfileId,omitempty"`
	AudioMode             string                  `json:"audioMode"`
	AudioFormat           string                  `json:"audioFormat"`
	AudioSpeed            string                  `json:"audioSpeed"`
	AudioInstructions     string                  `json:"audioInstructions"`
	AudioLanguage         string                  `json:"audioLanguage"`
	AudioDialect          string                  `json:"audioDialect"`
	SystemPrompt          string                  `json:"systemPrompt"`
	CapabilityConfig      *ModelCapabilityConfig  `json:"capabilityConfig"`
	WorkflowID            string                  `json:"workflowId"`
	WebappID              string                  `json:"webappId"`
	WorkflowJSON          map[string]interface{}  `json:"workflowJson"`
	WorkflowFields        []WorkflowField         `json:"workflowFields"`
	RunningHubUseWallet   bool                    `json:"runningHubUseWallet"`
	RunningHubWalletKey   string                  `json:"runningHubWalletApiKey"`
	RunningHubUploadKey   string                  `json:"runningHubUploadApiKey"`
}

const providerHTTPTimeout = 5 * time.Minute

const videoPollTimeout = time.Hour

const maxProviderResponseBytes int64 = 64 << 20

type providerMedia struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	DataURL          string `json:"dataUrl"`
	URL              string `json:"url"`
	StorageKey       string `json:"storageKey"`
	SourceResourceID string `json:"sourceResourceId,omitempty"`
	Role             string `json:"role,omitempty"`
	SlotKey          string `json:"slotKey,omitempty"`
	MimeType         string `json:"mimeType"`
	Bytes            int64  `json:"bytes"`
	Width            int    `json:"width"`
	Height           int    `json:"height"`
	DurationMs       int64  `json:"durationMs"`
}

type imageResponse struct {
	Data  []map[string]interface{} `json:"data"`
	Error *providerError           `json:"error"`
	Code  *int                     `json:"code"`
	Msg   string                   `json:"msg"`
}

func (s *Service) processCanvasGenerationTask(ctx context.Context, userID string, taskProjectID string, taskType string, fallbackPrompt string, rawInput string) (map[string]interface{}, error) {
	input, err := parseCanvasGenerationTaskInput(taskType, fallbackPrompt, rawInput)
	if err != nil {
		return nil, err
	}
	promptTemplateOperation, err := s.prepareCanvasGenerationPrompt(userID, &input)
	if err != nil {
		return nil, err
	}
	ctx, err = s.prepareCanvasGenerationRuntime(ctx, userID, &input)
	if err != nil {
		return nil, err
	}
	cleanup := s.setupCanvasTextStreaming(ctx, userID, taskType, &input)
	defer cleanup()
	if result, handled, err := s.runWorkflowCanvasGeneration(ctx, userID, &input); handled {
		return result, err
	}
	if err := s.validateCanvasGenerationRequest(ctx, userID, taskProjectID, &input); err != nil {
		return nil, err
	}
	if err := s.prepareCanvasGenerationReferences(ctx, userID, &input); err != nil {
		return nil, err
	}
	return s.dispatchCanvasGenerationTask(ctx, userID, promptTemplateOperation, input)
}

func parseCanvasGenerationTaskInput(taskType, fallbackPrompt, rawInput string) (canvasGenerationInput, error) {
	var input canvasGenerationInput
	if err := json.Unmarshal([]byte(rawInput), &input); err != nil {
		return input, fmt.Errorf("任务输入解析失败：%w", err)
	}
	if strings.TrimSpace(input.Prompt) == "" {
		input.Prompt = fallbackPrompt
	}
	if input.Mode == "" && strings.HasPrefix(taskType, "video_") {
		input.Mode = "video"
	}
	return input, nil
}

func (s *Service) prepareCanvasGenerationPrompt(userID string, input *canvasGenerationInput) (string, error) {
	settings, err := parseCanvasGenerationSettings(input.Metadata)
	if err != nil {
		return "", fmt.Errorf("生成任务 metadata 解析失败：%w", err)
	}
	input.settings = settings
	input.settingsReady = true
	promptTemplateOperation := input.settings.PromptTemplate.Operation
	// 视频节点的最终 Prompt 只取输入框内容，不能被分镜模板替换；图片和文本仍沿用模板能力。
	if input.Mode != "video" && promptTemplateOperation != "" {
		values := input.settings.PromptTemplate.Variables
		compiled, compileErr := s.compilePrompt(userID, promptTemplateOperation, values)
		if compileErr != nil {
			return "", fmt.Errorf("编译用户提示词失败：%w", compileErr)
		}
		input.Prompt = compiled.Content
		if input.Mode == "image" && promptTemplateOperation == promptOperationStoryboardFirstFrame {
			input.Prompt = appendStoryboardContinuity(input.Prompt, values["continuityFromPreviousShot"])
		}
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return "", errors.New("prompt is required")
	}
	// 将 @[tool:type:ID:label:icon] 令牌替换为对应工具的提示词文本
	resolved, err := s.ResolveToolMentionTokens(userID, input.Mode, input.Prompt)
	if err != nil {
		return "", err
	}
	input.Prompt = resolved
	return promptTemplateOperation, nil
}

func (s *Service) prepareCanvasGenerationRuntime(ctx context.Context, userID string, input *canvasGenerationInput) (context.Context, error) {
	task, _ := ctx.Value(mediaExecutionTaskKey{}).(model.Task)
	config, err := s.resolveProviderConfig(input.Config, &task)
	if err != nil {
		return ctx, err
	}
	input.Config = config
	if config.releaseWithdrawn && resumedProviderRequestID(ctx) == "" {
		return ctx, errors.New("原任务的插件已撤下，无法创建新的上游任务")
	}
	ctx = withProtocolRegistry(ctx, config.registry)
	ctx = s.withGenerationSnapshot(ctx, userID, *input)
	if input.Mode == "text" {
		if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
			// The same capability contract drives provider output limits, billing
			// estimates and Agent context budgeting. Never silently fall back to a
			// transport-specific fixed token count when the model declares one.
			input.MaxOutputTokens = input.Config.CapabilityConfig.Text.MaxOutputTokens
		}
		if requested := input.TextOptions.MaxOutputTokens; requested > 0 {
			if input.MaxOutputTokens <= 0 || requested < input.MaxOutputTokens {
				input.MaxOutputTokens = requested
			}
		}
	}
	return ctx, nil
}

func (s *Service) setupCanvasTextStreaming(ctx context.Context, userID, taskType string, input *canvasGenerationInput) func() {
	if input.Mode != "text" || !strings.HasPrefix(taskType, "canvas_text") {
		return func() {}
	}
	requestedStream := input.TextOptions.Stream == nil || *input.TextOptions.Stream
	supportsStream := input.Config.CapabilityConfig == nil || input.Config.CapabilityConfig.Text == nil || input.Config.CapabilityConfig.Text.Streaming == nil || *input.Config.CapabilityConfig.Text.Streaming
	input.StreamText = requestedStream && supportsStream
	if !input.StreamText {
		return func() {}
	}
	textPublisher := newTaskTextStreamPublisher(s, userID, taskExecutionID(ctx))
	var reasoningPublisher *taskTextStreamPublisher
	if input.AgentRequests != nil {
		textPublisher = newCloudAgentStreamPublisher(s, userID, taskExecutionID(ctx), "assistant_delta")
		reasoningPublisher = newCloudAgentStreamPublisher(s, userID, taskExecutionID(ctx), "reasoning_delta")
		input.OnReasoningDelta = reasoningPublisher.Publish
	}
	input.OnTextDelta = textPublisher.Publish
	return func() {
		textPublisher.Close()
		if reasoningPublisher != nil {
			reasoningPublisher.Close()
		}
	}
}

func (s *Service) runWorkflowCanvasGeneration(ctx context.Context, userID string, input *canvasGenerationInput) (map[string]interface{}, bool, error) {
	if !isWorkflowProviderInterface(input.Config.InterfaceType) {
		return nil, false, nil
	}
	if err := s.RequireWorkflowPluginForInterface(input.Config.InterfaceType); err != nil {
		return nil, true, err
	}
	if err := validateWorkflowProviderPromptLength(*input); err != nil {
		return nil, true, err
	}
	if err := validateWorkflowProviderConfig(input.Mode, input.Config); err != nil {
		return nil, true, err
	}
	// 工作流参数由工作流字段定义校验，普通模型能力配置不能覆盖它们。
	if resumedProviderRequestID(ctx) == "" {
		if err := s.hydrateGenerationMedia(userID, input, providerMediaHydrationPolicy{}); err != nil {
			return nil, true, err
		}
	}
	result, err := s.runWorkflowProviderTask(ctx, *input)
	return result, true, err
}

func (s *Service) validateCanvasGenerationRequest(ctx context.Context, userID, taskProjectID string, input *canvasGenerationInput) error {
	if input.Mode == "image" && input.Metadata != nil {
		if err := s.applyGenerationStyleProfile(userID, taskProjectID, input); err != nil {
			return err
		}
	}
	if input.Config.APIFormat == "gemini" && input.Config.InterfaceType != string(model.ChannelInterfaceGeminiVeo) && input.Config.InterfaceType != string(model.ChannelInterfaceGeminiImage) {
		_, hasDeclarativeAgent := agentProtocolAdapterForContext(ctx, input.Config.InterfaceType)
		if input.AgentRequests == nil || !hasDeclarativeAgent {
			return errors.New("后端任务队列暂不支持该 Gemini 调用格式，请选择已安装的 Gemini 协议插件")
		}
	}
	if strings.TrimSpace(input.Config.BaseURL) == "" || strings.TrimSpace(input.Config.APIKey) == "" || strings.TrimSpace(input.Config.Model) == "" {
		return errors.New("后端生成任务缺少 Base URL、API Key 或模型名")
	}
	if err := validateGenerationInterfaceWithRegistry(input.Config.registry, input.Mode, input.Config.InterfaceType); err != nil {
		return err
	}
	if adapter, ok := protocolAdapterForContext(ctx, input.Config.InterfaceType); ok && protocolAuthUsesSecretKey(adapter.Metadata().Auth) && strings.TrimSpace(input.Config.SecretKey) == "" {
		return fmt.Errorf("%s 协议缺少 Secret Key，请在渠道中配置后重试", adapter.Metadata().Name)
	}
	if input.Config.ChannelID == "" && (input.Mode == "image" || input.Mode == "video") {
		capability, err := customMediaCapability(input.Mode, input.Config, input.Config.registry)
		if err != nil {
			return err
		}
		input.Config.CapabilityConfig = capability
	}
	switch input.Mode {
	case "image":
		return validateResolvedImageCapability(input)
	case "video":
		return validateResolvedVideoCapability(input)
	}
	return nil
}

func (s *Service) prepareCanvasGenerationReferences(ctx context.Context, userID string, input *canvasGenerationInput) error {
	finalizingDraft := input.Mode == "video" && input.settings.Video.DraftProviderTaskID != ""
	if !finalizingDraft {
		if err := s.validateArkPortraitReferences(userID, input); err != nil {
			return err
		}
	}
	if resumedProviderRequestID(ctx) == "" && !finalizingDraft {
		if err := validateReferenceTransportProtocol(ctx, *input); err != nil {
			return err
		}
		mediaPolicy := providerMediaHydrationPolicyFor(ctx, *input)
		if err := s.hydrateGenerationMedia(userID, input, mediaPolicy); err != nil {
			return err
		}
		if err := s.prepareArkPrivateAssetReferences(ctx, userID, input); err != nil {
			return err
		}
	}
	if resumedProviderRequestID(ctx) == "" && input.Mode == "video" && input.VideoCapability != nil {
		if err := validateVideoTask(input.VideoCapability, *input); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) dispatchCanvasGenerationTask(ctx context.Context, userID, promptTemplateOperation string, input canvasGenerationInput) (map[string]interface{}, error) {
	switch input.Mode {
	case "image":
		result, taskErr := runImageTask(ctx, input)
		if taskErr == nil {
			taskErr = validateLayeredImageResult(input, result)
		}
		return result, taskErr
	case "text":
		return s.dispatchCanvasTextGenerationTask(ctx, userID, promptTemplateOperation, input)
	case "video":
		return runVideoTask(ctx, input)
	case "audio":
		return s.runVoiceSynthesis(ctx, userID, input)
	default:
		return nil, fmt.Errorf("不支持的生成模式：%s", input.Mode)
	}
}

func (s *Service) dispatchCanvasTextGenerationTask(ctx context.Context, userID, promptTemplateOperation string, input canvasGenerationInput) (map[string]interface{}, error) {
	if input.AgentRequests != nil {
		resolved, err := resolveAgentResourcePlaceholders(input, true)
		if err != nil {
			return nil, err
		}
		return runAgentToolTask(ctx, resolved)
	}
	var result map[string]interface{}
	var taskErr error
	if draft, ok := ecommercePlanningBatchable(input); ok {
		result, taskErr = runEcommercePlanningBatches(ctx, input, draft)
	} else {
		result, taskErr = runTextTask(ctx, input)
	}
	if taskErr == nil {
		taskErr = s.validateEcommerceWorkbenchResult(userID, input, result)
	}
	if taskErr == nil && promptTemplateOperation != "" {
		taskErr = validatePromptTemplateResult(promptTemplateOperation, result)
	}
	return result, taskErr
}

type providerMediaHydrationPolicy struct {
	forceBase64            bool
	explicitTransport      string
	requireURL             bool
	preferURL              bool
	imageOnly              bool
	compressOversizedImage bool
	compressOversizedToURL bool
	compressMaxEdge        int
	compressQuality        int
	maxBytes               int64
}

func providerMediaHydrationPolicyFor(ctx context.Context, input canvasGenerationInput) providerMediaHydrationPolicy {
	policy := providerMediaHydrationPolicy{preferURL: providerPrefersMediaURLs(input.Config.InterfaceType, input)}
	switch strings.TrimSpace(input.Config.InterfaceType) {
	case string(model.ChannelInterfaceNewAPIVideo), string(model.ChannelInterfaceNewAPIChannel1), string(model.ChannelInterfaceNewAPIChannel2), string(model.ChannelInterfaceVolcengineArkVideo), string(model.ChannelInterfaceVolcengineArkSeedance25), string(model.ChannelInterfaceVolcengineArkAgentPlanVideo), string(model.ChannelInterfaceMiniMaxVideo):
		policy.requireURL = true
		policy.preferURL = true
	}
	if adapter, ok := protocolAdapterForContext(ctx, input.Config.InterfaceType); ok && adapter.Metadata().RequiresPublicMediaURLs {
		policy.requireURL = true
		policy.preferURL = true
	}
	if input.Mask != nil {
		policy.requireURL = false
		policy.preferURL = false
	}
	return policy
}

// providerPrefersMediaURLs 只列出明确接受远程 URL 的协议。
// 需要 multipart/原始字节的协议继续走字节路径，不能为了减少下载而擅自改变请求合同。
func providerPrefersMediaURLs(interfaceType string, input canvasGenerationInput) bool {
	if input.Mask != nil {
		// OpenAI 图片编辑等 multipart 请求需要真实文件字节，遮罩场景不能改发 URL。
		return false
	}
	switch strings.TrimSpace(interfaceType) {
	case string(model.ChannelInterfaceChatCompletion), string(model.ChannelInterfaceOpenAIResponse), string(model.ChannelInterfaceClaudeAPI),
		string(model.ChannelInterfaceGrokImage), string(model.ChannelInterfaceVolcengineArkImage), string(model.ChannelInterfaceVolcengineArkAgentPlanImage),
		string(model.ChannelInterfaceXAIVideo), string(model.ChannelInterfaceNovitaVideo),
		string(model.ChannelInterfaceMiniMaxVideo), string(model.ChannelInterfaceNewAPIVideo),
		string(model.ChannelInterfaceNewAPIChannel1), string(model.ChannelInterfaceNewAPIChannel2),
		string(model.ChannelInterfaceVolcengineArkVideo), string(model.ChannelInterfaceVolcengineArkSeedance25), string(model.ChannelInterfaceVolcengineArkAgentPlanVideo),
		string(model.ChannelInterfaceDoubaoStreamingTTS):
		return true
	}
	if isGrokVideoConfig(input.Config) || isSeedanceVideoConfig(input.Config) || isArkPlanVideoConfig(input.Config) {
		return true
	}
	return false
}

func (s *Service) resolveProviderConfig(config providerConfig, task *model.Task) (providerConfig, error) {
	userID := ""
	if task != nil {
		userID = task.UserID
	}
	return s.resolveProviderConfigForUser(userID, config, task)
}

func (s *Service) resolveProviderConfigForUser(userID string, config providerConfig, task *model.Task) (providerConfig, error) {
	config.registry = s.protocolRegistry()
	if isRunningHubInterface(config.InterfaceType) && strings.TrimSpace(config.BaseURL) == "" {
		config.BaseURL = "https://www.runninghub.cn"
	}
	channelID := strings.TrimSpace(config.ChannelID)
	if channelID == "" {
		channelID = systemChannelIDFromBaseURL(config.BaseURL)
	}
	if channelID == "" {
		if _, err := ValidateOutboundURL(config.BaseURL); err != nil {
			return providerConfig{}, err
		}
		headers, err := NormalizeOutboundHeaders(config.Headers)
		config.Headers = headers
		return config, err
	}
	channel, err := s.SystemChannel(channelID)
	if err != nil {
		return providerConfig{}, errors.New("系统渠道不存在或已停用")
	}
	modelKey := strings.TrimPrefix(strings.TrimSpace(config.ChannelModelKey), "models/")
	requestedModel := strings.TrimPrefix(strings.TrimSpace(config.Model), "models/")
	if modelKey == "" {
		modelKey = requestedModel
	}
	if _, err := ValidateOutboundURLWithProxy(channel.BaseURL, channel.ProxyURL); err != nil {
		return providerConfig{}, err
	}
	config.ChannelID = channel.ID
	config.APIFormat = channel.APIFormat
	var channelModel *model.ChannelModel
	var binding taskProtocolBinding
	if task != nil && task.ProtocolBindingJSON != "" {
		binding, err = decodeTaskProtocolBinding(task.ProtocolBindingJSON)
		if err != nil {
			return providerConfig{}, err
		}
		channelModel, err = s.repo.ChannelModelByID(channel.ID, binding.ChannelModelID)
	} else {
		if modelKey == "" {
			return providerConfig{}, InvalidModelSelection("请选择系统渠道模型")
		}
		channelModel, err = s.repo.ChannelModelByKey(channel.ID, modelKey)
	}
	if err != nil || !channelModel.Enabled {
		// ModelsJSON 只是旧渠道表上的目录缓存。SKU 合并后它不能代表可执行模型，
		// 唯一授权来源必须是已启用的 channel_models 记录。
		return providerConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	if channelModel.Protocol == "" && binding.Digest == "" {
		return providerConfig{}, errors.New("当前模型尚未配置请求协议")
	}
	if binding.Digest != "" {
		config.registry, err = s.boundChannelModel(binding, channel, channelModel, &config)
	} else {
		if task != nil && (len(modelProtocolReleases(config.registry, string(channelModel.Protocol))) > 1 || config.InterfaceType != "" && config.InterfaceType != string(channelModel.Protocol)) {
			return providerConfig{}, errors.New("历史任务缺少可核验的插件版本，请核对原始请求")
		}
		var release protocol.ProviderRelease
		release, err = selectModelRelease(config.registry, string(channelModel.Protocol), channelModel.ProtocolRelease)
		config.registry = release.Registry
	}
	if err != nil {
		return providerConfig{}, err
	}
	profile, err := DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return providerConfig{}, err
	}
	capability := normalizeCapability(channelModel.Capability)
	if profile != nil || capability == "text" || config.pinned {
		profile, err = NormalizeModelCapabilityConfigForModel(capability, string(channelModel.Protocol), firstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey), profile, config.registry)
		if err != nil {
			return providerConfig{}, InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
	}
	config.CapabilityConfig = profile
	providerModelKey := strings.TrimPrefix(strings.TrimSpace(config.ProviderModelKey), "models/")
	if !config.pinned && config.PriceTierID != "" {
		matched := false
		for _, tier := range channelModel.PriceTiers {
			if tier.ID == config.PriceTierID && tier.Enabled && tier.PriceConfigured {
				providerModelKey = firstNonEmpty(providerModelKey, tier.ProviderModelKey)
				matched = true
				break
			}
		}
		if !matched {
			return providerConfig{}, errors.New("当前模型规格价格档已更新，请重新创建任务")
		}
	} else if !config.pinned && modelKey != "" && requestedModel != "" && modelKey != requestedModel {
		return providerConfig{}, errors.New("系统渠道模型标识不一致")
	}
	config.InterfaceType = string(channelModel.Protocol)
	config.APIFormat = channelAPIFormatForProtocol(channel.APIFormat, channelModel.Protocol)
	config.BaseURL = channel.BaseURL
	config.APIKey = channel.APIKey
	if userID != "" {
		zenoKey, bound, zenoErr := s.resolveUserZenoAPIKey(userID, channel)
		if zenoErr != nil {
			return providerConfig{}, zenoErr
		}
		if bound && zenoKey != "" {
			config.APIKey = zenoKey
		}
	}
	config.SecretKey = channel.SecretKey
	config.Headers, err = ParseOutboundHeadersJSON(channel.HeadersJSON)
	if err != nil {
		return providerConfig{}, err
	}
	channelTransport, err := s.channelMediaTransport(channel.ID)
	if err != nil {
		return providerConfig{}, err
	}
	var modelTransport *ReferenceMediaTransport
	if profile != nil {
		modelTransport = profile.MediaTransport
	}
	config.mediaTransport = resolveReferenceMediaTransport(channelTransport, modelTransport)
	config.ChannelModelKey = modelKey
	config.ProviderModelKey = providerModelKey
	config.Model = firstNonEmpty(providerModelKey, channelModel.ProviderModelKey, modelKey)
	return config, nil
}

// channelAPIFormatForProtocol 以模型协议而不是客户端缓存决定鉴权和请求封装格式。
// 同一系统渠道可以挂载不同协议的模型，因此渠道级 APIFormat 只能作为协议缺失时的兼容值。
func channelAPIFormatForProtocol(channelDefault string, protocol model.ChannelInterfaceType) string {
	switch protocol {
	case model.ChannelInterfaceGeminiVeo, model.ChannelInterfaceGeminiImage:
		return "gemini"
	case model.ChannelInterfaceClaudeAPI:
		return "claude"
	case "":
		return strings.TrimSpace(channelDefault)
	default:
		return "openai"
	}
}

func providerChannelModelKey(config providerConfig) string {
	return strings.TrimPrefix(strings.TrimSpace(firstNonEmpty(config.ChannelModelKey, config.Model)), "models/")
}

func systemChannelIDFromBaseURL(baseURL string) string {
	value := strings.TrimSpace(baseURL)
	lowerValue := strings.ToLower(value)
	for _, marker := range []string{"/api/ai/system/", "/api/"} {
		index := strings.LastIndex(lowerValue, marker)
		if index < 0 {
			continue
		}
		id := strings.Trim(value[index+len(marker):], "/")
		if queryIndex := strings.IndexAny(id, "?#"); queryIndex >= 0 {
			id = id[:queryIndex]
		}
		if slash := strings.Index(id, "/"); slash >= 0 {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		switch strings.ToLower(id) {
		case "v1", "v1beta", "v2", "v3", "plan", "ai":
			continue
		default:
			return id
		}
	}
	return ""
}

func openAIImageInputURL(media providerMedia) (string, error) {
	return typedProviderMediaURL(media, "data:image/", "参考图片 MIME 类型无效，请重新读取或上传图片", "OpenAI 文本多模态参考图片需要公网 URL 或 base64 data URL")
}

func openAIVideoInputURL(media providerMedia) (string, error) {
	return typedProviderMediaURL(media, "data:video/", "参考视频 MIME 类型无效，请重新读取或上传视频", "文本多模态参考视频需要公网 URL 或 base64 data URL")
}

func typedProviderMediaURL(media providerMedia, dataPrefix, invalidMIMEMsg, missingURLMsg string) (string, error) {
	value := strings.TrimSpace(media.DataURL)
	if strings.HasPrefix(value, dataPrefix) {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New(invalidMIMEMsg)
	}
	value = strings.TrimSpace(media.URL)
	if strings.HasPrefix(value, dataPrefix) || isPublicMediaURL(value) {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New(invalidMIMEMsg)
	}
	return "", errors.New(missingURLMsg)
}

func collectOpenAIImageInputURLs(images []providerMedia) ([]string, error) {
	urls := make([]string, 0, len(images))
	for _, image := range images {
		value, err := openAIImageInputURL(image)
		if err != nil {
			return nil, err
		}
		urls = append(urls, value)
	}
	return urls, nil
}

// parseBase64DataURL 解析标准 data:<mime>;base64,<payload> 字符串。
func parseBase64DataURL(value string) (mimeType string, encoded string, ok bool) {
	header, payload, found := strings.Cut(value, ",")
	if !found || !strings.HasPrefix(header, "data:") || payload == "" {
		return "", "", false
	}
	if !strings.HasSuffix(strings.ToLower(header), ";base64") {
		return "", "", false
	}
	mimeType = header[len("data:") : len(header)-len(";base64")]
	if mimeType == "" {
		return "", "", false
	}
	return mimeType, payload, true
}

func decodeProviderDataURL(value string) (string, []byte, error) {
	mimeType, encoded, ok := parseBase64DataURL(value)
	if !ok {
		return "", nil, errors.New("data URL 格式无效")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	return mimeType, data, err
}

func unwrapDataObject(payload map[string]interface{}) map[string]interface{} {
	if data, ok := payload["data"].(map[string]interface{}); ok {
		return data
	}
	return payload
}

// extractJSONTaskID 依次从顶层与 data 嵌套对象提取上游任务 ID。
func extractJSONTaskID(payload map[string]interface{}, keys ...string) (string, error) {
	id, err := firstJSONString(payload, keys...)
	if err != nil || id != "" {
		return id, err
	}
	if data, ok := payload["data"].(map[string]interface{}); ok {
		return firstJSONString(data, keys...)
	}
	return "", nil
}

func dataURL(mimeType string, data []byte) string {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + strings.Split(mimeType, ";")[0] + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// stringField 只读取异构上游 JSON 中的可选字符串：缺失或 null 返回空串，存在但类型错误也不强制转换。
// task ID 等必填标识必须使用 firstJSONString，让类型错误显式失败。
func stringField(payload map[string]interface{}, key string) string {
	value, err := optionalJSONString(payload, key)
	if err != nil {
		return ""
	}
	return value
}

func withSystemPrompt(config providerConfig, prompt string) string {
	systemPrompt := strings.TrimSpace(config.SystemPrompt)
	if systemPrompt == "" {
		return prompt
	}
	return systemPrompt + "\n\n" + prompt
}

func metadataString(metadata map[string]interface{}, key string) string {
	return strings.TrimSpace(stringField(metadata, key))
}
