package app

import (
	"context"
	"errors"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func normalizeVoiceSelection(input map[string]any, workflow bool) error {
	if input["mode"] != "audio" {
		return nil
	}
	config, _ := input["config"].(map[string]any)
	options, _ := input["capabilityOptions"].(map[string]any)
	id := voiceReference(config)
	if id == "" {
		id = voiceReference(options)
	}
	if id == "" {
		return nil
	}
	if workflow || taskInputUsesCustomChannel(input) || config == nil || config["audioMode"] == "unified_edit" {
		return BadAuthRequest("当前模式不能使用托管音色")
	}
	for _, fields := range []map[string]any{config, options} {
		if other := voiceReference(fields); other != "" && other != id {
			return BadAuthRequest("请只指定一个音色档案")
		}
		if voice := stringValue(fields["audioVoice"]); voice != "" && voice != "profile:"+id {
			return BadAuthRequest("请只指定一个音色来源")
		}
		delete(fields, "audioVoice")
	}
	delete(options, "voiceProfileId")
	config["voiceProfileId"] = id
	return nil
}

func validateSystemVoice(v *protocol.ManifestVoices, voice string, metadata map[string]any, provider string) error {
	if voice != "" && v.System[voice] == "" {
		return InvalidModelSelection("请从当前渠道的系统音色或我的音色中选择")
	}
	opts, _ := metadata["providerOptions"].(map[string]any)
	for namespace, raw := range opts {
		if strings.TrimSpace(namespace) != provider {
			continue
		}
		fields, _ := raw.(map[string]any)
		if _, ok := fields["voice"]; ok {
			return BadAuthRequest("不能通过扩展参数指定私有音色")
		}
	}
	return nil
}

func (s *Service) validateVoiceSelection(userID string, input map[string]any) error {
	if input["mode"] != "audio" {
		return nil
	}
	cfg, _ := input["config"].(map[string]any)
	channelID := stringValue(cfg["channelId"])
	id := voiceReference(cfg)
	if channelID == "" {
		if id != "" {
			return InvalidModelSelection("保存的音色需要原系统渠道")
		}
		return nil
	}
	provider := stringValue(cfg["interfaceType"])
	release, err := selectModelRelease(s.protocolRegistry(), provider, stringValue(cfg["protocolRelease"]))
	if err != nil {
		return err
	}
	adapter, ok := release.Registry.Resolve(provider)
	if !ok || adapter.Metadata().Voices == nil {
		if id != "" {
			return InvalidModelSelection("当前模型不支持托管音色")
		}
		return nil
	}
	meta, _ := input["metadata"].(map[string]any)
	if id == "" {
		return validateSystemVoice(adapter.Metadata().Voices, stringValue(cfg["audioVoice"]), meta, provider)
	}
	row, err := s.ownedVoice(userID, id)
	if err != nil {
		return err
	}
	if row.ChannelID != channelID || row.Protocol != provider {
		return InvalidModelSelection("音色不属于所选渠道，请重新选择")
	}
	channel, err := s.SystemChannel(channelID)
	if err != nil {
		return err
	}
	ref, err := s.protocolConnectionRef(channel)
	if err != nil {
		return err
	}
	if row.ConnectionRef != ref {
		return InvalidModelSelection("音色所属渠道的账号配置已更换")
	}
	delete(cfg, "audioVoice")
	return validateSystemVoice(adapter.Metadata().Voices, "", meta, provider)
}

func (s *Service) runVoiceSynthesis(ctx context.Context, userID string, input canvasGenerationInput) (map[string]any, error) {
	cfg := &input.Config
	id := cfg.VoiceProfileID
	if id == "" && strings.HasPrefix(cfg.AudioVoice, "profile:") {
		id = strings.TrimPrefix(cfg.AudioVoice, "profile:")
	}
	adapter, ok := protocolAdapterForContext(ctx, cfg.InterfaceType)
	if !ok || cfg.ChannelID == "" || adapter.Metadata().Voices == nil {
		if id != "" {
			return nil, errors.New("当前渠道无法使用此音色")
		}
		return runAudioTask(ctx, input)
	}
	if id == "" {
		if err := validateSystemVoice(adapter.Metadata().Voices, cfg.AudioVoice, input.Metadata, cfg.InterfaceType); err != nil {
			return nil, err
		}
		return runAudioTask(ctx, input)
	}
	task, _ := ctx.Value(mediaExecutionTaskKey{}).(model.Task)
	binding, err := decodeTaskProtocolBinding(task.ProtocolBindingJSON)
	if err != nil {
		return nil, err
	}
	voice, err := s.ownedVoice(userID, id)
	if err != nil {
		return nil, err
	}
	if voice.ChannelID != cfg.ChannelID || voice.Protocol != cfg.InterfaceType || binding.ConnectionRef != voice.ConnectionRef || cfg.AudioMode == "unified_edit" {
		return nil, InvalidModelSelection("请在音色所属渠道使用文字朗读")
	}
	cfg.AudioVoice = voice.RemoteID
	result, err := runAudioTask(ctx, input)
	if err == nil && voice.ActivatedAt == nil {
		if err := s.repo.ActivateVoices(userID, []string{id}); err != nil {
			result["voiceWarning"] = "合成已完成，音色激活状态未保存，请在音色库核对"
			_ = s.log(userID, task.ID, "warn", "保存音色激活状态失败", err.Error())
		}
	}
	return result, err
}
