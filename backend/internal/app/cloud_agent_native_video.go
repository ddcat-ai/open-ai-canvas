package app

import (
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const nativeVideoProtocolsSettingKey = "cloud_agent_native_video_protocols"

var defaultNativeVideoProtocols = []string{
	"km-kemei-qwen-omni",
	"chat-completion",
	"openai-response",
	"gemini-generate-content",
	"wagaga-gemini",
	"a6api-chat",
}

var nativeVideoProtocolPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// NativeVideoProtocolSetting 是后台「原生视频协议」设置。协议白名单决定 Agent
// 视频拆解在发请求前是否允许该文本协议，模型自身仍需声明 maxVideos > 0。
type NativeVideoProtocolSetting struct {
	Protocols []string   `json:"protocols"`
	Defaults  []string   `json:"defaults"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type NativeVideoProtocolsRequest struct {
	Protocols []string `json:"protocols"`
}

func normalizeNativeVideoProtocols(input []string) ([]string, error) {
	result := make([]string, 0, len(input))
	seen := map[string]bool{}
	for _, raw := range input {
		protocol := strings.ToLower(strings.TrimSpace(raw))
		if protocol == "" {
			continue
		}
		if !nativeVideoProtocolPattern.MatchString(protocol) {
			return nil, BadAuthRequest("协议 ID 格式无效：" + protocol)
		}
		if seen[protocol] {
			continue
		}
		if len(result) >= 64 {
			return nil, BadAuthRequest("原生视频协议最多 64 个")
		}
		seen[protocol] = true
		result = append(result, protocol)
	}
	return result, nil
}

func cloneNativeVideoDefaults() []string {
	return append([]string(nil), defaultNativeVideoProtocols...)
}

func (s *Service) readNativeVideoProtocolSetting() (NativeVideoProtocolSetting, error) {
	setting, err := s.repo.SystemSetting(nativeVideoProtocolsSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NativeVideoProtocolSetting{
			Protocols: cloneNativeVideoDefaults(),
			Defaults:  cloneNativeVideoDefaults(),
		}, nil
	}
	if err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	var stored NativeVideoProtocolsRequest
	if err := json.Unmarshal([]byte(setting.ValueJSON), &stored); err != nil {
		slog.Warn("invalid native video protocol setting; using defaults", "error", err)
		return NativeVideoProtocolSetting{
			Protocols: cloneNativeVideoDefaults(),
			Defaults:  cloneNativeVideoDefaults(),
		}, nil
	}
	protocols, err := normalizeNativeVideoProtocols(stored.Protocols)
	if err != nil {
		slog.Warn("invalid native video protocol setting; using defaults", "error", err)
		return NativeVideoProtocolSetting{
			Protocols: cloneNativeVideoDefaults(),
			Defaults:  cloneNativeVideoDefaults(),
		}, nil
	}
	return NativeVideoProtocolSetting{
		Protocols: protocols,
		Defaults:  cloneNativeVideoDefaults(),
		UpdatedAt: &setting.UpdatedAt,
	}, nil
}

// nativeVideoProtocols 返回当前运行时白名单；数据库异常时使用默认值，避免把
// 已有的原生视频能力因为一次读取失败全部关掉。
func (s *Service) nativeVideoProtocols() []string {
	setting, err := s.readNativeVideoProtocolSetting()
	if err != nil {
		slog.Warn("read native video protocol setting failed; using defaults", "error", err)
		return cloneNativeVideoDefaults()
	}
	return setting.Protocols
}

func (s *Service) AdminNativeVideoProtocols(actor *model.User) (NativeVideoProtocolSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	return s.readNativeVideoProtocolSetting()
}

func (s *Service) UpdateNativeVideoProtocols(actor *model.User, req NativeVideoProtocolsRequest) (NativeVideoProtocolSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	protocols, err := normalizeNativeVideoProtocols(req.Protocols)
	if err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	encoded, err := json.Marshal(NativeVideoProtocolsRequest{Protocols: protocols})
	if err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	setting := &model.SystemSetting{
		Key:       nativeVideoProtocolsSettingKey,
		ValueJSON: string(encoded),
		UpdatedBy: actor.ID,
	}
	current, err := s.repo.SystemSetting(nativeVideoProtocolsSettingKey)
	if err == nil {
		setting.CreatedAt = current.CreatedAt
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return NativeVideoProtocolSetting{}, err
	}
	if err := s.repo.SaveSystemSetting(setting); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	if err := s.appendAdminAudit(actor, "native_video_protocols.update", "system_setting", nativeVideoProtocolsSettingKey, "更新原生视频协议白名单", map[string]any{"protocols": protocols}); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	return s.readNativeVideoProtocolSetting()
}

func (s *Service) ResetNativeVideoProtocols(actor *model.User) (NativeVideoProtocolSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	setting, err := s.readNativeVideoProtocolSetting()
	if err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	if setting.UpdatedAt == nil {
		return setting, nil
	}
	// 删除配置即恢复默认；保留 UpdatedAt 语义，避免删除空配置时写审计噪音。
	if err := s.repo.DeleteSystemSetting(nativeVideoProtocolsSettingKey); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return NativeVideoProtocolSetting{}, err
	}
	if err := s.appendAdminAudit(actor, "native_video_protocols.reset", "system_setting", nativeVideoProtocolsSettingKey, "恢复默认原生视频协议白名单", map[string]any{"protocols": cloneNativeVideoDefaults()}); err != nil {
		return NativeVideoProtocolSetting{}, err
	}
	return s.readNativeVideoProtocolSetting()
}

func nativeVideoProtocolAllowed(protocol string, allowed []string) bool {
	return slices.Contains(allowed, strings.ToLower(strings.TrimSpace(protocol)))
}
