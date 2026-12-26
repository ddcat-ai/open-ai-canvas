package app

// 画布生成任务 metadata 的类型化解析层。
// 已知键在这里统一解析并校验，业务分支只读取类型化字段；未知键原样保留在 Metadata 中透传。

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	metadataKeyLayeredGeneration         = "layeredGeneration"
	metadataKeyPromptTemplateOperation   = "promptTemplateOperation"
	metadataKeyPromptTemplateVariables   = "promptTemplateVariables"
	metadataKeyStyleProfileJSON          = "styleProfileJson"
	metadataKeyStyleExecutionPlan        = "styleExecutionPlan"
	metadataKeyVideoEditOperation        = "videoEditOperation"
	metadataKeyVideoOperation            = "videoOperation"
	metadataKeyVideoStartFrameNodeID     = "videoStartFrameNodeId"
	metadataKeyVideoEndFrameNodeID       = "videoEndFrameNodeId"
	metadataKeyVideoDraft                = "videoDraft"
	metadataKeyVideoDraftProviderTaskID  = "videoDraftProviderTaskId"
	metadataKeyResolvedCharacterVersions = "resolvedCharacterVersions"
	metadataKeyResolvedCharacterVoiceKey = "resolvedCharacterVoiceKey"
	metadataKeyEdit                      = "edit"
)

type canvasGenerationSettings struct {
	LayeredGeneration canvasLayeredGenerationSettings
	PromptTemplate    canvasPromptTemplateSettings
	Style             canvasStyleSettings
	Video             canvasVideoSettings
	Audio             canvasAudioSettings
	Drama             canvasDramaSettings
	Edit              string
}

type canvasLayeredGenerationSettings struct {
	Configured        bool
	Enabled           bool
	LayerCount        int
	LayerDescriptions []string
}

type canvasPromptTemplateSettings struct {
	Operation string
	Variables map[string]string
}

type canvasStyleSettings struct {
	ProfileJSON   string
	ExecutionPlan styleExecutionPlanDocument
}

type canvasVideoSettings struct {
	EditOperation       string
	Operation           string
	StartFrameNodeID    string
	EndFrameNodeID      string
	Draft               bool
	DraftProviderTaskID string
}

type canvasAudioSettings struct {
	ResolvedCharacterVersions []interface{}
	ResolvedCharacterVoiceKey string
}

type canvasDramaSettings struct {
	HasBindings bool
	Bindings    []dramaReferenceBinding
	Header      string
}

func parseCanvasGenerationSettings(metadata map[string]interface{}) (canvasGenerationSettings, error) {
	var settings canvasGenerationSettings
	if len(metadata) == 0 {
		return settings, nil
	}
	var err error
	if settings.LayeredGeneration, err = parseLayeredGenerationSettings(metadata); err != nil {
		return canvasGenerationSettings{}, err
	}
	if settings.PromptTemplate, err = parsePromptTemplateSettings(metadata); err != nil {
		return canvasGenerationSettings{}, err
	}
	if settings.Style, err = parseStyleSettings(metadata); err != nil {
		return canvasGenerationSettings{}, err
	}
	if settings.Video, err = parseVideoSettings(metadata); err != nil {
		return canvasGenerationSettings{}, err
	}
	if settings.Audio, err = parseAudioSettings(metadata); err != nil {
		return canvasGenerationSettings{}, err
	}
	if settings.Drama, err = parseCanvasDramaSettings(metadata); err != nil {
		return canvasGenerationSettings{}, err
	}
	if settings.Edit, err = metadataSettingString(metadata, metadataKeyEdit); err != nil {
		return canvasGenerationSettings{}, err
	}
	return settings, nil
}

func (input canvasGenerationInput) parsedSettings() (canvasGenerationSettings, error) {
	if input.settingsReady {
		return input.settings, nil
	}
	return parseCanvasGenerationSettings(input.Metadata)
}

// resolvedSettingsValue 只用于无法返回错误的兼容访问器；真实任务入口已校验过 metadata。
func (input canvasGenerationInput) resolvedSettingsValue() canvasGenerationSettings {
	settings, _ := input.parsedSettings()
	return settings
}

func metadataSettingString(metadata map[string]interface{}, key string) (string, error) {
	value, exists := metadata[key]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("metadata.%s 必须是字符串", key)
	}
	return strings.TrimSpace(text), nil
}

func metadataSettingBool(metadata map[string]interface{}, key string) (bool, error) {
	value, exists := metadata[key]
	if !exists || value == nil {
		return false, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return false, fmt.Errorf("metadata.%s 必须是布尔值", key)
	}
	return flag, nil
}

func parseLayeredGenerationSettings(metadata map[string]interface{}) (canvasLayeredGenerationSettings, error) {
	value, exists := metadata[metadataKeyLayeredGeneration]
	if !exists || value == nil {
		return canvasLayeredGenerationSettings{}, nil
	}
	fields, ok := value.(map[string]interface{})
	if !ok {
		return canvasLayeredGenerationSettings{}, fmt.Errorf("metadata.%s 必须是对象", metadataKeyLayeredGeneration)
	}
	settings := canvasLayeredGenerationSettings{Configured: true}
	enabledValue, exists := fields["enabled"]
	if !exists || enabledValue == nil {
		return canvasLayeredGenerationSettings{}, errors.New("分层生成配置缺少 enabled 字段")
	}
	enabled, ok := enabledValue.(bool)
	if !ok {
		return canvasLayeredGenerationSettings{}, errors.New("分层生成配置 enabled 必须是布尔值")
	}
	settings.Enabled = enabled
	if !enabled {
		return settings, nil
	}
	layerCount, err := parseLayeredGenerationCount(fields["layerCount"])
	if err != nil {
		return canvasLayeredGenerationSettings{}, err
	}
	descriptions, err := layerDescriptionsFromValue(fields["layerDescriptions"])
	if err != nil {
		return canvasLayeredGenerationSettings{}, fmt.Errorf("分层生成配置 layerDescriptions 无效：%w", err)
	}
	settings.LayerCount = layerCount
	settings.LayerDescriptions = descriptions
	return settings, nil
}

func parseLayeredGenerationCount(value interface{}) (int, error) {
	if value == nil {
		return 0, errors.New("分层生成配置缺少 layerCount 字段")
	}
	var layerCount int
	switch v := value.(type) {
	case int:
		layerCount = v
	case int64:
		layerCount = int(v)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, fmt.Errorf("分层生成配置 layerCount 必须是正整数：%v", value)
		}
		layerCount = int(v)
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			return 0, fmt.Errorf("分层生成配置 layerCount 必须是正整数：%v", value)
		}
		layerCount = int(parsed)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("分层生成配置 layerCount 必须是正整数：%v", value)
		}
		layerCount = parsed
	default:
		return 0, fmt.Errorf("分层生成配置 layerCount 必须是正整数：%v", value)
	}
	if layerCount < 1 {
		return 0, fmt.Errorf("分层生成配置 layerCount 必须是正整数：%v", value)
	}
	return layerCount, nil
}

// layerDescriptionsFromValue 把旧 metadata 里的 JSON 数组归一成文本列表；
// nil 表示未指定，由模型自动规划。
func layerDescriptionsFromValue(value interface{}) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	switch values := value.(type) {
	case []string:
		return values, nil
	case []interface{}:
		descriptions := make([]string, len(values))
		for index, item := range values {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("第 %d 层描述必须是文本", index+1)
			}
			descriptions[index] = text
		}
		return descriptions, nil
	default:
		return nil, errors.New("指定图层必须是按背景到前景排列的文本列表")
	}
}

func parsePromptTemplateSettings(metadata map[string]interface{}) (canvasPromptTemplateSettings, error) {
	operation, err := metadataSettingString(metadata, metadataKeyPromptTemplateOperation)
	if err != nil {
		return canvasPromptTemplateSettings{}, err
	}
	variables := map[string]string{}
	value, exists := metadata[metadataKeyPromptTemplateVariables]
	if exists && value != nil {
		switch raw := value.(type) {
		case map[string]string:
			for key, item := range raw {
				variables[key] = strings.TrimSpace(item)
			}
		case map[string]interface{}:
			for key, item := range raw {
				if item == nil {
					variables[key] = ""
					continue
				}
				if text, ok := item.(string); ok {
					variables[key] = strings.TrimSpace(text)
					continue
				}
				variables[key] = strings.TrimSpace(fmt.Sprint(item))
			}
		default:
			return canvasPromptTemplateSettings{}, fmt.Errorf("metadata.%s 必须是字符串映射", metadataKeyPromptTemplateVariables)
		}
	}
	return canvasPromptTemplateSettings{Operation: operation, Variables: variables}, nil
}

func parseStyleSettings(metadata map[string]interface{}) (canvasStyleSettings, error) {
	profileJSON, err := metadataSettingString(metadata, metadataKeyStyleProfileJSON)
	if err != nil {
		return canvasStyleSettings{}, err
	}
	settings := canvasStyleSettings{ProfileJSON: profileJSON}
	if value, exists := metadata[metadataKeyStyleExecutionPlan]; exists && value != nil {
		// 执行计划只是客户端预览的派生物；旧版本缺失或格式异常时不阻断生成，后端会按最终模型重新编译。
		if plan, decodeErr := decodeStyleExecutionPlan(value); decodeErr == nil {
			settings.ExecutionPlan = plan
		}
	}
	return settings, nil
}

func parseVideoSettings(metadata map[string]interface{}) (canvasVideoSettings, error) {
	var settings canvasVideoSettings
	var err error
	if settings.EditOperation, err = metadataSettingString(metadata, metadataKeyVideoEditOperation); err != nil {
		return canvasVideoSettings{}, err
	}
	if settings.Operation, err = metadataSettingString(metadata, metadataKeyVideoOperation); err != nil {
		return canvasVideoSettings{}, err
	}
	if settings.StartFrameNodeID, err = metadataSettingString(metadata, metadataKeyVideoStartFrameNodeID); err != nil {
		return canvasVideoSettings{}, err
	}
	if settings.EndFrameNodeID, err = metadataSettingString(metadata, metadataKeyVideoEndFrameNodeID); err != nil {
		return canvasVideoSettings{}, err
	}
	if settings.Draft, err = metadataSettingBool(metadata, metadataKeyVideoDraft); err != nil {
		return canvasVideoSettings{}, err
	}
	if settings.DraftProviderTaskID, err = metadataSettingString(metadata, metadataKeyVideoDraftProviderTaskID); err != nil {
		return canvasVideoSettings{}, err
	}
	return settings, nil
}

func parseAudioSettings(metadata map[string]interface{}) (canvasAudioSettings, error) {
	voiceKey, err := metadataSettingString(metadata, metadataKeyResolvedCharacterVoiceKey)
	if err != nil {
		return canvasAudioSettings{}, err
	}
	settings := canvasAudioSettings{ResolvedCharacterVoiceKey: voiceKey}
	value, exists := metadata[metadataKeyResolvedCharacterVersions]
	if exists && value != nil {
		versions, arrayErr := metadataArrayValues(value)
		if arrayErr != nil {
			return canvasAudioSettings{}, fmt.Errorf("metadata.%s 必须是数组：%w", metadataKeyResolvedCharacterVersions, arrayErr)
		}
		settings.ResolvedCharacterVersions = versions
	}
	return settings, nil
}

func metadataArrayValues(value interface{}) ([]interface{}, error) {
	if items, ok := value.([]interface{}); ok {
		return items, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var items []interface{}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func parseCanvasDramaSettings(metadata map[string]interface{}) (canvasDramaSettings, error) {
	header, err := metadataSettingString(metadata, dramaAttachmentHeaderKey)
	if err != nil {
		return canvasDramaSettings{}, err
	}
	settings := canvasDramaSettings{Header: header}
	raw, exists := metadata[dramaReferenceBindingsKey]
	if !exists {
		return settings, nil
	}
	settings.HasBindings = true
	if raw == nil {
		return settings, nil
	}
	data, marshalErr := json.Marshal(raw)
	if marshalErr != nil {
		return canvasDramaSettings{}, errors.New("短剧参考图绑定无效，请重新提交本段")
	}
	var bindings []dramaReferenceBinding
	if unmarshalErr := json.Unmarshal(data, &bindings); unmarshalErr != nil {
		return canvasDramaSettings{}, errors.New("短剧参考图绑定无效，请重新提交本段")
	}
	settings.Bindings = bindings
	return settings, nil
}
