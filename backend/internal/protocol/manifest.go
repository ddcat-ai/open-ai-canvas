package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type ManifestOperation struct {
	Method              string             `json:"method"`
	Path                string             `json:"path"`
	IntervalSeconds     *int               `json:"intervalSeconds,omitempty"`
	PathTemplate        any                `json:"pathTemplate,omitempty"`
	OriginPath          bool               `json:"originPath,omitempty"`
	ContentType         string             `json:"contentType,omitempty"`
	ContentTypeTemplate any                `json:"contentTypeTemplate,omitempty"`
	Headers             map[string]any     `json:"headers,omitempty"`
	Query               map[string]any     `json:"query,omitempty"`
	Body                any                `json:"body,omitempty"`
	Fields              map[string]string  `json:"fields,omitempty"`
	Files               []ManifestFilePart `json:"files,omitempty"`
}

// ManifestUpload 声明“先上传素材、再按上游素材 ID 引用”的前置步骤。宿主在 create 之前
// 对 Kinds 内的每个输入媒体执行一次该请求（模板里可用 media.* 引用当前媒体），
// 用 ID 表达式从响应取出上游素材 ID，写入 media.uploadId 供 create 模板引用。
// 恢复已有上游任务时不会重复上传。
type ManifestUpload struct {
	ManifestOperation
	Kinds []string `json:"kinds"`
	ID    any      `json:"id"`
}

type ManifestReceipt struct {
	ManifestOperation
	ReceiptPolicy
	TaskID any `json:"taskId"`
	State  any `json:"state"`
}

type ReceiptPolicy struct {
	PendingConflictCode string `json:"pendingConflictCode,omitempty"`
	RetryAfterNotFound  bool   `json:"retryAfterNotFound,omitempty"`
}

type ManifestFilePart struct {
	Name     string `json:"name"`
	Source   any    `json:"source"`
	Filename any    `json:"filename,omitempty"`
	MIMEType any    `json:"mimeType,omitempty"`
}

type ManifestResponse struct {
	TaskIDPaths     []string `json:"taskIdPaths,omitempty"`
	StatusPaths     []string `json:"statusPaths,omitempty"`
	ErrorPaths      []string `json:"errorPaths,omitempty"`
	MessagePaths    []string `json:"messagePaths,omitempty"`
	TextPaths       []string `json:"textPaths,omitempty"`
	ReasoningPaths  []string `json:"reasoningPaths,omitempty"`
	ResultURLPaths  []string `json:"resultUrlPaths,omitempty"`
	ResultPaths     []string `json:"resultPaths,omitempty"`
	ResultKind      string   `json:"resultKind,omitempty"`
	ResultEphemeral bool     `json:"resultEphemeral,omitempty"`
	// BinaryPayload 表示 create 同步返回二进制媒体（如 /audio/speech 的音频流）。
	// 声明式解析会把整个响应体包装为对应能力的单个媒体结果，不做 JSON 路径提取。
	BinaryPayload bool `json:"binaryPayload,omitempty"`
	// StreamedJSONAudio 表示 create 返回由连续 JSON 对象组成的 HTTP chunked 音频流；
	// 每个对象可携带 data（Base64 音频片段）、code/message 和 usage。
	StreamedJSONAudio bool `json:"streamedJsonAudio,omitempty"`
	TaskID            any  `json:"taskId,omitempty"`
	Status            any  `json:"status,omitempty"`
	Message           any  `json:"message,omitempty"`
	// Stage 映射上游可读的排队/生成阶段文案，宿主只用于任务进度展示。
	Stage any `json:"stage,omitempty"`
	// QueueAhead 映射排在本任务前面的条数；分离式回查据此拉长回查间隔，减少长队列下的无效查询。
	QueueAhead any `json:"queueAhead,omitempty"`
	Text       any `json:"text,omitempty"`
	Reasoning  any `json:"reasoning,omitempty"`
	Images     any `json:"images,omitempty"`
	Videos     any `json:"videos,omitempty"`
	Audios     any `json:"audios,omitempty"`
	Usage      any `json:"usage,omitempty"`
}

// ManifestAgentResponse describes the provider response shape for a
// tool-capable text request. Tool call paths are resolved against each item in
// ToolCallsPath.
type ManifestAgentResponse struct {
	TextPaths              []string `json:"textPaths,omitempty"`
	ReasoningPaths         []string `json:"reasoningPaths,omitempty"`
	ToolCallsPath          string   `json:"toolCallsPath,omitempty"`
	ToolCallIDPaths        []string `json:"toolCallIdPaths,omitempty"`
	ToolCallNamePaths      []string `json:"toolCallNamePaths,omitempty"`
	ToolCallArgsPaths      []string `json:"toolCallArgumentsPaths,omitempty"`
	ToolCallSignaturePaths []string `json:"toolCallThoughtSignaturePaths,omitempty"`
}

// AdapterResolver is used by the host to bind a shipped execution engine to a
// manifest. Uploaded plugins must use the declarative path; host bindings are
// reserved for manifests shipped with the application.
type AdapterResolver func(string) (Adapter, bool)

func LoadInstalledPlugin(data []byte, resolve AdapterResolver) (Adapter, error) {
	adapters, err := LoadInstalledProviders(data, resolve)
	if err != nil {
		return nil, err
	}
	if len(adapters) == 0 {
		return nil, fmt.Errorf("plugin does not provide an executable provider")
	}
	return adapters[0], nil
}

// LoadInstalledProviders loads every provider contribution from one plugin
// package. The package remains the lifecycle and permission unit; providers
// are separate execution entries in the runtime index.
func LoadInstalledProviders(data []byte, resolve AdapterResolver) ([]Adapter, error) {
	manifest, err := decodeManifest(data)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.TrimSpace(manifest.Runtime.Backend), "host:") {
		if len(manifest.Contributes.Providers) != 1 {
			return nil, fmt.Errorf("host-backed plugin must declare exactly one provider")
		}
		if resolve == nil {
			return nil, fmt.Errorf("plugin %q requires a host execution engine", manifest.Metadata.ID)
		}
		name := strings.TrimPrefix(strings.TrimSpace(manifest.Runtime.Backend), "host:")
		adapter, ok := resolve(name)
		if !ok {
			return nil, fmt.Errorf("plugin host execution %q is unavailable", name)
		}
		if err := ValidateManifest(manifest); err != nil {
			return nil, err
		}
		if err := normalizeManifest(&manifest); err != nil {
			return nil, err
		}
		return []Adapter{metadataAdapter{metadata: manifest.Metadata, delegate: adapter}}, nil
	}
	if len(manifest.Contributes.Providers) == 0 {
		adapter, err := loadDeclarativeManifest(manifest)
		if err != nil {
			return nil, err
		}
		return []Adapter{adapter}, nil
	}
	result := make([]Adapter, 0, len(manifest.Contributes.Providers))
	for index := range manifest.Contributes.Providers {
		adapter, err := loadDeclarativeManifestProvider(manifest, index)
		if err != nil {
			return nil, err
		}
		result = append(result, adapter)
	}
	return result, nil
}

func validatePluginMetadata(metadata Metadata) error {
	if strings.TrimSpace(metadata.ID) == "" || strings.TrimSpace(metadata.Version) == "" || !validManifestIdentifier(metadata.ID) {
		return fmt.Errorf("protocol plugin metadata is invalid")
	}
	if len(metadata.Categories) == 0 || len(metadata.Scopes) == 0 {
		return fmt.Errorf("protocol plugin metadata requires categories and scopes")
	}
	for _, capability := range metadata.Categories {
		if capability != CapabilityText && capability != CapabilityImage && capability != CapabilityVideo && capability != CapabilityAudio {
			return fmt.Errorf("unsupported protocol capability %q", capability)
		}
	}
	for _, scope := range metadata.Scopes {
		switch scope {
		case SurfaceAdminSystemChannel, SurfaceUserCustomChannel, SurfaceCanvas, SurfaceCreation, SurfaceAgent:
		default:
			return fmt.Errorf("unsupported protocol scope %q", scope)
		}
	}
	return nil
}

type metadataAdapter struct {
	metadata Metadata
	delegate Adapter
}

func (a metadataAdapter) Metadata() Metadata { return a.metadata }

func (a metadataAdapter) AgentAvailable() bool {
	capability, ok := a.delegate.(AgentCapability)
	return ok && capability.AgentAvailable()
}

func (a metadataAdapter) ResultAvailable() bool {
	capability, ok := a.delegate.(ResultCapability)
	return ok && capability.ResultAvailable()
}

func (a metadataAdapter) BuildCreate(ctx context.Context, c RequestContext) (RequestSpec, error) {
	return a.delegate.BuildCreate(ctx, c)
}

func (a metadataAdapter) ParseCreate(ctx context.Context, body []byte) (CreateResult, error) {
	return a.delegate.ParseCreate(ctx, body)
}

func (a metadataAdapter) BuildPoll(ctx context.Context, c PollContext) (RequestSpec, error) {
	return a.delegate.BuildPoll(ctx, c)
}

func (a metadataAdapter) ParsePoll(ctx context.Context, c PollContext, body []byte) (PollResult, error) {
	return a.delegate.ParsePoll(ctx, c, body)
}

func (a metadataAdapter) BuildCancel(ctx context.Context, c PollContext) (RequestSpec, error) {
	return a.delegate.BuildCancel(ctx, c)
}

func (a metadataAdapter) BuildResult(ctx context.Context, c PollContext) (RequestSpec, error) {
	adapter, ok := a.delegate.(ResultAdapter)
	if !ok {
		return RequestSpec{}, unavailable(a.metadata)
	}
	return adapter.BuildResult(ctx, c)
}

func (a metadataAdapter) BuildAgent(ctx context.Context, c AgentRequestContext) (RequestSpec, error) {
	adapter, ok := a.delegate.(AgentAdapter)
	if !ok {
		return RequestSpec{}, unavailable(a.metadata)
	}
	return adapter.BuildAgent(ctx, c)
}

func (a metadataAdapter) ParseAgent(ctx context.Context, body []byte) (AgentResult, error) {
	adapter, ok := a.delegate.(AgentAdapter)
	if !ok {
		return AgentResult{}, unavailable(a.metadata)
	}
	return adapter.ParseAgent(ctx, body)
}

func LoadManifest(data []byte) (Adapter, error) {
	manifest, err := decodeManifest(data)
	if err != nil {
		return nil, err
	}
	return loadDeclarativeManifest(manifest)
}

func decodeManifest(data []byte) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode plugin manifest: %w", err)
	}
	if err := ValidateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func loadDeclarativeManifest(manifest Manifest) (Adapter, error) {
	manifest.Runtime.Backend = "declarative"
	if err := normalizeManifest(&manifest); err != nil {
		return nil, err
	}
	return manifestAdapter{manifest: manifest}, nil
}

func loadDeclarativeManifestProvider(manifest Manifest, index int) (Adapter, error) {
	manifest.Runtime.Backend = "declarative"
	if err := normalizeManifestForProvider(&manifest, index); err != nil {
		return nil, err
	}
	return manifestAdapter{manifest: manifest}, nil
}

func ValidateManifest(manifest Manifest) error {
	seenSMS := map[string]bool{}
	for _, provider := range manifest.Contributes.SMSProviders {
		if !validManifestIdentifier(provider.ID) || strings.TrimSpace(provider.Label) == "" || seenSMS[provider.ID] {
			return fmt.Errorf("invalid or duplicate SMS provider contribution")
		}
		seenSMS[provider.ID] = true
	}
	if version := strings.TrimSpace(manifest.APIVersion); version != "yingce.plugin/v1" && version != "yingce.plugin/v2" {
		return fmt.Errorf("unsupported protocol manifest apiVersion %q", manifest.APIVersion)
	}
	if strings.TrimSpace(manifest.Metadata.ID) == "" || strings.TrimSpace(manifest.Metadata.Version) == "" {
		return fmt.Errorf("protocol manifest metadata requires id and version")
	}
	if strings.TrimSpace(manifest.Metadata.Name) == "" {
		return fmt.Errorf("protocol manifest metadata requires name")
	}
	if !validManifestIdentifier(manifest.Metadata.ID) {
		return fmt.Errorf("protocol manifest metadata id is invalid")
	}
	if len(manifest.Metadata.Name) > 160 || len(manifest.Metadata.Vendor) > 120 {
		return fmt.Errorf("protocol manifest metadata name or vendor is too long")
	}
	if len(manifest.Contributes.Providers) == 0 && !hasNonProviderContribution(manifest.Contributes) {
		return fmt.Errorf("plugin must declare at least one contribution")
	}
	if backend := strings.TrimSpace(manifest.Runtime.Backend); backend != "" && backend != "declarative" && backend != "rpc" && backend != "wasm" && backend != "trusted-backend" && !strings.HasPrefix(backend, "host:") {
		return fmt.Errorf("unsupported plugin backend %q", backend)
	}
	if len(manifest.Contributes.Providers) == 0 {
		return validatePaymentProviderContributions(manifest)
	}
	providerIDs := make(map[string]struct{}, len(manifest.Contributes.Providers))
	for index, provider := range manifest.Contributes.Providers {
		if strings.TrimSpace(provider.ID) == "" || strings.TrimSpace(provider.Label) == "" || !validManifestIdentifier(provider.ID) {
			return fmt.Errorf("provider contribution %d requires a valid id and label", index)
		}
		if _, exists := providerIDs[provider.ID]; exists {
			return fmt.Errorf("duplicate provider contribution %q", provider.ID)
		}
		providerIDs[provider.ID] = struct{}{}
		if err := ValidateImageParameters(provider.ImageParameters); err != nil {
			return fmt.Errorf("provider %q image parameters: %w", provider.ID, err)
		}
		if rule := provider.VideoReferences; rule != nil {
			if !hasCapability(provider.Capabilities, CapabilityVideo) || !rule.valid() {
				return fmt.Errorf("provider %q has an invalid videoReferences contract", provider.ID)
			}
		}
		for _, parameter := range provider.ImageParameters {
			if parameter.Binding == "" {
				return fmt.Errorf("provider %q image parameter %s requires a binding", provider.ID, parameter.Name)
			}
			if strings.HasPrefix(parameter.Binding, "providerOptions.") && !strings.HasPrefix(parameter.Binding, "providerOptions."+provider.ID+".") {
				return fmt.Errorf("provider %q image parameter %s must use its own namespace", provider.ID, parameter.Name)
			}
		}
		if len(provider.Capabilities) == 0 || len(provider.Scopes) == 0 {
			return fmt.Errorf("provider contribution %q requires capabilities and scopes", provider.ID)
		}
		switch provider.Kind {
		case "", ProviderKindGeneration:
		case ProviderKindProcessing:
			if len(provider.Capabilities) != 1 || provider.Capabilities[0] == CapabilityText {
				return fmt.Errorf("processing provider %q must declare exactly one media capability", provider.ID)
			}
		default:
			return fmt.Errorf("unsupported provider kind %q", provider.Kind)
		}
		switch operation := manifestProviderImageOperation(manifest.Metadata, provider); operation {
		case "":
		case ImageUpscaleOperation:
			if !provider.Kind.IsProcessing() || provider.Capabilities[0] != CapabilityImage {
				return fmt.Errorf("provider %q imageOperation upscale requires an image processing provider", provider.ID)
			}
			for _, p := range provider.ImageParameters {
				if p.Name == ImageUpscaleModelParameter {
					if p.Type != "string" || len(p.Values) == 0 || !strings.HasPrefix(p.Binding, "providerOptions.") {
						return fmt.Errorf("image upscale provider %q requires a string upscaleModel enum bound to providerOptions", provider.ID)
					}
					for _, option := range p.Values {
						value, _ := option.(string)
						if strings.TrimSpace(value) == "" {
							return fmt.Errorf("image upscale provider %q has an empty upscaleModel option", provider.ID)
						}
					}
					continue
				}
				if p.Required || !(p.Name == ImageUpscaleScale && (p.Type == "number" || p.Type == "integer") || p.Name == ImageUpscaleResolution && p.Type == "string") {
					return fmt.Errorf("image upscale provider %q only accepts scale, targetResolution and upscaleModel parameters, with scale and targetResolution optional", provider.ID)
				}
			}
		default:
			return fmt.Errorf("provider %q has unsupported imageOperation %q", provider.ID, operation)
		}
		for _, capability := range provider.Capabilities {
			if capability != CapabilityText && capability != CapabilityImage && capability != CapabilityVideo && capability != CapabilityAudio {
				return fmt.Errorf("unsupported protocol capability %q", capability)
			}
		}
		for _, scope := range provider.Scopes {
			switch scope {
			case SurfaceAdminSystemChannel, SurfaceUserCustomChannel, SurfaceCanvas, SurfaceCreation, SurfaceAgent:
			default:
				return fmt.Errorf("unsupported protocol scope %q", scope)
			}
		}
		if err := validateManifestOperation(provider.Create, false); err != nil {
			return fmt.Errorf("provider %q create operation: %w", provider.ID, err)
		}
		if receipt := provider.Receipt; receipt != nil {
			if !provider.IdempotentCreate || provider.Poll == nil || !strings.EqualFold(receipt.Method, http.MethodGet) || receipt.TaskID == nil || receipt.State == nil {
				return fmt.Errorf("provider %q receipt requires idempotentCreate, poll, GET, taskId and state mappings", provider.ID)
			}
			if err := validateManifestOperation(receipt.ManifestOperation, false); err != nil {
				return fmt.Errorf("provider %q receipt operation: %w", provider.ID, err)
			}
		}
		if provider.Agent != nil {
			if err := validateManifestOperation(*provider.Agent, false); err != nil {
				return fmt.Errorf("provider %q agent operation: %w", provider.ID, err)
			}
			if provider.AgentResponse == nil {
				return fmt.Errorf("provider %q agent response mapping is required when agent operation is declared", provider.ID)
			}
		}
		if provider.Poll != nil {
			backend := strings.TrimSpace(manifest.Runtime.Backend)
			allowInterval := (backend == "" || backend == "declarative") && !provider.DetachedPolling && hasCapability(provider.Capabilities, CapabilityVideo)
			if err := validateManifestOperation(*provider.Poll, allowInterval); err != nil {
				return fmt.Errorf("provider %q poll operation: %w", provider.ID, err)
			}
		}
		if provider.DetachedPolling && provider.Poll == nil {
			return fmt.Errorf("provider %q detachedPolling requires a poll operation", provider.ID)
		}
		if provider.Upload != nil {
			if err := validateManifestOperation(provider.Upload.ManifestOperation, false); err != nil {
				return fmt.Errorf("provider %q upload operation: %w", provider.ID, err)
			}
			if provider.Upload.ID == nil || len(provider.Upload.Kinds) == 0 {
				return fmt.Errorf("provider %q upload operation requires kinds and id mapping", provider.ID)
			}
			for _, kind := range provider.Upload.Kinds {
				if kind != "image" && kind != "video" && kind != "audio" {
					return fmt.Errorf("provider %q upload kind %q is unsupported", provider.ID, kind)
				}
			}
		}
		if provider.Cancel != nil {
			if err := validateManifestOperation(*provider.Cancel, false); err != nil {
				return fmt.Errorf("provider %q cancel operation: %w", provider.ID, err)
			}
		}
		if provider.Result != nil {
			if err := validateManifestOperation(*provider.Result, false); err != nil {
				return fmt.Errorf("provider %q result operation: %w", provider.ID, err)
			}
		}
		bindingNames := make(map[string]bool, len(provider.RequestBindings))
		if provider.FinalizeDraft != nil {
			if len(provider.VideoDrafts) == 0 {
				return fmt.Errorf("provider %q must declare video drafts to override finalization", provider.ID)
			}
			if err := validateManifestOperation(*provider.FinalizeDraft, false); err != nil {
				return fmt.Errorf("provider %q draft finalization: %w", provider.ID, err)
			}
		}
		for modelID, draft := range provider.VideoDrafts {
			if strings.TrimSpace(modelID) == "" || !hasCapability(provider.Capabilities, CapabilityVideo) ||
				strings.TrimSpace(draft.Resolution) == "" || len(draft.FinalResolutions) == 0 {
				return fmt.Errorf("provider %q has invalid video draft limits for %q", provider.ID, modelID)
			}
			seen := map[string]bool{strings.ToLower(strings.TrimSpace(draft.Resolution)): true}
			for _, resolution := range draft.FinalResolutions {
				key := strings.ToLower(strings.TrimSpace(resolution))
				if key == "" || seen[key] {
					return fmt.Errorf("provider %q has invalid final video resolution for %q", provider.ID, modelID)
				}
				seen[key] = true
			}
		}
		for modelID, output := range provider.VideoOutputs {
			if len(provider.VideoModes[modelID]) == 0 || output.MinSeconds < 1 || output.MaxSeconds < output.MinSeconds || len(output.Resolutions) == 0 {
				return fmt.Errorf("provider %q has invalid video output limits for %q", provider.ID, modelID)
			}
		}
		for modelID, modes := range provider.VideoModes {
			if strings.TrimSpace(modelID) == "" || len(modes) == 0 || !hasCapability(provider.Capabilities, CapabilityVideo) {
				return fmt.Errorf("provider %q has invalid video modes for %q", provider.ID, modelID)
			}
			for operation, limits := range modes {
				if strings.TrimSpace(operation) == "" || limits.MaxImages < 0 || limits.Ratios == nil {
					return fmt.Errorf("provider %q has invalid video mode %q for %q", provider.ID, operation, modelID)
				}
			}
		}
		for _, binding := range provider.RequestBindings {
			if strings.TrimSpace(binding.Name) == "" || strings.ContainsAny(binding.Name, ".[] ") || binding.Value == nil || bindingNames[binding.Name] {
				return fmt.Errorf("provider %q has invalid or duplicate request binding %q", provider.ID, binding.Name)
			}
			bindingNames[binding.Name] = true
		}
		for ruleIndex, rule := range provider.Validations {
			if rule.Assert == nil || strings.TrimSpace(rule.Message) == "" {
				return fmt.Errorf("provider %q validation %d requires assert and message", provider.ID, ruleIndex)
			}
		}
	}
	return validatePaymentProviderContributions(manifest)
}

func validatePaymentProviderContributions(manifest Manifest) error {
	seen := make(map[string]struct{}, len(manifest.Contributes.PaymentProviders))
	for index, provider := range manifest.Contributes.PaymentProviders {
		provider.ID = strings.TrimSpace(provider.ID)
		if provider.ID == "" || strings.TrimSpace(provider.Label) == "" || !validManifestIdentifier(provider.ID) {
			return fmt.Errorf("payment provider contribution %d requires a valid id and label", index)
		}
		if _, exists := seen[provider.ID]; exists {
			return fmt.Errorf("duplicate payment provider contribution %q", provider.ID)
		}
		seen[provider.ID] = struct{}{}
		if strings.TrimSpace(provider.Icon) == "" {
			return fmt.Errorf("payment provider contribution %q requires an icon", provider.ID)
		}
		switch provider.CheckoutMode {
		case "qr_code", "redirect":
		default:
			return fmt.Errorf("payment provider contribution %q has unsupported checkout mode %q", provider.ID, provider.CheckoutMode)
		}
		policy := provider.ExpiryPolicy
		if policy.MinMinutes <= 0 || policy.DefaultMinutes < policy.MinMinutes || policy.MaxMinutes < policy.DefaultMinutes {
			return fmt.Errorf("payment provider contribution %q has invalid expiry policy", provider.ID)
		}
		for _, field := range provider.IdentityFields {
			if strings.TrimSpace(field) == "" || len(field) > 80 {
				return fmt.Errorf("payment provider contribution %q has invalid identity field %q", provider.ID, field)
			}
		}
		for _, response := range []ManifestPaymentResponse{provider.NotificationSuccess, provider.NotificationFailure} {
			if response.Status < 0 || response.Status > 599 {
				return fmt.Errorf("payment provider contribution %q has invalid notification response status", provider.ID)
			}
		}
		methods := make(map[string]struct{}, len(provider.Methods))
		for _, method := range provider.Methods {
			if !ValidPaymentMethodID(method.ID) || strings.TrimSpace(method.Label) == "" {
				return fmt.Errorf("payment provider contribution %q has invalid method %q", provider.ID, method.ID)
			}
			if _, exists := methods[method.ID]; exists {
				return fmt.Errorf("payment provider contribution %q has duplicate method %q", provider.ID, method.ID)
			}
			methods[method.ID] = struct{}{}
		}
		if field := strings.TrimSpace(provider.MethodsField); field != "" && !manifestHasConfigField(manifest, field) {
			return fmt.Errorf("payment provider contribution %q methods field %q is not a configuration field", provider.ID, field)
		}
	}
	return nil
}

// ValidPaymentMethodID 限定支付方式 ID 为 1-32 位小写字母、数字、- 或 _，且以字母或数字开头；
// 该值会原样作为渠道下单参数，宿主据此拒绝任意字符串。
func ValidPaymentMethodID(value string) bool {
	if len(value) == 0 || len(value) > 32 {
		return false
	}
	for index, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') {
			continue
		}
		if index > 0 && (char == '-' || char == '_') {
			continue
		}
		return false
	}
	return true
}

func manifestHasConfigField(manifest Manifest, name string) bool {
	for _, field := range manifest.Configuration.Fields {
		if field.Name == name {
			return true
		}
	}
	return false
}

func normalizeManifest(manifest *Manifest) error {
	if manifest == nil {
		return fmt.Errorf("plugin manifest is missing")
	}
	if len(manifest.Contributes.Providers) == 0 {
		manifest.Metadata.Execution = manifest.Runtime.Backend
		return nil
	}
	return normalizeManifestForProvider(manifest, 0)
}

func manifestProviderImageOperation(metadata Metadata, provider ManifestProvider) string {
	// Release 3.0.0 was already installed with an implicit upscale operation.
	// Keep its pinned models working without treating other image providers as upscale.
	if provider.ImageOperation == "" && provider.Kind.IsProcessing() && metadata.ID == "comfyui-image-upscale" && provider.ID == metadata.ID && metadata.Version == "3.0.0" {
		return ImageUpscaleOperation
	}
	return provider.ImageOperation
}

func normalizeManifestForProvider(manifest *Manifest, index int) error {
	if manifest == nil || index < 0 || index >= len(manifest.Contributes.Providers) {
		return fmt.Errorf("plugin provider contribution is missing")
	}
	provider := manifest.Contributes.Providers[index]
	manifest.Metadata.ImageOperation = manifestProviderImageOperation(manifest.Metadata, provider)
	manifest.Metadata.PluginID = manifest.Metadata.ID
	manifest.Metadata.ID = provider.ID
	manifest.Metadata.Categories = provider.Capabilities
	manifest.Metadata.Scopes = provider.Scopes
	manifest.Metadata.Parameters = provider.Parameters
	manifest.Metadata.ImageParameters = provider.ImageParameters
	manifest.Metadata.VideoReferences = provider.VideoReferences
	manifest.Metadata.VideoModes = provider.VideoModes
	manifest.Metadata.VideoOutputs = provider.VideoOutputs
	manifest.Metadata.VideoDrafts = provider.VideoDrafts
	manifest.Metadata.Create = operationSummary(provider.Create)
	manifest.Metadata.Agent = operationSummaryPtr(provider.Agent)
	manifest.Metadata.Poll = operationSummaryPtr(provider.Poll)
	manifest.Metadata.PollIntervalSeconds = 0
	if provider.Poll != nil && provider.Poll.IntervalSeconds != nil {
		manifest.Metadata.PollIntervalSeconds = *provider.Poll.IntervalSeconds
	}
	manifest.Metadata.Cancel = operationSummaryPtr(provider.Cancel)
	manifest.Metadata.ContentType = provider.Create.ContentType
	manifest.Metadata.TextWire, manifest.Metadata.AgentWire = "", ""
	if hasCapability(provider.Capabilities, CapabilityText) {
		manifest.Metadata.TextWire = TextWireForPath(provider.Create.Path)
		if provider.Agent != nil {
			manifest.Metadata.AgentWire = TextWireForPath(provider.Agent.Path)
		}
	}
	manifest.Metadata.Auth = provider.Auth
	manifest.Metadata.RequiresPublicMediaURLs = provider.RequiresPublicMediaURLs
	manifest.Metadata.DetachedPolling = provider.DetachedPolling
	manifest.Metadata.IdempotentCreate = provider.IdempotentCreate
	manifest.Metadata.Kind = provider.Kind
	manifest.Metadata.Execution = manifest.Runtime.Backend
	manifest.Create = provider.Create
	manifest.FinalizeDraft = provider.FinalizeDraft
	manifest.Receipt = provider.Receipt
	manifest.Upload = provider.Upload
	manifest.Agent = provider.Agent
	manifest.Poll = provider.Poll
	manifest.Cancel = provider.Cancel
	manifest.ResultOperation = provider.Result
	manifest.Response = provider.Response
	manifest.AgentResponse = provider.AgentResponse
	manifest.Auth = provider.Auth
	manifest.Validations = provider.Validations
	manifest.RequestBindings = provider.RequestBindings
	return nil
}

func hasNonProviderContribution(contributes ManifestContributions) bool {
	if len(contributes.SMSProviders) > 0 {
		return true
	}
	return len(contributes.PaymentProviders) > 0 || len(contributes.Workflows) > 0 || len(contributes.CanvasNodes) > 0 || len(contributes.Transforms) > 0 || len(contributes.Commands) > 0 || len(contributes.AssetSources) > 0 || len(contributes.UsageObservers) > 0 || len(contributes.AICapabilities) > 0 || len(contributes.Agents) > 0 || len(contributes.ImportExport) > 0
}

func operationSummary(operation ManifestOperation) string {
	path := strings.ReplaceAll(operation.Path, "{{model}}", "{model}")
	path = strings.ReplaceAll(path, "{{taskId}}", "{task_id}")
	return strings.ToUpper(operation.Method) + " " + path
}

func operationSummaryPtr(operation *ManifestOperation) string {
	if operation == nil {
		return ""
	}
	return operationSummary(*operation)
}

func validateManifestOperation(operation ManifestOperation, allowPollInterval bool) error {
	if seconds := operation.IntervalSeconds; seconds != nil {
		if !allowPollInterval {
			return fmt.Errorf("intervalSeconds is only supported on a non-detached declarative video poll operation")
		}
		if *seconds < 5 || *seconds > 300 {
			return fmt.Errorf("intervalSeconds must be between 5 and 300")
		}
	}
	method := strings.ToUpper(strings.TrimSpace(operation.Method))
	if method != http.MethodGet && method != http.MethodPost && method != http.MethodDelete && method != http.MethodPut {
		return fmt.Errorf("unsupported HTTP method %q", operation.Method)
	}
	if operation.PathTemplate == nil && !isRelativePath(operation.Path) {
		return fmt.Errorf("path must be relative: %q", operation.Path)
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(defaultValue(operation.ContentType, "application/json"), ";")[0]))
	switch contentType {
	case "application/json", "multipart/form-data", "application/x-www-form-urlencoded", "application/octet-stream", "":
	default:
		return fmt.Errorf("unsupported content type %q", operation.ContentType)
	}
	if len(operation.Files) > 0 && operation.ContentTypeTemplate == nil && contentType != "multipart/form-data" {
		return fmt.Errorf("file parts require multipart/form-data")
	}
	for _, file := range operation.Files {
		if strings.TrimSpace(file.Name) == "" || file.Source == nil {
			return fmt.Errorf("multipart file part requires name and source")
		}
	}
	return nil
}

func manifestError(payload map[string]any, paths ...string) bool {
	for _, path := range paths {
		value := pathValue(payload, path)
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			switch strings.ToLower(strings.TrimSpace(typed)) {
			case "", "0", "ok", "success", "succeeded", "true":
				continue
			default:
				return true
			}
		case float64:
			if typed == 0 {
				continue
			}
			return true
		case float32:
			if typed == 0 {
				continue
			}
			return true
		case int, int8, int16, int32, int64:
			if reflectValueIsZero(typed) {
				continue
			}
			return true
		case uint, uint8, uint16, uint32, uint64:
			if reflectValueIsZero(typed) {
				continue
			}
			return true
		default:
			return true
		}
	}
	return false
}

func reflectValueIsZero(value any) bool {
	switch typed := value.(type) {
	case int:
		return typed == 0
	case int8:
		return typed == 0
	case int16:
		return typed == 0
	case int32:
		return typed == 0
	case int64:
		return typed == 0
	case uint:
		return typed == 0
	case uint8:
		return typed == 0
	case uint16:
		return typed == 0
	case uint32:
		return typed == 0
	case uint64:
		return typed == 0
	default:
		return false
	}
}

// firstPathJSONValue keeps scalar response fields string-like while allowing
// providers to return tool arguments as an object instead of a JSON string.
// The platform tool contract always stores arguments as JSON text.
func firstPathJSONValue(payload map[string]any, paths ...string) string {
	for _, path := range paths {
		value := pathValue(payload, path)
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		case nil:
			continue
		default:
			encoded, err := json.Marshal(typed)
			if err == nil && len(encoded) > 0 {
				return string(encoded)
			}
		}
	}
	return ""
}

func setMapPath(target map[string]any, path string, value any) {
	parts := strings.Split(strings.Trim(path, "."), ".")
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	if len(parts) > 0 {
		current[parts[len(parts)-1]] = value
	}
}

func isRelativePath(path string) bool {
	parsed, err := url.Parse(strings.TrimSpace(path))
	return err == nil && parsed.Path != "" && strings.HasPrefix(parsed.Path, "/") && !strings.HasPrefix(parsed.Path, "//") && parsed.Host == "" && parsed.User == nil && parsed.Scheme == ""
}

func validManifestIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 96 {
		return false
	}
	for index, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			if index == 0 && (char == '-' || char == '_' || char == '.') {
				return false
			}
			continue
		}
		return false
	}
	return true
}
