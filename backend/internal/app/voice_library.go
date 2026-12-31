package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

type VoiceSelection struct {
	ChannelID      string `json:"channelId,omitempty"`
	Model          string `json:"model,omitempty"`
	LogicalModelID string `json:"logicalModelId,omitempty"`
}

type VoiceRates struct {
	Clone  *int64 `json:"clone"`
	Design *int64 `json:"design"`
}

type VoiceRateRequest struct {
	Selection VoiceSelection `json:"selection"`
	TargetID  string         `json:"targetId"`
	Rates     VoiceRates     `json:"rates"`
}

type LibraryVoice struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Source           string     `json:"source"`
	SampleResourceID string     `json:"sampleResourceId,omitempty"`
	ActivateBefore   *time.Time `json:"activateBefore,omitempty"`
	Expired          bool       `json:"expired"`
}

type VoiceLibrary struct {
	TargetID        string                      `json:"targetId,omitempty"`
	Label           string                      `json:"label,omitempty"`
	System          map[string]string           `json:"system,omitempty"`
	Profiles        []LibraryVoice              `json:"profiles"`
	Clone           *protocol.VoiceSampleLimits `json:"clone,omitempty"`
	PreviewLimits   map[string]int              `json:"previewLimits,omitempty"`
	ActivationHours int                         `json:"activationHours"`
	Sync            bool                        `json:"sync"`
	CanSetRates     bool                        `json:"canSetRates"`
	Billing         bool                        `json:"billing"`
	Rates           VoiceRates                  `json:"rates"`
}

type voiceTarget struct {
	channel    *model.ModelChannel
	item       *model.ChannelModel
	meta       protocol.Metadata
	connection string
}

func (s *Service) voiceSelectionModel(userID string, selection VoiceSelection) (*model.ModelChannel, *model.ChannelModel, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, nil, err
	}
	if selection.LogicalModelID != "" {
		if selection.ChannelID != "" || selection.Model != "" {
			return nil, nil, InvalidModelSelection("请只指定一个音频模型")
		}
		if err := s.RequireFeature(FeatureFrontendModels); err != nil {
			return nil, nil, err
		}
		snapshot, err := s.routeCatalogSnapshot()
		if err != nil {
			return nil, nil, err
		}
		entry, ok := snapshot.Models[selection.LogicalModelID]
		if !ok || entry.Model.Capability != "audio" {
			return nil, nil, InvalidModelSelection("当前音频模型不可用")
		}
		intent := resolveModelRequestIntent(entry.ProductSpec, ModelRequestIntent{Capability: "audio"}, entry.Defaults)
		routes := s.eligibleLogicalRoutes(access, entry.Routes, intent, nil, entry.Model.PricePolicy == "channel")
		if len(routes) == 0 {
			return nil, nil, InvalidModelSelection("当前音频模型没有可用渠道")
		}
		// 音色库固定到一个可用账号，不能在打开面板和提交克隆之间随机换路。
		selection.ChannelID = routes[0].ChannelModel.ChannelID
		selection.Model = routes[0].ChannelModel.ModelKey
	}
	return s.loadSystemChannelSelectionModel(access, map[string]any{"channelId": selection.ChannelID, "model": selection.Model})
}

func (s *Service) resolveVoiceTarget(userID string, selection VoiceSelection, expected string) (*voiceTarget, error) {
	channel, item, err := s.voiceSelectionModel(userID, selection)
	if err != nil {
		return nil, err
	}
	if item.Capability != "audio" || (expected != "" && expected != item.ID) {
		return nil, InvalidModelSelection("音色所属渠道已变化，请重新打开音色库")
	}
	release, err := selectModelRelease(s.protocolRegistry(), string(item.Protocol), item.ProtocolRelease)
	if err != nil {
		return nil, err
	}
	adapter, ok := release.Registry.Resolve(string(item.Protocol))
	if !ok || adapter.Metadata().Voices == nil {
		if expected != "" {
			return nil, BadAuthRequest("当前渠道不支持音色管理")
		}
		return nil, nil
	}
	channel, err = s.SystemChannel(channel.ID)
	if err != nil {
		return nil, err
	}
	connection, err := s.protocolConnectionRef(channel)
	if err != nil {
		return nil, err
	}
	return &voiceTarget{channel: channel, item: item, meta: adapter.Metadata(), connection: connection}, nil
}

func (s *Service) voiceRates(itemID string) (VoiceRates, bool, error) {
	enabled, err := s.FeatureEnabled(FeatureCredits)
	if err != nil || !enabled {
		return VoiceRates{}, false, err
	}
	setting, err := s.repo.SystemSettingOptional("voice-price:" + itemID)
	if err != nil || setting == nil {
		return VoiceRates{}, true, err
	}
	var rates VoiceRates
	if err := json.Unmarshal([]byte(setting.ValueJSON), &rates); err != nil {
		return VoiceRates{}, true, err
	}
	return rates, true, nil
}

func (s *Service) SaveVoiceRates(actor *model.User, req VoiceRateRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if req.TargetID == "" {
		return BadAuthRequest("请选择音色所属渠道模型")
	}
	target, err := s.resolveVoiceTarget(actor.ID, req.Selection, req.TargetID)
	if err != nil {
		return err
	}
	for action, rate := range map[string]*int64{"clone": req.Rates.Clone, "design": req.Rates.Design} {
		if target.meta.Voices.Operation(action) == nil {
			if rate != nil {
				return BadAuthRequest("不能为未支持的音色操作设置价格")
			}
			continue
		}
		if rate == nil || *rate < 0 || *rate > maxCreditBalanceMicrocredits {
			return BadAuthRequest("请明确填写每次音色操作所需的积分")
		}
	}
	data, err := json.Marshal(req.Rates)
	if err != nil {
		return err
	}
	return s.repo.SaveSystemSetting(&model.SystemSetting{Key: "voice-price:" + target.item.ID, ValueJSON: string(data), UpdatedBy: actor.ID})
}

func (s *Service) VoiceLibrary(ctx context.Context, actor *model.User, selection VoiceSelection, syncTarget string) (*VoiceLibrary, error) {
	view := &VoiceLibrary{Profiles: []LibraryVoice{}}
	target, err := s.resolveVoiceTarget(actor.ID, selection, syncTarget)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return view, nil
	}
	v := target.meta.Voices
	view.TargetID = target.item.ID
	view.Label = firstNonEmpty(target.item.ChannelLabel, target.meta.Name)
	if selection.LogicalModelID == "" {
		view.Label = target.channel.Name
	}
	view.ActivationHours, view.System, view.Sync = v.ActivationHours, v.System, v.List != nil
	view.PreviewLimits = map[string]int{}
	if v.Clone != nil {
		view.Clone = v.Clone.Sample
		view.PreviewLimits["clone"] = v.Clone.PreviewLimit
	}
	if v.Design != nil {
		view.PreviewLimits["design"] = v.Design.PreviewLimit
	}
	view.CanSetRates = actor.Role == model.UserRoleAdmin
	view.Rates, view.Billing, err = s.voiceRates(view.TargetID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ManagedVoices(actor.ID, target.channel.ID, target.meta.ID, target.connection)
	if err != nil {
		return nil, err
	}
	if syncTarget != "" {
		if err := s.syncVoices(ctx, actor.ID, target, rows); err != nil {
			return nil, err
		}
	}
	for _, row := range rows {
		item := LibraryVoice{ID: row.ID, Name: row.Name, Source: row.Source, SampleResourceID: row.SampleResourceID}
		if row.ActivatedAt == nil {
			item.ActivateBefore = row.ActivateBefore
			item.Expired = voiceExpired(row)
		}
		view.Profiles = append(view.Profiles, item)
	}
	return view, nil
}

func voiceExpired(row repository.ManagedVoice) bool {
	return row.ActivatedAt == nil && row.ActivateBefore != nil && !time.Now().Before(*row.ActivateBefore)
}

func (s *Service) syncVoices(ctx context.Context, userID string, target *voiceTarget, rows []repository.ManagedVoice) error {
	v := target.meta.Voices
	if v.List == nil {
		return BadAuthRequest("此渠道不支持音色列表")
	}
	config, err := s.resolveProviderConfig(providerConfig{ChannelID: target.channel.ID, Model: target.item.ModelKey}, nil)
	if err != nil {
		return err
	}
	var activated []string
	for source, collection := range v.List.Collections {
		pending := map[string]int{}
		for i, row := range rows {
			if row.Source == source && row.ActivatedAt == nil {
				pending[row.RemoteID] = i
			}
		}
		req := protocol.VoiceRequest{Collection: collection}
		seen := map[string]bool{}
		for len(pending) > 0 {
			if seen[req.Cursor] {
				return errors.New("上游音色列表游标重复")
			}
			seen[req.Cursor] = true
			spec, err := req.Build(v.List.Create, target.meta.Auth)
			if err != nil {
				return err
			}
			body, err := executeProtocolRequest(withProviderRequestKind(ctx, "poll"), config, spec)
			if err != nil {
				return WrapAppError(502, "音色列表查询失败", err)
			}
			ids, next, err := v.ParseList(collection, body)
			if err != nil {
				return err
			}
			// 共享渠道的远端列表不代表当前用户的所有权，只更新本人的已有绑定。
			for _, id := range ids {
				if i, ok := pending[id]; ok {
					now := time.Now()
					rows[i].ActivatedAt = &now
					activated = append(activated, rows[i].ID)
					delete(pending, id)
				}
			}
			if next == "" {
				break
			}
			req.Cursor = next
		}
	}
	return s.repo.ActivateVoices(userID, activated)
}

func (s *Service) ownedVoice(userID, id string) (*repository.ManagedVoice, error) {
	row, err := s.repo.ManagedVoice(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, InvalidModelSelection("找不到可用的本人音色，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	if voiceExpired(*row) {
		return nil, InvalidModelSelection("音色已超过首次合成期限，请核对上游状态")
	}
	return row, nil
}

func voiceReference(config map[string]any) string {
	if id := strings.TrimSpace(stringValue(config["voiceProfileId"])); id != "" {
		return id
	}
	if key := stringValue(config["audioVoice"]); strings.HasPrefix(key, "profile:") {
		return strings.TrimPrefix(key, "profile:")
	}
	return ""
}
