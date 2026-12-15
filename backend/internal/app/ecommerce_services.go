package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	sandbaseService    = "sandbase"
	volcService        = "volc"
	braveService       = "brave"
	ecommerceKeyPrefix = "ecommerce_service_key_"
)

var ecommerceServiceEnv = map[string]string{
	sandbaseService: "SANDBASE_API_KEY",
	volcService:     "VOLC_WEB_SEARCH_API_KEY",
	braveService:    "BRAVE_SEARCH_API_KEY",
}

type ecommerceServiceStatus struct {
	Provider       string `json:"provider"`
	Source         string `json:"source"`
	HasEnvironment bool   `json:"hasEnvironment"`
	Unreadable     bool   `json:"unreadable"`
}

// Only an absent override permits falling back to the server's key.
func (s *Service) ecommerceServiceKey(provider string) (string, ecommerceServiceStatus, error) {
	status := ecommerceServiceStatus{Provider: provider, Source: "none"}
	env, ok := ecommerceServiceEnv[provider]
	if !ok {
		return "", status, BadAuthRequest("未知的电商服务")
	}
	serverKey := strings.TrimSpace(os.Getenv(env))
	status.HasEnvironment = serverKey != ""
	row, err := s.repo.SystemSettingOptional(ecommerceKeyPrefix + provider)
	if err != nil {
		return "", status, err
	}
	if row == nil {
		if status.HasEnvironment {
			status.Source = "environment"
		}
		return serverKey, status, nil
	}
	status.Source = "admin"
	var encrypted string
	if json.Unmarshal([]byte(row.ValueJSON), &encrypted) == nil && strings.HasPrefix(encrypted, encryptedSettingPrefix) {
		if key, err := s.decryptSettingSecret(encrypted); err == nil && key != "" {
			return key, status, nil
		}
	}
	status.Unreadable = true
	return "", status, NewAppError(http.StatusConflict, "后台密钥无法解密，请检查存储加密密钥或重新配置")
}

func (s *Service) AdminEcommerceServices(actor *model.User) ([]ecommerceServiceStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	statuses := make([]ecommerceServiceStatus, 0, len(ecommerceServiceEnv))
	for _, provider := range []string{sandbaseService, volcService, braveService} {
		_, status, err := s.ecommerceServiceKey(provider)
		if err != nil && !status.Unreadable {
			return nil, err
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

func parseEcommerceServiceKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" || len(key) > 2048 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return "", BadAuthRequest("请输入有效的服务密钥，不能包含空格或换行")
	}
	return key, nil
}

// nil removes only the selected override. The server environment is never modified.
func (s *Service) UpdateEcommerceServiceKey(actor *model.User, provider string, input *string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	env, ok := ecommerceServiceEnv[provider]
	if !ok {
		return BadAuthRequest("未知的电商服务")
	}
	setting := &model.SystemSetting{Key: ecommerceKeyPrefix + provider, UpdatedBy: actor.ID}
	action, summary := "ecommerce_service.remove", "移除电商服务后台密钥"
	if input != nil {
		key, err := parseEcommerceServiceKey(*input)
		if err != nil {
			return err
		}
		encrypted, err := s.encryptSettingSecret(key)
		if err != nil {
			return NewAppError(http.StatusInternalServerError, "无法加密服务密钥，请检查存储配置")
		}
		encoded, err := json.Marshal(encrypted)
		if err != nil {
			return err
		}
		setting.ValueJSON = string(encoded)
		action, summary = "ecommerce_service.save", "更新电商服务后台密钥"
	}
	event, err := newAdminAuditEvent(actor, action, "setting", setting.Key, summary, nil)
	if err != nil {
		return err
	}
	return s.repo.Transaction(func(tx *repository.Repository) error {
		if input != nil {
			if err := tx.SaveSystemSetting(setting); err != nil {
				return err
			}
		} else {
			if provider == sandbaseService && strings.TrimSpace(os.Getenv(env)) == "" {
				cfg, err := tx.DouyinConfig()
				if err != nil {
					return err
				}
				if cfg.Auto {
					return NewAppError(http.StatusConflict, "请先关闭爆款视频自动采集，再移除唯一的 SandBase 密钥")
				}
			}
			if err := tx.DeleteSystemSetting(setting.Key); err != nil {
				return err
			}
		}
		return tx.AppendAdminAudit(event)
	})
}

type ecommerceServiceTestResult struct {
	Source    string `json:"source"`
	ElapsedMS int64  `json:"elapsedMs"`
}

func (s *Service) TestEcommerceService(ctx context.Context, actor *model.User, provider string, draft *string) (*ecommerceServiceTestResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, ok := ecommerceServiceEnv[provider]; !ok {
		return nil, BadAuthRequest("未知的电商服务")
	}
	var key string
	var err error
	source := "draft"
	if draft != nil {
		key, err = parseEcommerceServiceKey(*draft)
	} else {
		var status ecommerceServiceStatus
		key, status, err = s.ecommerceServiceKey(provider)
		source = status.Source
	}
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, BadAuthRequest("尚未配置此服务，请先输入密钥")
	}
	// Record the attempt before spending provider quota. Never persist request or response data.
	if err := s.appendAdminAudit(actor, "ecommerce_service.test", "setting", ecommerceKeyPrefix+provider, "发起电商服务连通性测试", map[string]string{"source": source}); err != nil {
		return nil, err
	}
	start := time.Now()
	const query = "电子商务"
	switch provider {
	case sandbaseService:
		_, _, err = fetchDouyin(ctx, 1001, 1, key)
	case volcService:
		_, err = volcWebSearch(ctx, ecommerceSearchHTTP, key, webSearchArgs{Query: query, Count: 1})
	case braveService:
		_, err = braveWebSearch(ctx, key, query, 1)
	}
	if err != nil {
		return nil, NewAppError(http.StatusUnprocessableEntity, err.Error())
	}
	return &ecommerceServiceTestResult{Source: source, ElapsedMS: time.Since(start).Milliseconds()}, nil
}
