package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

const shopClipASRKey = "shop_clip_asr_setting"

type ShopClipASRInput struct {
	ChannelModelID string `json:"channelModelId"`
	Language       string `json:"language"`
}

type shopClipASRModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type shopClipASRStatus struct {
	ShopClipASRInput
	Models []shopClipASRModel `json:"models"`
	Source string             `json:"source"`
}

func (cfg ShopClipASRInput) validate() error {
	if cfg.ChannelModelID == "" || len(cfg.ChannelModelID) > 36 {
		return BadAuthRequest("请选择剪辑语音识别模型")
	}
	switch cfg.Language {
	case "auto", "zh", "en", "ja", "ko", "fr", "de", "es", "pt", "ru", "it", "th", "vi", "id", "ms", "ar":
		return nil
	}
	return BadAuthRequest("请选择有效的剪辑识别语言")
}

func (s *Service) shopClipASRSetting() (*ShopClipASRInput, error) {
	row, err := s.repo.SystemSettingOptional(shopClipASRKey)
	if err != nil || row == nil {
		return nil, err
	}
	var cfg ShopClipASRInput
	if json.Unmarshal([]byte(row.ValueJSON), &cfg) != nil || cfg.validate() != nil {
		return nil, NewAppError(http.StatusConflict, "剪辑语音识别配置无效，请重新选择模型")
	}
	return &cfg, nil
}

// 渠道的音频能力还包含配音。展示标签不参与转写协议判断。
func supportsClipSegments(meta protocol.Metadata, key string) bool {
	switch model.ChannelInterfaceType(meta.ID) {
	case qianwenASRProtocol:
		return key == "qwen-audio-3.1-asr-flash" && slices.Contains(meta.Categories, protocol.CapabilityAudio)
	case model.ChannelInterfaceOpenAIAudio, model.ChannelInterfaceChatCompletion:
		switch strings.ToLower(key) {
		case "whisper-1", "whisper-large-v3", "whisper-large-v3-turbo":
			return true
		}
	}
	if !strings.HasSuffix(strings.TrimRight(meta.Create, "/"), "/audio/transcriptions") {
		return false
	}
	for _, param := range meta.Parameters {
		if strings.TrimSuffix(param.Name, "[]") == "timestamp_granularities" && slices.Contains(param.Values, "segment") {
			return true
		}
	}
	return false
}

func (s *Service) shopClipASRSupported(cm *model.ChannelModel) bool {
	if !cm.Enabled || cm.Protocol == "" || (cm.Capability != "audio" && cm.Capability != "text") {
		return false
	}
	if cm.Protocol == qianwenASRProtocol && cm.Capability != "audio" {
		return false
	}
	release, err := selectModelRelease(s.protocolRegistry(), string(cm.Protocol), cm.ProtocolRelease)
	if err != nil {
		return false
	}
	adapter, ok := release.Registry.Resolve(string(cm.Protocol))
	if !ok || !supportsClipSegments(adapter.Metadata(), firstNonEmpty(cm.ProviderModelKey, cm.ModelKey)) {
		return false
	}
	public, err := s.sanitizeChannelModel(cm)
	return err == nil && public.Available
}

func (s *Service) shopClipASRProvider(userID, id string) (providerConfig, error) {
	items, err := s.repo.ChannelModelsByIDs([]string{id})
	if err != nil {
		return providerConfig{}, err
	}
	if len(items) != 1 || !s.shopClipASRSupported(&items[0]) {
		return providerConfig{}, BadAuthRequest("请选择已启用、已定价且支持分段时间戳的 ASR 模型")
	}
	cm := items[0]
	ref := EcommerceAgentModelRef{ChannelModelID: cm.ID, ChannelID: cm.ChannelID, ModelKey: cm.ModelKey}
	provider, err := s.resolveVideoReplicationProvider(userID, ref, cm.Capability)
	if err != nil {
		return providerConfig{}, BadAuthRequest("语音识别模型不可用，请检查渠道配置和用户组权限")
	}
	return provider, nil
}

func (s *Service) AdminShopClipASR(actor *model.User) (shopClipASRStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return shopClipASRStatus{}, err
	}
	return s.shopClipASRStatus(actor.ID)
}

func (s *Service) shopClipASRStatus(userID string) (shopClipASRStatus, error) {
	status := shopClipASRStatus{ShopClipASRInput: ShopClipASRInput{Language: "auto"}, Models: []shopClipASRModel{}, Source: "none"}
	cfg, err := s.shopClipASRSetting()
	if err != nil {
		return status, err
	}
	channels, err := s.repo.SystemChannels(false)
	if err != nil {
		return status, err
	}
	for _, channel := range channels {
		models, err := s.repo.ChannelModels(channel.ID, false)
		if err != nil {
			return status, err
		}
		for i := range models {
			cm := &models[i]
			if s.shopClipASRSupported(cm) {
				status.Models = append(status.Models, shopClipASRModel{ID: cm.ID, Label: channel.Name + " / " + firstNonEmpty(cm.DisplayName, cm.ModelKey)})
			}
		}
	}
	if cfg != nil {
		status.ShopClipASRInput = *cfg
		status.Source = "admin"
		if _, err := s.shopClipASRProvider(userID, cfg.ChannelModelID); err != nil {
			status.Source = "unavailable"
		}
	} else if tr, _ := s.inheritedShopClipTranscriber(userID); tr != nil {
		status.Source = "inherited"
	}
	return status, nil
}

func (s *Service) UpdateShopClipASR(actor *model.User, input *ShopClipASRInput) (shopClipASRStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return shopClipASRStatus{}, err
	}
	var row *model.SystemSetting
	action, summary := "shop_clip_asr.reset", "移除智能剪辑的模型选择"
	if input != nil {
		cfg := *input
		cfg.ChannelModelID = strings.TrimSpace(cfg.ChannelModelID)
		if err := cfg.validate(); err != nil {
			return shopClipASRStatus{}, err
		}
		if _, err := s.shopClipASRProvider(actor.ID, cfg.ChannelModelID); err != nil {
			return shopClipASRStatus{}, err
		}
		data, err := json.Marshal(cfg)
		if err != nil {
			return shopClipASRStatus{}, err
		}
		row = &model.SystemSetting{Key: shopClipASRKey, ValueJSON: string(data), UpdatedBy: actor.ID}
		action, summary = "shop_clip_asr.save", "更新智能剪辑的语音识别模型"
	}
	event, err := newAdminAuditEvent(actor, action, "setting", shopClipASRKey, summary, nil)
	if err != nil {
		return shopClipASRStatus{}, err
	}
	err = s.repo.Transaction(func(tx *repository.Repository) error {
		if row == nil {
			if err := tx.DeleteSystemSetting(shopClipASRKey); err != nil {
				return err
			}
		} else if err := tx.SaveSystemSetting(row); err != nil {
			return err
		}
		return tx.AppendAdminAudit(event)
	})
	if err != nil {
		return shopClipASRStatus{}, err
	}
	return s.shopClipASRStatus(actor.ID)
}
