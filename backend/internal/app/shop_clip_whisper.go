package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/repository"
)

const shopClipWhisperKey = "shop_clip_whisper_setting"

type ShopClipWhisperInput struct {
	BaseURL  string `json:"baseUrl"`
	Language string `json:"language"`
}

type shopClipWhisperStatus struct {
	ShopClipWhisperInput
	Source         string `json:"source"`
	HasEnvironment bool   `json:"hasEnvironment"`
}

func (s *Service) shopClipWhisper() (shopClipWhisperStatus, error) {
	cfg := shopClipWhisperStatus{Source: "none", HasEnvironment: strings.TrimSpace(os.Getenv(shopClipWhisperEnv)) != ""}
	cfg.Language = "auto"
	row, err := s.repo.SystemSettingOptional(shopClipWhisperKey)
	if err != nil {
		return cfg, err
	}
	if row != nil {
		cfg.Source = "admin"
		var input ShopClipWhisperInput
		if json.Unmarshal([]byte(row.ValueJSON), &input) != nil || input.Language == "" {
			return cfg, NewAppError(http.StatusConflict, "剪辑语音识别配置无效，请重新保存或恢复服务器配置")
		}
		cfg.ShopClipWhisperInput = input
	} else if cfg.HasEnvironment {
		cfg.Source = "environment"
	}
	return cfg, nil
}

func (s *Service) AdminShopClipWhisper(actor *model.User) (shopClipWhisperStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return shopClipWhisperStatus{}, err
	}
	return s.shopClipWhisper()
}

// A blank address deliberately keeps the server-managed endpoint, including
// when the administrator only wants to change the recognition language.
func (input ShopClipWhisperInput) endpoint() (string, error) {
	switch input.Language {
	case "auto", "zh", "en", "ja", "ko", "fr", "de", "es", "pt", "ru", "it", "th", "vi", "id", "ms", "ar":
	default:
		return "", BadAuthRequest("请选择有效的剪辑识别语言")
	}
	raw := input.BaseURL
	if raw == "" {
		raw = strings.TrimRight(strings.TrimSpace(os.Getenv(shopClipWhisperEnv)), "/")
	}
	if raw == "" {
		return "", BadAuthRequest("尚未配置剪辑专用 Whisper，请填写服务地址")
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") || (u.Scheme != "https" && u.Scheme != "http") {
		return "", BadAuthRequest("请填写不含账号、查询参数或片段的 Whisper HTTP 或 HTTPS 地址")
	}
	if u.Scheme == "http" && !outbound.AllowedPrivateUpstreamHost(u.Hostname()) {
		return "", BadAuthRequest("Whisper 公网地址需使用 HTTPS，内网主机需由服务器单独放行")
	}
	return raw, nil
}

func parseShopClipWhisper(input ShopClipWhisperInput) (ShopClipWhisperInput, string, error) {
	if raw := strings.TrimSpace(input.BaseURL); raw != "" {
		input.BaseURL = strings.TrimSuffix(strings.TrimRight(raw, "/"), "/inference")
		if input.BaseURL == "" {
			return input, "", BadAuthRequest("请填写完整的 Whisper 服务地址")
		}
	} else {
		input.BaseURL = ""
	}
	baseURL, err := input.endpoint()
	if err != nil {
		return input, "", err
	}
	if _, err = outbound.ValidateCustomRelayURL(baseURL); err != nil {
		return input, "", BadAuthRequest("Whisper 地址不可用，请检查域名和服务器的可信主机配置")
	}
	return input, baseURL, nil
}

func (s *Service) UpdateShopClipWhisper(actor *model.User, input *ShopClipWhisperInput) (shopClipWhisperStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return shopClipWhisperStatus{}, err
	}
	var row *model.SystemSetting
	action, summary := "shop_clip_whisper.reset", "恢复剪辑专用语音识别的服务器配置"
	if input != nil {
		cfg, _, err := parseShopClipWhisper(*input)
		if err != nil {
			return shopClipWhisperStatus{}, err
		}
		data, err := json.Marshal(cfg)
		if err != nil {
			return shopClipWhisperStatus{}, err
		}
		row = &model.SystemSetting{Key: shopClipWhisperKey, ValueJSON: string(data), UpdatedBy: actor.ID}
		action, summary = "shop_clip_whisper.save", "更新剪辑专用语音识别配置"
	}
	event, err := newAdminAuditEvent(actor, action, "setting", shopClipWhisperKey, summary, nil)
	if err != nil {
		return shopClipWhisperStatus{}, err
	}
	err = s.repo.Transaction(func(tx *repository.Repository) error {
		if row == nil {
			if err := tx.DeleteSystemSetting(shopClipWhisperKey); err != nil {
				return err
			}
		} else if err := tx.SaveSystemSetting(row); err != nil {
			return err
		}
		return tx.AppendAdminAudit(event)
	})
	if err != nil {
		return shopClipWhisperStatus{}, err
	}
	return s.shopClipWhisper()
}

func (s *Service) TestShopClipWhisper(ctx context.Context, actor *model.User, input ShopClipWhisperInput) (int64, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return 0, err
	}
	_, baseURL, err := parseShopClipWhisper(input)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return 0, BadAuthRequest("Whisper 服务地址无效")
	}
	started := time.Now()
	resp, err := outbound.CustomRelayHTTPClient(8 * time.Second).Do(req)
	if err != nil {
		return 0, NewAppError(http.StatusUnprocessableEntity, "无法连接剪辑 Whisper，请检查服务地址和网络")
	}
	defer resp.Body.Close()
	var data struct {
		Status string `json:"status"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&data) != nil || data.Status != "ok" {
		return 0, NewAppError(http.StatusUnprocessableEntity, "Whisper 未就绪，请确认模型已加载且 /health 返回正常")
	}
	return time.Since(started).Milliseconds(), nil
}
