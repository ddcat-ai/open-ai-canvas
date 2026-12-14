package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"yingce/backend/internal/model"
	protocolcontract "yingce/backend/internal/protocol"
)

// ModelCapabilityConfig 是模型能力声明，不包含供应商字段名；协议适配器负责把统一参数映射到上游请求。
type ModelCapabilityConfig struct {
	MediaTransport *ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	Version        int                      `json:"version"`
	Text           *TextCapabilityConfig    `json:"text,omitempty"`
	Image          *ImageCapabilityConfig   `json:"image,omitempty"`
	Video          *VideoCapabilityConfig   `json:"video,omitempty"`
}

type TextCapabilityConfig struct {
	// Streaming controls whether this model accepts upstream SSE text responses.
	// A nil value is treated as true for backwards compatibility with older configs.
	Streaming *bool `json:"streaming,omitempty"`
	// ContextWindowTokens is the provider's total input plus output context window.
	// It is a model contract, not an application transport ceiling.
	ContextWindowTokens int `json:"contextWindowTokens"`
	// MaxOutputTokens is the provider's maximum completion/reasoning budget.
	MaxOutputTokens int                 `json:"maxOutputTokens"`
	References      TextReferenceConfig `json:"references"`
	// Thinking 声明模型支持的思考档位和上游写法；为空时按协议沿用开关语义，见 text_thinking.go。
	Thinking *TextThinkingConfig `json:"thinking,omitempty"`
}

type TextReferenceConfig struct {
	PromptMaxChars int   `json:"promptMaxChars"`
	MaxImages      int   `json:"maxImages"`
	MaxImageBytes  int64 `json:"maxImageBytes"`
	MaxVideos      int   `json:"maxVideos"`
	MaxVideoBytes  int64 `json:"maxVideoBytes"`
}

type ImageCapabilityConfig struct {
	Parameters         []protocolcontract.ImageParameter `json:"parameters"`
	References         ImageReferenceConfig              `json:"references"`
	Size               ImageSizeConfig                   `json:"size"`
	Resolution         ImageResolutionConfig             `json:"resolution"`
	Quality            ImageQualityConfig                `json:"quality"`
	LayeredGeneration  ImageLayeringCapabilityConfig     `json:"layeredGeneration,omitempty"`
	LayerDecomposition ImageLayeringCapabilityConfig     `json:"layerDecomposition,omitempty"`
	// ResolutionUsesQuality is reserved for protocols whose documented quality
	// values are actually resolution tiers (for example Gemini imageSize).
	ResolutionUsesQuality bool               `json:"resolutionUsesQuality,omitempty"`
	TransparentBackground VideoBooleanConfig `json:"transparentBackground"`
	ResponseFormat        ParameterSupport   `json:"responseFormat"`
	OutputFormat          ParameterSupport   `json:"outputFormat"`
	MaxOutputs            int                `json:"maxOutputs"`
}

// ImageLayeringCapabilityConfig exposes prompt-driven raster layer output only on
// channel models whose provider and billing configuration have been verified.
type ImageLayeringCapabilityConfig struct {
	Supported     bool `json:"supported"`
	MinLayers     int  `json:"minLayers"`
	MaxLayers     int  `json:"maxLayers"`
	DefaultLayers int  `json:"defaultLayers"`
}

type ImageReferenceConfig struct {
	PromptMaxChars int   `json:"promptMaxChars"`
	MaxImages      int   `json:"maxImages"`
	MaxImageBytes  int64 `json:"maxImageBytes"`
	MaskSupported  bool  `json:"maskSupported"`
}

type ImageSizeConfig struct {
	Parameter   string            `json:"parameter"`
	Values      []string          `json:"values"`
	Default     string            `json:"default"`
	AllowCustom bool              `json:"allowCustom"`
	Presets     []ImageSizePreset `json:"presets,omitempty"`
	DefaultTier string            `json:"defaultTier,omitempty"`
}

type ImageSizePreset struct {
	Tier   string `json:"tier"`
	Ratio  string `json:"ratio"`
	Size   string `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type ImageQualityConfig struct {
	Supported bool     `json:"supported"`
	Values    []string `json:"values"`
	Default   string   `json:"default"`
}

type ImageResolutionConfig struct {
	Supported bool     `json:"supported"`
	Values    []string `json:"values"`
	Default   string   `json:"default"`
}

type ParameterSupport struct {
	Supported bool   `json:"supported"`
	Default   string `json:"default,omitempty"`
}

type VideoCapabilityConfig struct {
	providerID        string
	providerModel     string
	referenceContract *protocolcontract.VideoReferenceContract
	attachmentsOnly   bool
	References        VideoReferenceConfig                       `json:"references"`
	Duration          VideoDurationConfig                        `json:"duration"`
	DurationSupported *bool                                      `json:"durationSupported,omitempty"`
	Ratios            []string                                   `json:"ratios"`
	DefaultRatio      string                                     `json:"defaultRatio"`
	Resolutions       []string                                   `json:"resolutions"`
	DefaultResolution string                                     `json:"defaultResolution"`
	FixedScreenSpec   *VideoScreenSpecConfig                     `json:"fixedScreenSpec,omitempty"`
	GenerateAudio     VideoBooleanConfig                         `json:"generateAudio"`
	Watermark         VideoBooleanConfig                         `json:"watermark"`
	Operations        []string                                   `json:"operations"`
	DefaultOperation  string                                     `json:"defaultOperation"`
	ModeLimits        map[string]protocolcontract.VideoModeLimit `json:"modeLimits,omitempty"`
	Draft             *protocolcontract.VideoDraftCapability     `json:"draft,omitempty"`
	// Processing 只用于 kind=processing 的视频处理 provider（如画质增强），
	// 生成类模型保持 nil。
	Processing *VideoProcessingConfig `json:"processing,omitempty"`
}

func (video *VideoCapabilityConfig) maxImagesFor(operation string) int {
	capacity := video.References.MaxImages
	if limit, ok := video.ModeLimits[operation]; ok {
		capacity = min(capacity, limit.MaxImages)
	}
	if limit, limited := video.referenceContract.ImageLimit(video.providerModel, operation); limited {
		return min(capacity, limit)
	}
	return capacity
}

const (
	ImageOperationLayeredGeneration = "layered_generation"
	ImageOperationDecomposition     = "layer_decomposition"
	ImageOptionLayerCount           = "layerCount"

	VideoProcessingFPSKeepSource = "keep_source"
	VideoProcessingFPSUserSelect = "user_select"
	// 轮询上限固定 1 小时，按大模型画质增强 RTF≈20 估算，源视频默认不超过 180 秒。
	DefaultVideoProcessingMaxSourceSeconds = 180
	// VideoProcessingOperationEnhance 是画质增强任务的 operation，前后端与价格档共用。
	VideoProcessingOperationEnhance = "enhance"
	VideoProcessingOperationDepth   = "depth"
	MediaKitDepthMaxSourceSeconds   = 600
	// VolcengineMediaKitEnhanceVideoProtocol 是官方插件 volcengine-mediakit 的画质增强 provider。
	VolcengineMediaKitEnhanceVideoProtocol = "volcengine-mediakit-enhance-video"
	VolcengineMediaKitVideoDepthProtocol   = "volcengine-mediakit-video-depth"
)

// VideoProcessingConfig 是视频处理工具的后台配置：帧率策略决定用户是否选择帧率，
// 价格档通过 vquality + fpsBand 选择，按秒计费时按源时长预扣、按实际输出时长结算。
type VideoProcessingConfig struct {
	FPSPolicy        string `json:"fpsPolicy"`
	FPSOptions       []int  `json:"fpsOptions,omitempty"`
	MaxSourceSeconds int    `json:"maxSourceSeconds,omitempty"`
}

type VideoScreenSpecConfig struct {
	Ratios            []string `json:"ratios"`
	DefaultRatio      string   `json:"defaultRatio"`
	Resolutions       []string `json:"resolutions"`
	DefaultResolution string   `json:"defaultResolution"`
}

type VideoReferenceConfig struct {
	PromptMaxChars        int   `json:"promptMaxChars"`
	MinImages             int   `json:"minImages"`
	MaxImages             int   `json:"maxImages"`
	MaxImageBytes         int64 `json:"maxImageBytes"`
	MaxVideos             int   `json:"maxVideos"`
	MaxVideoBytes         int64 `json:"maxVideoBytes"`
	MaxTotalVideoDuration *int  `json:"maxTotalVideoDurationSeconds,omitempty"`
	MaxAudios             int   `json:"maxAudios"`
	MaxAudioBytes         int64 `json:"maxAudioBytes"`
	MaxTotalAudioDuration *int  `json:"maxTotalAudioDurationSeconds,omitempty"`
	// 生产保留的单段参考时长上限（秒），0 表示不限；与上游的总时长上限同时生效。
	MaxVideoDuration int `json:"maxVideoDurationSeconds"`
	MaxAudioDuration int `json:"maxAudioDurationSeconds"`
	// MaxVideoOutputTotal 是「参考视频总时长 + 输出时长」合计上限（秒），0 表示不限；如约起 Lec 的 Wan 3.0 为 30。
	MaxVideoOutputTotal int `json:"maxVideoOutputTotalSeconds,omitempty"`
}

// DefaultVideoPromptMaxChars 是普通视频模型提示词字符数的默认上限。
// 视频提示词由输入框文本、连线内容和技能上下文合成，远长于用户手输内容；
// 默认值过小会把画布工作流正常可用的提示词拦在本地。管理员仍可按模型覆盖。
const DefaultVideoPromptMaxChars = 8000

type VideoDurationConfig struct {
	Selection string `json:"selection"`
	Min       int    `json:"min,omitempty"`
	Max       int    `json:"max,omitempty"`
	Step      int    `json:"step,omitempty"`
	Values    []int  `json:"values,omitempty"`
	Default   int    `json:"default"`
}

type VideoBooleanConfig struct {
	Supported bool `json:"supported"`
	Default   bool `json:"default"`
}

func DecodeModelCapabilityConfig(raw string) (*ModelCapabilityConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var value ModelCapabilityConfig
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, err
	}
	return &value, nil
}

// normalizedChannelModelCapability 按渠道模型绑定的插件版本读取能力配置。
func normalizedChannelModelCapability(channelModel *model.ChannelModel, registries ...*protocolcontract.Registry) (*ModelCapabilityConfig, error) {
	if channelModel == nil {
		return nil, errors.New("渠道模型为空")
	}
	var registry *protocolcontract.Registry
	if len(registries) > 0 && registries[0] != nil {
		release, err := selectModelRelease(registries[0], string(channelModel.Protocol), channelModel.ProtocolRelease)
		if err != nil {
			return nil, err
		}
		registry = release.Registry
	}
	if channelModel.Capability == "audio" {
		return nil, nil
	}
	config, err := DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return nil, fmt.Errorf("解析渠道模型能力配置失败：%w", err)
	}
	return NormalizeModelCapabilityConfigForModel(normalizeCapability(channelModel.Capability), string(channelModel.Protocol), firstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey), config, registry)
}

func NormalizeModelCapabilityConfig(capability string, protocol string, input *ModelCapabilityConfig) (*ModelCapabilityConfig, error) {
	return NormalizeModelCapabilityConfigForModel(capability, protocol, "", input)
}

func customMediaCapability(mode string, config providerConfig, registry *protocolcontract.Registry) (*ModelCapabilityConfig, error) {
	profile := config.CapabilityConfig
	switch mode {
	case "image":
		if profile == nil || profile.Image == nil {
			profile = &ModelCapabilityConfig{Image: DefaultImageCapabilityConfig(config.InterfaceType, config.Model)}
		}
	case "video":
		if profile == nil || profile.Video == nil {
			if config.InterfaceType != string(model.ChannelInterfaceAgnesVideo) {
				return nil, nil
			}
			profile = DefaultModelCapabilityConfigForModel(config.InterfaceType, config.Model)
		}
	}
	return NormalizeModelCapabilityConfigForModel(mode, config.InterfaceType, config.Model, profile, registry)
}

func NormalizeModelCapabilityConfigForModel(capability string, protocol string, modelName string, input *ModelCapabilityConfig, registries ...*protocolcontract.Registry) (*ModelCapabilityConfig, error) {
	if capability == "audio" {
		return nil, nil
	}
	if capability != "text" && capability != "image" && capability != "video" {
		return nil, BadAuthRequest("不支持的渠道模型能力：" + capability)
	}
	var registry *protocolcontract.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	var transport *ReferenceMediaTransport
	if input != nil {
		var err error
		transport, err = normalizeReferenceMediaTransport(input.MediaTransport)
		if err != nil {
			return nil, err
		}
	}
	if capability == "text" {
		if input == nil || input.Text == nil {
			return nil, BadAuthRequest("请配置文本模型能力参数")
		}
		text := *input.Text
		if text.Streaming == nil {
			streaming := true
			text.Streaming = &streaming
		}
		if text.ContextWindowTokens == 0 {
			text.ContextWindowTokens = 128000
		}
		if text.MaxOutputTokens == 0 {
			text.MaxOutputTokens = 16384
		}
		value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Text: &text}
		if err := validateTextCapabilityConfig(value.Text); err != nil {
			return nil, err
		}
		thinking, err := normalizeTextThinkingConfig(text.Thinking, thinkingWireForProtocol(protocol, registry), text.MaxOutputTokens)
		if err != nil {
			return nil, err
		}
		value.Text.Thinking = thinking
		return value, nil
	}
	if capability == "image" {
		if input == nil || input.Image == nil {
			return nil, BadAuthRequest("请配置图片模型能力参数")
		}
		image := *input.Image
		image.Size.Values = slices.Clip(image.Size.Values)
		if image.Parameters == nil {
			normalizeLegacyImageResolutionConfig(protocol, &image)
		}
		var adapter protocolcontract.Adapter
		if registry != nil {
			adapter, _ = registry.Resolve(protocol)
		}
		if adapter != nil {
			metadata := adapter.Metadata()
			if err := resolveImageCapabilityParameters(&image, metadata.ImageParameters, modelName, metadata.Create); err != nil {
				return nil, err
			}
		} else if err := protocolcontract.ValidateImageParameters(image.Parameters); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
		if image.Parameters != nil {
			projectImageParameters(&image)
		} else {
			image.ResolutionUsesQuality = strings.TrimSpace(protocol) == string(model.ChannelInterfaceGeminiImage)
			fillMissingImageSizePresets(&image, protocol)
		}
		normalizeImageLayeringCapabilityBounds(&image.LayeredGeneration)
		normalizeImageLayeringCapabilityBounds(&image.LayerDecomposition)
		value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Image: &image}
		if err := validateImageCapabilityConfig(value.Image); err != nil {
			return nil, err
		}
		return value, nil
	}
	if input == nil || input.Video == nil {
		return nil, BadAuthRequest("请配置视频模型能力参数")
	}
	// 已保存和提交的能力由管理员决定；仅供应商硬限制（TopView 时长、约起 Seedance 参考素材合计时长未配置时）在服务端补齐或收紧。
	video := input.Video
	if model.ChannelInterfaceType(strings.TrimSpace(protocol)) != model.ChannelInterfaceAgnesVideo {
		video = applyModelSpecificVideoCapability(video, protocol, modelName)
	}
	if strings.TrimSpace(protocol) == "autodl-comfyui" {
		var err error
		video, err = normalizeAutoDLVideoScreenSpec(video, modelName)
		if err != nil {
			return nil, err
		}
	}
	resolvedVideo := *video
	if resolvedVideo.References.MaxTotalVideoDuration == nil || resolvedVideo.References.MaxTotalAudioDuration == nil {
		if preset := officialVideoPreset(strings.TrimSpace(protocol), modelName); preset != nil && strings.TrimSpace(protocol) != "manchuang-seedance" {
			if resolvedVideo.References.MaxTotalVideoDuration == nil {
				resolvedVideo.References.MaxTotalVideoDuration = preset.References.MaxTotalVideoDuration
			}
			if resolvedVideo.References.MaxTotalAudioDuration == nil {
				resolvedVideo.References.MaxTotalAudioDuration = preset.References.MaxTotalAudioDuration
			}
		}
	}
	resolvedVideo.ModeLimits = nil
	resolvedVideo.Draft = nil
	resolvedVideo.attachmentsOnly = false
	resolvedVideo.providerID, resolvedVideo.providerModel = protocol, modelName
	if registry != nil {
		if adapter, ok := registry.Resolve(protocol); ok {
			metadata := adapter.Metadata()
			resolvedVideo.referenceContract = metadata.VideoReferences
			resolvedVideo.attachmentsOnly = metadata.VideoReferences == nil
			resolvedVideo.ModeLimits = metadata.VideoModes[modelName]
			if draft, ok := metadata.VideoDrafts[modelName]; ok {
				draft.Resolution = videoResolutionNameRequest(&resolvedVideo, draft.Resolution)
				finalResolutions := make([]string, 0, len(draft.FinalResolutions))
				for _, resolution := range draft.FinalResolutions {
					if allowed := videoResolutionNameRequest(&resolvedVideo, resolution); allowed != "" && allowed != draft.Resolution && !slices.Contains(finalResolutions, allowed) {
						finalResolutions = append(finalResolutions, allowed)
					}
				}
				draft.FinalResolutions = finalResolutions
				if draft.Resolution != "" && len(finalResolutions) > 0 {
					resolvedVideo.Draft = &draft
				}
			}
			if err := validateDeclaredVideoProfile(&resolvedVideo, metadata, modelName); err != nil {
				return nil, err
			}
		}
	}
	value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Video: &resolvedVideo}
	if err := validateVideoCapabilityConfig(value.Video); err != nil {
		return nil, err
	}
	return value, nil
}

func normalizeImageLayeringCapabilityBounds(value *ImageLayeringCapabilityConfig) {
	if value == nil || !value.Supported {
		return
	}
	value.MinLayers = max(3, value.MinLayers)
	value.MaxLayers = min(6, max(value.MinLayers, value.MaxLayers))
	value.DefaultLayers = min(value.MaxLayers, max(value.MinLayers, value.DefaultLayers))
}

func validateDeclaredVideoProfile(video *VideoCapabilityConfig, metadata protocolcontract.Metadata, modelName string) error {
	if len(metadata.VideoModes) == 0 {
		return nil
	}
	if len(video.ModeLimits) == 0 {
		return BadAuthRequest("当前插件版本未声明视频型号 " + modelName)
	}
	for _, operation := range video.Operations {
		if _, ok := video.ModeLimits[operation]; !ok {
			return BadAuthRequest("当前插件版本的该型号不支持生成模式 " + operation)
		}
	}
	allowedRatios := make(map[string]bool)
	rawAudioAllowed := false
	for _, mode := range video.ModeLimits {
		for _, ratio := range mode.Ratios {
			allowedRatios[ratio] = true
		}
		rawAudioAllowed = rawAudioAllowed || mode.InputRoles == nil || containsCapabilityString(mode.InputRoles, "reference_audio")
	}
	if !rawAudioAllowed && video.References.MaxAudios > 0 {
		return BadAuthRequest("当前插件版本的该型号不接受音频文件引用")
	}
	for _, ratio := range video.Ratios {
		if !allowedRatios[ratio] {
			return BadAuthRequest("当前插件版本的该型号不支持画面比例 " + ratio)
		}
	}
	output, ok := metadata.VideoOutputs[modelName]
	if !ok {
		return nil
	}
	if output.GenerateAudio != nil && !*output.GenerateAudio && video.GenerateAudio.Supported {
		return BadAuthRequest("当前插件版本的该型号不提供生成声音开关")
	}
	for _, resolution := range video.Resolutions {
		if !containsCapabilityString(output.Resolutions, resolution) {
			return BadAuthRequest("当前插件版本的该型号不支持分辨率 " + resolution)
		}
	}
	seconds := video.Duration.Values
	if video.Duration.Selection == "range" {
		seconds = []int{video.Duration.Min, video.Duration.Max}
	}
	for _, value := range seconds {
		if value < output.MinSeconds || value > output.MaxSeconds {
			return BadAuthRequest(fmt.Sprintf("当前插件版本的该型号支持 %d–%d 秒", output.MinSeconds, output.MaxSeconds))
		}
	}
	return nil
}

// normalizeLegacyImageResolutionConfig projects legacy values only for protocols whose
// shipped contracts prove that these exact quality values represented resolution tiers.
// The projection is in-memory; persisted capabilities and historical task inputs are untouched.
func normalizeLegacyImageResolutionConfig(protocol string, image *ImageCapabilityConfig) {
	if image == nil || image.Resolution.Supported || !image.Quality.Supported {
		return
	}
	allowed := legacyImageResolutionTiers(protocol)
	if len(allowed) == 0 {
		return
	}
	values := make([]string, 0, len(image.Quality.Values))
	for _, value := range image.Quality.Values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !allowed[value] {
			return
		}
		values = append(values, value)
	}
	defaultValue := strings.ToLower(strings.TrimSpace(image.Quality.Default))
	if len(values) == 0 || !allowed[defaultValue] || !containsCapabilityString(values, defaultValue) {
		return
	}
	image.Resolution = ImageResolutionConfig{Supported: true, Values: values, Default: defaultValue}
	image.Quality = ImageQualityConfig{Supported: false, Values: []string{}, Default: "auto"}
}

func legacyImageResolutionProtocol(protocol string) bool {
	return len(legacyImageResolutionTiers(protocol)) > 0
}

func legacyImageResolutionTiers(protocol string) map[string]bool {
	switch strings.TrimSpace(protocol) {
	case string(model.ChannelInterfaceGrokImage):
		return map[string]bool{"1k": true, "2k": true}
	case "agnes-image":
		return map[string]bool{"1k": true, "2k": true, "4k": true}
	case "km-kemei-seedream":
		return map[string]bool{"1k": true, "1.5k": true, "2k": true}
	default:
		return nil
	}
}

// normalizeLegacyImageResolutionRequest adapts only old request fields for the same
// proven protocols. Other plugins retain their own quality semantics.
func normalizeLegacyImageResolutionRequest(protocol string, capability *ModelCapabilityConfig, config map[string]any) string {
	if capability == nil || capability.Image == nil || !capability.Image.Resolution.Supported || capability.Image.Quality.Supported {
		return ""
	}
	imageResolutionProtocol := strings.TrimSpace(protocol) == string(model.ChannelInterfaceGrokImage) || strings.TrimSpace(protocol) == "agnes-image" || strings.Contains(strings.TrimSpace(protocol), "seedream")
	if !imageResolutionProtocol {
		return ""
	}
	legacy := strings.TrimSpace(metadataString(config, "quality"))
	if !containsCapabilityString(capability.Image.Resolution.Values, legacy) {
		return ""
	}
	if strings.TrimSpace(metadataString(config, "imageResolution")) != "" {
		delete(config, "quality")
		return ""
	}
	config["imageResolution"] = legacy
	delete(config, "quality")
	return legacy
}

func applyModelSpecificVideoCapability(profile *VideoCapabilityConfig, protocol string, modelName string) *VideoCapabilityConfig {
	if limited := lecSeedanceReferenceDurations(profile, protocol, modelName); limited != nil {
		return limited
	}
	if profile != nil && strings.TrimSpace(protocol) == "topview-video" {
		name := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(strings.TrimSpace(modelName)))
		limit := 0
		switch name {
		case "seedance2.0", "seedance2.0fast", "seedance2.0mini", "seedance2.0style":
			limit = 15
		case "seedance2.5", "seedance2.5style", "topviewt1":
			limit = 30
		}
		if limit > 0 {
			value := *profile
			value.Duration = VideoDurationConfig{Selection: "range", Min: 4, Max: limit, Step: 1, Default: max(4, min(limit, profile.Duration.Default))}
			value.DurationSupported = nil
			if value.References.MaxVideos > 0 {
				value.References.MaxVideoDuration = limit
			}
			return &value
		}
	}
	if profile == nil || model.ChannelInterfaceType(strings.TrimSpace(protocol)) != model.ChannelInterfaceAgnesVideo {
		return profile
	}
	normalizedModel := strings.ToLower(strings.TrimSpace(modelName))
	if normalizedModel != "agnes-video-2.5" && normalizedModel != "agnes-video-2.5-flash" {
		return profile
	}
	value := *profile
	value.References = profile.References
	flash := normalizedModel == "agnes-video-2.5-flash"
	value.References.MaxImages = 9
	value.References.MaxVideos = 3
	value.References.MaxAudios = 3
	value.References.MaxVideoBytes = 200 * 1024 * 1024
	value.References.MaxAudioBytes = 15 * 1024 * 1024
	if flash {
		value.References.MaxImages = 5
		value.References.MaxVideos = 0
		value.References.MaxVideoBytes = 0
	}
	value.Duration = VideoDurationConfig{Selection: "range", Min: 4, Max: 12, Step: 1, Default: 5}
	value.Ratios = []string{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
	value.DefaultRatio = "16:9"
	value.Resolutions = []string{"720P", "960P", "2K"}
	if flash {
		value.Resolutions = []string{"720P"}
	}
	value.DefaultResolution = "720P"
	value.GenerateAudio = VideoBooleanConfig{Supported: false, Default: false}
	value.Watermark = VideoBooleanConfig{Supported: false, Default: false}
	value.Operations = []string{"text_to_video", "image_to_video", "reference_to_video", "audio_to_video"}
	value.DefaultOperation = "text_to_video"
	return &value
}

// CapabilitySpecFromModelCapabilityConfig 将渠道模型的真实供应能力投影为路由能力规格。
// 渠道模型能力参数是唯一事实来源，前台模型供应线路直接引用该规格。
func CapabilitySpecFromModelCapabilityConfig(config *ModelCapabilityConfig, capability string) (CapabilitySpec, error) {
	spec := CapabilitySpec{Version: 1, Capability: capability, Inputs: map[string]InputConstraint{}, Options: map[string]OptionConstraint{}}
	// 音频模型当前没有可编辑的渠道能力 JSON，使用空能力规格表示“无额外路由约束”。
	if capability == "audio" {
		return spec, nil
	}
	if config == nil {
		switch capability {
		case "text":
			return spec, BadAuthRequest("渠道文本模型尚未配置能力参数")
		case "image":
			return spec, BadAuthRequest("渠道图片模型尚未配置能力参数")
		case "video":
			return spec, BadAuthRequest("渠道视频模型尚未配置能力参数")
		default:
			return spec, BadAuthRequest("渠道模型尚未配置能力参数")
		}
	}
	switch capability {
	case "text":
		if config.Text == nil {
			return spec, BadAuthRequest("渠道文本模型尚未配置能力参数")
		}
		addInputConstraint(spec.Inputs, "image", 0, config.Text.References.MaxImages)
		addInputConstraint(spec.Inputs, "video", 0, config.Text.References.MaxVideos)
	case "image":
		if config.Image == nil {
			return spec, BadAuthRequest("渠道图片模型尚未配置能力参数")
		}
		image := config.Image
		addInputConstraint(spec.Inputs, "image", 0, image.References.MaxImages)
		if image.References.MaskSupported {
			addInputConstraint(spec.Inputs, "mask", 0, 1)
		}
		if image.Size.Parameter != "none" {
			spec.Options["size"] = imageSizeOptionConstraint(image.Size)
			spec.ImageSize = capabilityImageSizeFromConfig(image.Size)
			if image.Parameters != nil && !image.Resolution.Supported {
				size := image.Size
				size.Presets = activeImageSizePresets(image)
				spec.ImageSize = capabilityImageSizeFromConfig(size)
			}
		}
		if image.Resolution.Supported {
			spec.Options["imageResolution"] = anyValues(image.Resolution.Values)
		}
		if image.Quality.Supported {
			spec.Options["quality"] = anyValues(image.Quality.Values)
		}
		if image.TransparentBackground.Supported {
			spec.Options["transparentBackground"] = boolValues(true)
		} else {
			spec.Options["transparentBackground"] = boolValues(false)
		}
		spec.Options["count"] = numericRange(1, float64(image.MaxOutputs), 1)
		if image.LayeredGeneration.Supported {
			spec.Operations = append(spec.Operations, "image", ImageOperationLayeredGeneration)
		}
		if image.Parameters != nil {
			spec.Options = imageParameterConstraints(image.Parameters)
			spec.ImageParameters = publicImageParameters(image.Parameters)
		}
		if image.LayeredGeneration.Supported {
			spec.Options[ImageOptionLayerCount] = numericRange(float64(image.LayeredGeneration.MinLayers), float64(image.LayeredGeneration.MaxLayers), 1)
		}
	case "video":
		if config.Video == nil {
			return spec, BadAuthRequest("渠道视频模型尚未配置能力参数")
		}
		video := config.Video
		spec.Operations = append([]string(nil), video.Operations...)
		addInputConstraint(spec.Inputs, "image", video.References.MinImages, video.References.MaxImages)
		addInputConstraint(spec.Inputs, "video", 0, video.References.MaxVideos)
		addInputConstraint(spec.Inputs, "audio", 0, video.References.MaxAudios)
		if len(video.Ratios) > 0 {
			spec.Options["size"] = anyValues(video.Ratios)
		}
		if len(video.Resolutions) > 0 {
			spec.Options["vquality"] = anyValues(video.Resolutions)
		}
		if video.Processing != nil {
			// 处理类模型的 videoSeconds 是服务端测得的源时长，fpsBand 只用于价格档选择。
			spec.Options["videoSeconds"] = numericRange(1, float64(videoProcessingMaxSourceSeconds(video)), 1)
			if video.DefaultOperation != VideoProcessingOperationDepth {
				spec.Options["fpsBand"] = anyValues(videoProcessingFPSBands)
			}
		} else if videoDurationSupported(video) {
			if video.Duration.Selection == "enum" {
				values := make([]any, 0, len(video.Duration.Values))
				for _, value := range video.Duration.Values {
					values = append(values, value)
				}
				spec.Options["videoSeconds"] = OptionConstraint{Values: values}
			} else {
				spec.Options["videoSeconds"] = numericRange(float64(video.Duration.Min), float64(video.Duration.Max), float64(video.Duration.Step))
			}
		}
		if video.GenerateAudio.Supported {
			spec.Options["videoGenerateAudio"] = boolValues(true)
		} else {
			spec.Options["videoGenerateAudio"] = OptionConstraint{Values: []any{video.GenerateAudio.Default}}
		}
		if video.Watermark.Supported {
			spec.Options["videoWatermark"] = boolValues(true)
		} else {
			spec.Options["videoWatermark"] = OptionConstraint{Values: []any{video.Watermark.Default}}
		}
	default:
		return spec, BadAuthRequest("未知模型能力类型")
	}
	return spec, nil
}

// imageSizeOptionConstraint 保留可见的标准尺寸/比例，同时用 * 表示允许自定义。
// * 不能替代标准值，否则管理端只能看到一个没有业务含义的通配符。
func imageSizeOptionConstraint(size ImageSizeConfig) OptionConstraint {
	values := make([]string, 0, len(size.Values)+1)
	seen := make(map[string]struct{}, len(size.Values)+1)
	for _, value := range size.Values {
		value = strings.TrimSpace(value)
		if value == "" || value == "*" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	if size.AllowCustom {
		if len(values) == 0 {
			for _, value := range legacyImageSizeValues() {
				seen[value] = struct{}{}
				values = append(values, value)
			}
		}
		values = append(values, "*")
	}
	return anyValues(values)
}

func capabilityImageSizeFromConfig(size ImageSizeConfig) *CapabilityImageSize {
	if size.Parameter == "" || size.Parameter == "none" {
		return nil
	}
	result := &CapabilityImageSize{Parameter: size.Parameter, AllowCustom: size.AllowCustom}
	for _, preset := range size.Presets {
		tier := strings.ToLower(strings.TrimSpace(preset.Tier))
		ratio := strings.TrimSpace(preset.Ratio)
		value := strings.TrimSpace(preset.Size)
		if ratio == "" || value == "" {
			continue
		}
		result.Presets = append(result.Presets, CapabilityImageSizePreset{
			Size: value, Tier: tier, Ratio: ratio, Width: preset.Width, Height: preset.Height,
		})
	}
	return result
}

func addInputConstraint(inputs map[string]InputConstraint, name string, min int, max int) {
	if min <= 0 && max <= 0 {
		return
	}
	inputs[name] = InputConstraint{Min: min, Max: max}
}

// lecSeedanceReferenceDurations：lec 协议中转的 Seedance 要求参考音视频单个 2～N 秒、全部合计不超过 N 秒
// （2.5 为 30 秒，2.0 为 15 秒）。渠道模型名常带后缀（如 seedance2.5-yx-ml），按包含关系识别；
// 只补后台没配的时长上限，后台配了以后台为准。
func lecSeedanceReferenceDurations(profile *VideoCapabilityConfig, protocol, modelName string) *VideoCapabilityConfig {
	if profile == nil || model.ChannelInterfaceType(strings.TrimSpace(protocol)) != model.ChannelInterfaceLecVideo {
		return nil
	}
	name := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(strings.TrimSpace(modelName)))
	limit := 0
	switch {
	case strings.Contains(name, "seedance2.5") || strings.Contains(name, "seedance25"):
		limit = 30
	case strings.Contains(name, "seedance2.0") || strings.Contains(name, "seedance20"):
		limit = 15
	}
	refs := profile.References
	if limit == 0 || ((refs.MaxVideos <= 0 || refs.MaxVideoDuration > 0) && (refs.MaxAudios <= 0 || refs.MaxAudioDuration > 0)) {
		return nil
	}
	value := *profile
	if refs.MaxVideos > 0 && refs.MaxVideoDuration == 0 {
		value.References.MaxVideoDuration = limit
	}
	if refs.MaxAudios > 0 && refs.MaxAudioDuration == 0 {
		value.References.MaxAudioDuration = limit
	}
	return &value
}
