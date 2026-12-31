package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func (s *Service) prepareVideoDraftTask(userID string, req *CreateTaskRequest, input map[string]any) (*taskProtocolBinding, error) {
	metadata, _ := input["metadata"].(map[string]any)
	delete(metadata, "videoDraftProviderTaskId")
	delete(metadata, "videoDraftRouteId")
	sourceID := metadataString(metadata, "videoDraftSourceTaskId")
	creating, _ := metadata["videoDraft"].(bool)
	if !creating && sourceID == "" {
		return nil, nil
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if req.Type != "canvas_video" || input["mode"] != "video" || projectID == "" || creating && sourceID != "" || taskInputUsesWorkflowProvider(input) {
		return nil, BadAuthRequest("视频样片请求无效")
	}
	if creating {
		return nil, nil
	}
	source, err := s.repo.TaskForUser(userID, sourceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("找不到当前画布中已完成的样片任务")
	}
	if err != nil {
		return nil, err
	}
	if source.Type != "canvas_video" || source.Status != model.TaskStatusSucceeded || source.ProjectID != projectID || source.ProviderRequestID == "" {
		return nil, BadAuthRequest("找不到当前画布中已完成的样片任务")
	}
	var originalFields map[string]any
	if err := json.Unmarshal([]byte(source.InputJSON), &originalFields); err != nil || originalFields["mode"] != "video" {
		return nil, BadAuthRequest("原样片任务数据无效")
	}
	originalMetadata, _ := originalFields["metadata"].(map[string]any)
	if draft, _ := originalMetadata["videoDraft"].(bool); !draft {
		return nil, BadAuthRequest("原任务没有使用当前协议创建样片，请重新生成样片")
	}
	binding, err := decodeTaskProtocolBinding(source.ProtocolBindingJSON)
	if err != nil {
		return nil, BadAuthRequest("原样片缺少渠道和协议版本记录")
	}
	if source.LogicalModelID != req.LogicalModelID {
		return nil, BadAuthRequest("生成成片必须使用原样片的模型")
	}
	// 使用原样片的规格和参考素材参与选价，供应商请求只携带样片 ID 和成片规格。
	config, _ := input["config"].(map[string]any)
	originalConfig, _ := originalFields["config"].(map[string]any)
	if config == nil || originalConfig == nil {
		return nil, InvalidModelSelection("缺少模型配置")
	}
	for _, key := range []string{"size", "videoSeconds", "videoGenerateAudio", "videoWatermark"} {
		delete(config, key)
		if value, ok := originalConfig[key]; ok {
			config[key] = value
		}
	}
	delete(input, "capabilityOptions")
	for _, key := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		delete(input, key)
		if items, exists := originalFields[key]; exists {
			input[key] = items
		}
	}
	req.Operation = source.Operation
	metadata["videoEditOperation"] = source.Operation
	metadata["videoDraftProviderTaskId"] = source.ProviderRequestID
	metadata["videoDraftRouteId"] = source.RouteID
	return &binding, nil
}

func requireSameVideoDraftBinding(original taskProtocolBinding, currentJSON string) error {
	current, err := decodeTaskProtocolBinding(currentJSON)
	if err != nil || current.ChannelID != original.ChannelID || current.ChannelModelID != original.ChannelModelID ||
		current.ProviderID != original.ProviderID || current.Digest != original.Digest ||
		current.ConnectionRef != original.ConnectionRef || current.UpstreamModel != original.UpstreamModel {
		return InvalidModelSelection("原样片的渠道、模型或协议版本已变化，请重新生成样片")
	}
	return nil
}

func validateVideoDraftTask(profile *VideoCapabilityConfig, input canvasGenerationInput, creating bool) error {
	draft := profile.Draft
	if draft == nil {
		return BadAuthRequest("当前模型所绑定的协议未开放样片模式")
	}
	resolution := videoResolutionNameRequest(profile, input.Config.VQuality)
	if !creating {
		if !slices.Contains(draft.FinalResolutions, resolution) {
			return BadAuthRequest("当前模型未开放所选成片分辨率")
		}
		return nil
	}
	if resolution != draft.Resolution {
		return BadAuthRequest("样片必须使用协议声明的分辨率：" + draft.Resolution)
	}
	if referenceOnly, _ := input.Metadata["videoDraftReferenceOnly"].(bool); referenceOnly &&
		(!draft.ReferenceOnly || len(input.ReferenceImages)+len(input.ReferenceVideos)+len(input.ReferenceAudios) == 0) {
		return BadAuthRequest("当前样片需要填写提示词，或提供协议支持的参考素材")
	}
	return validateRegularVideoTask(profile, input)
}
