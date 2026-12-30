package app

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

const userBackgroundMaxBytes int64 = 100 << 20

var userBackgroundColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type UserAppearancePatch struct {
	BackgroundResourceID     *string                   `json:"backgroundResourceId"`
	DarkBackgroundResourceID *string                   `json:"darkBackgroundResourceId"`
	BackgroundColor          *string                   `json:"backgroundColor"`
	DarkBackgroundColor      *string                   `json:"darkBackgroundColor"`
	BackgroundPresetID       *string                   `json:"backgroundPresetId"`
	DarkBackgroundPresetID   *string                   `json:"darkBackgroundPresetId"`
	NightBackgroundDimmed    *bool                     `json:"nightBackgroundDimmed"`
	AssistantAvatar          *PersonalAvatarPreference `json:"assistantAvatar"`
}

type PersonalAvatarPreference struct {
	Choice       string               `json:"choice"`
	CustomAvatar *PersonalAvatarAsset `json:"customAvatar,omitempty"`
}

type PersonalAvatarAsset struct {
	Type       string            `json:"type"`
	ResourceID string            `json:"resourceId"`
	Entry      string            `json:"entry,omitempty"`
	ClipStates map[string]string `json:"clipStates,omitempty"`
}

type UserAppearanceView struct {
	model.UserAppearance
	AssistantAvatar *PersonalAvatarPreference `json:"assistantAvatar,omitempty"`
}

func userAppearanceView(row model.UserAppearance) (*UserAppearanceView, error) {
	view := &UserAppearanceView{UserAppearance: row}
	if row.AssistantAvatarJSON != "" {
		if err := json.Unmarshal([]byte(row.AssistantAvatarJSON), &view.AssistantAvatar); err != nil {
			return nil, err
		}
	}
	return view, nil
}

func (s *Service) UserAppearance(actor *model.User) (*UserAppearanceView, error) {
	if err := requirePersonalAppearanceActor(actor); err != nil {
		return nil, err
	}
	row, err := s.repo.UserAppearance(actor.ID)
	if err != nil {
		return nil, err
	}
	return userAppearanceView(row)
}

func (s *Service) PatchUserAppearance(actor *model.User, patch UserAppearancePatch) (*UserAppearanceView, error) {
	if err := requirePersonalAppearanceActor(actor); err != nil {
		return nil, err
	}
	fields := map[string]any{}
	var ids []string
	for _, slot := range []struct {
		prefix                  string
		resource, color, preset *string
	}{
		{"background_", patch.BackgroundResourceID, patch.BackgroundColor, patch.BackgroundPresetID},
		{"dark_background_", patch.DarkBackgroundResourceID, patch.DarkBackgroundColor, patch.DarkBackgroundPresetID},
	} {
		if slot.resource == nil && slot.color == nil && slot.preset == nil {
			continue
		}
		if (slot.resource != nil && slot.color != nil) || (slot.preset != nil && (slot.resource != nil || slot.color != nil)) {
			return nil, BadAuthRequest("每个背景只能选择资源、纯色或内置预设中的一种")
		}
		id, mime, color, preset := "", "", "", ""
		switch {
		case slot.resource != nil && *slot.resource != "":
			resource, err := s.personalAppearanceResource(actor.ID, *slot.resource)
			if err != nil {
				return nil, err
			}
			if !validBackgroundResource(resource) {
				return nil, BadAuthRequest("背景须为已上传的 PNG、JPEG、WebP、GIF 或 MP4，最大 100 MiB")
			}
			id, mime = resource.ID, resource.MimeType
			ids = append(ids, id)
		case slot.color != nil && *slot.color != "":
			if !userBackgroundColorPattern.MatchString(*slot.color) {
				return nil, BadAuthRequest("背景颜色须为 #RRGGBB 格式")
			}
			color = strings.ToLower(*slot.color)
		case slot.preset != nil && *slot.preset != "":
			if len(*slot.preset) != 1 || *slot.preset < "1" || *slot.preset > "7" {
				return nil, BadAuthRequest("背景预设不存在")
			}
			preset = *slot.preset
		}
		fields[slot.prefix+"resource_id"], fields[slot.prefix+"media_type"] = id, mime
		fields[slot.prefix+"color"], fields[slot.prefix+"preset_id"] = color, preset
	}
	if patch.NightBackgroundDimmed != nil {
		fields["night_background_dimmed"] = *patch.NightBackgroundDimmed
	}
	if avatar := patch.AssistantAvatar; avatar != nil {
		if err := s.validatePersonalAvatarPreference(actor, avatar); err != nil {
			return nil, err
		}
		id := ""
		if avatar.CustomAvatar != nil {
			id = avatar.CustomAvatar.ResourceID
			ids = append(ids, id)
		}
		encoded, err := json.Marshal(avatar)
		if err != nil {
			return nil, err
		}
		fields["assistant_avatar_json"], fields["assistant_resource_id"] = string(encoded), id
	}
	if len(fields) == 0 {
		return nil, BadAuthRequest("请提供需要修改的外观设置")
	}
	row, err := s.repo.PatchUserAppearance(actor.ID, fields, ids)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("账号或外观资源已变化，请刷新重试")
	}
	if err != nil {
		return nil, err
	}
	return userAppearanceView(row)
}

func (s *Service) personalAppearanceResource(userID, id string) (*model.Resource, error) {
	if id == "" || len(id) > 36 {
		return nil, BadAuthRequest("外观资源编号无效")
	}
	resource, err := s.repo.ResourceForUser(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("外观资源不存在")
	}
	if err != nil {
		return nil, err
	}
	if resource.Status != model.ResourceStatusReady || resource.Size <= 0 {
		return nil, BadAuthRequest("外观资源尚未就绪")
	}
	return resource, nil
}

func validBackgroundResource(resource *model.Resource) bool {
	if resource.Size > userBackgroundMaxBytes {
		return false
	}
	switch resource.MimeType {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return resource.Kind == "image"
	case "video/mp4":
		return resource.Kind == "video"
	default:
		return false
	}
}

func (s *Service) validatePersonalAvatarPreference(actor *model.User, avatar *PersonalAvatarPreference) error {
	switch avatar.Choice {
	case "site", "classic", "orb", "preset:bluefox", "preset:orangecat", "preset:robot", "preset:whitefox":
	case "custom":
		if avatar.CustomAvatar == nil {
			return BadAuthRequest("请先上传助手形象")
		}
	default:
		return BadAuthRequest("未知助手形象")
	}
	custom := avatar.CustomAvatar
	if custom == nil {
		return nil
	}
	resource, err := s.personalAppearanceResource(actor.ID, custom.ResourceID)
	if err != nil {
		return err
	}
	switch custom.Type {
	case "image":
		if custom.Entry != "" || len(custom.ClipStates) != 0 || resource.Kind != "image" || resource.Size > 10<<20 || (resource.MimeType != "image/png" && resource.MimeType != "image/jpeg" && resource.MimeType != "image/webp") {
			return BadAuthRequest("助手图片须为 10 MiB 以内的 PNG、JPEG 或 WebP")
		}
	case "live2d":
		if len(custom.ClipStates) != 0 {
			return BadAuthRequest("Live2D 不支持动画片段映射")
		}
		entry, err := s.validateLive2DResource(actor, resource.ID, "")
		if err != nil {
			return err
		}
		if custom.Entry != entry {
			return BadAuthRequest("Live2D 入口与模型不符")
		}
	case "bundle":
		if custom.Entry != "" {
			return BadAuthRequest("动画包不支持 Live2D 入口")
		}
		manifest, err := s.validateAgentAvatarBundleResource(actor, resource.ID, "")
		if err != nil {
			return err
		}
		for state, clip := range custom.ClipStates {
			if (!validAvatarState(state) && state != "waiting_user") || manifest.Clips[clip] == "" {
				return BadAuthRequest("动画状态或片段无效")
			}
		}
	default:
		return BadAuthRequest("未知助手资源类型")
	}
	return nil
}
