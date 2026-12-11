package app

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type ImageUpscaleDraft struct {
	Parameters    []protocol.ImageParameter `json:"parameters"`
	MaxImageBytes int64                     `json:"maxImageBytes"`
}

func saveImageUpscaleDraft(item *model.ChannelModel, image *ImageCapabilityConfig, draft *ImageUpscaleDraft) error {
	if image.Processing == protocol.ImageUpscaleOperation {
		// 保存高清协议时，以已校验且将要生效的配置为准。
		draft = &ImageUpscaleDraft{Parameters: image.Parameters, MaxImageBytes: image.References.MaxImageBytes}
	}
	if draft == nil {
		return nil
	}
	if draft.MaxImageBytes < 0 || len(draft.Parameters) > 3 {
		return BadAuthRequest("图片高清保留参数无效")
	}
	for _, field := range draft.Parameters {
		switch field.Name {
		case protocol.ImageUpscaleScale, protocol.ImageUpscaleResolution, protocol.ImageUpscaleModelParameter:
		default:
			return BadAuthRequest("图片高清不支持保留参数：" + field.Name)
		}
	}
	if err := protocol.ValidateImageParameters(draft.Parameters); err != nil {
		return BadAuthRequest("图片高清保留参数无效：" + err.Error())
	}
	encoded, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	item.ImageUpscaleDraftJSON = string(encoded)
	return nil
}

func normalizeImageUpscaleCapability(image ImageCapabilityConfig, definitions []protocol.ImageParameter, upstreamModel string, transport *ReferenceMediaTransport) (*ModelCapabilityConfig, error) {
	declared := make([]protocol.ImageParameter, 0, len(definitions))
	enabledByName := make(map[string]bool, len(definitions))
	for _, field := range definitions {
		enabled := field.IsEnabled()
		enabledByName[field.Name] = enabled
		if !enabled {
			continue
		}
		field.Enabled = nil
		declared = append(declared, field)
	}
	settings := make([]protocol.ImageParameter, 0, len(image.Parameters))
	for _, field := range image.Parameters {
		enabled, exists := enabledByName[field.Name]
		if !exists {
			return nil, BadAuthRequest("图片高清不支持配置参数：" + field.Name)
		}
		if enabled {
			settings = append(settings, protocol.ImageParameter{
				Name: field.Name, Values: field.Values, Default: field.Default,
				Min: field.Min, Max: field.Max, Step: field.Step,
			})
		}
	}
	parameters, err := protocol.ResolveImageParameters(declared, settings, upstreamModel)
	if err != nil {
		return nil, BadAuthRequest("图片高清参数配置无效：" + err.Error())
	}
	image.Processing = protocol.ImageUpscaleOperation
	image.Parameters = parameters
	image.References.MaxImages = 1
	image.References.MaskSupported = false
	image.Size = ImageSizeConfig{}
	projectImageParameters(&image)
	if err := validateImageCapabilityConfig(&image); err != nil {
		return nil, err
	}
	return &ModelCapabilityConfig{Version: 1, Image: &image, MediaTransport: transport}, nil
}

// Defaults in the channel profile are initial UI choices. Only the explicit
// sizing method is sent, so changing methods cannot revive the other default.
func resolveImageUpscaleValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	active := make([]protocol.ImageParameter, 0, len(parameters))
	hasChoice := false
	selectedCount := 0
	for _, field := range parameters {
		if field.Name == protocol.ImageUpscaleModelParameter {
			active = append(active, field)
			continue
		}
		hasChoice = true
		if value, selected := values[field.Name]; selected && value != nil && value != "" {
			active = append(active, field)
			selectedCount++
		}
	}
	if hasChoice && selectedCount != 1 {
		return nil, BadAuthRequest("图片高清必须在目标分辨率与放大倍数中选择一项")
	}
	return resolveImageParameterValues(active, values)
}

func (s *Service) validateImageUpscaleSource(userID string, input map[string]any) error {
	images, _ := input["referenceImages"].([]any)
	if len(images) != 1 {
		return BadAuthRequest("图片高清需要且只能提交一张源图")
	}
	source, _ := images[0].(map[string]any)
	key := strings.TrimSpace(stringValue(source["storageKey"]))
	id, stored := strings.CutPrefix(key, "resource:")
	if !stored || id == "" {
		return BadAuthRequest("源图需先保存到资源库后再高清")
	}
	resource, err := s.resourceForUserOrOfficial(userID, id)
	if err != nil || resource.Status != model.ResourceStatusReady || !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") {
		return BadAuthRequest("源图不存在、尚未就绪或无权访问")
	}
	input["referenceImages"] = []any{map[string]any{"storageKey": key, "type": resource.MimeType, "bytes": resource.Size, "width": resource.Width, "height": resource.Height}}
	return nil
}
