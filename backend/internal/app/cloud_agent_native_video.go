package app

import (
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// Retained only to identify archived administrator settings; never used to admit requests.
const nativeVideoProtocolsSettingKey = "cloud_agent_native_video_protocols"

type NativeVideoProtocolCapability struct {
	ID      string                        `json:"id"`
	Label   string                        `json:"label"`
	Video   protocol.MediaInputCapability `json:"video"`
	Enabled bool                          `json:"enabled"`
}

type NativeVideoProtocolSetting struct {
	Mode                 string                          `json:"mode"`
	LegacySettingPresent bool                            `json:"legacySettingPresent"`
	Protocols            []NativeVideoProtocolCapability `json:"protocols"`
	UpdatedAt            *time.Time                      `json:"updatedAt,omitempty"`
}

type NativeVideoProtocolsRequest struct {
	Protocols []string `json:"protocols"`
}

func (s *Service) AdminNativeVideoProtocols(actor *model.User) (NativeVideoProtocolSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	result := NativeVideoProtocolSetting{Mode: "capabilities", Protocols: []NativeVideoProtocolCapability{}}
	legacy, err := s.repo.SystemSetting(nativeVideoProtocolsSettingKey)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return result, err
	}
	if err == nil {
		result.LegacySettingPresent = true
		result.UpdatedAt = &legacy.UpdatedAt
	}
	for _, metadata := range s.protocolRegistry().List(protocol.SurfaceAdminSystemChannel, protocol.CapabilityText, true) {
		video, ok := metadata.InputMedia["video"]
		if !ok || len(video.Transports) == 0 {
			continue
		}
		result.Protocols = append(result.Protocols, NativeVideoProtocolCapability{ID: metadata.ID, Label: metadata.Name, Video: video, Enabled: metadata.Enabled && metadata.UnavailableReason == ""})
	}
	return result, nil
}

func (s *Service) UpdateNativeVideoProtocols(actor *model.User, _ NativeVideoProtocolsRequest) (NativeVideoProtocolSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	return NativeVideoProtocolSetting{}, &AppError{Status: http.StatusGone, Code: http.StatusGone, Message: "原生视频白名单已停用，请在协议插件中声明视频输入能力，并在模型能力中开启视频识别"}
}

func (s *Service) ResetNativeVideoProtocols(actor *model.User) (NativeVideoProtocolSetting, error) {
	return s.UpdateNativeVideoProtocols(actor, NativeVideoProtocolsRequest{})
}

// Model admission and protocol transport are separate contracts. Both must allow video.
func (s *Service) nativeVideoInputCapability(config providerConfig, requireAudio bool) (protocol.MediaInputCapability, error) {
	if config.CapabilityConfig == nil || config.CapabilityConfig.Text == nil || config.CapabilityConfig.Text.References.MaxVideos <= 0 {
		return protocol.MediaInputCapability{}, BadAuthRequest("完整视频理解需要文本模型声明视频输入能力（maxVideos > 0）")
	}
	metadata, ok := s.protocolMetadata(config.InterfaceType)
	if !ok || !metadata.Enabled || metadata.UnavailableReason != "" || !s.protocolRegistry().IsCapability(config.InterfaceType, protocol.CapabilityText) {
		return protocol.MediaInputCapability{}, BadAuthRequest("当前文本协议未安装、未启用或不可用，请检查协议插件")
	}
	video, ok := metadata.InputMedia["video"]
	if !ok || len(video.Transports) == 0 {
		return protocol.MediaInputCapability{}, BadAuthRequest("当前协议未声明完整视频输入能力，请更新协议插件或选择支持完整视频的协议")
	}
	if requireAudio && !video.IncludesAudio {
		return protocol.MediaInputCapability{}, BadAuthRequest("当前协议未声明视频原音轨理解能力，请选择能理解视频画面与声音的协议")
	}
	return video, nil
}
