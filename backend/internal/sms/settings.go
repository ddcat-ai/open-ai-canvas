package sms

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const SettingKey = "sms"

type AliyunSetting struct {
	AccessKeyID     string `json:"accessKeyId"`
	AccessKeySecret string `json:"accessKeySecret"`
	SignName        string `json:"signName"`
	TemplateCode    string `json:"templateCode"`
}

type TencentSetting struct {
	SecretID   string `json:"secretId"`
	SecretKey  string `json:"secretKey"`
	SDKAppID   string `json:"sdkAppId"`
	SignName   string `json:"signName"`
	TemplateID string `json:"templateId"`
}

type RiskSetting struct {
	MaxVerifyAttempts   int `json:"maxVerifyAttempts"`
	SendIntervalSeconds int `json:"sendIntervalSeconds"`
	DailySendLimit      int `json:"dailySendLimit"`
}

type SettingRequest struct {
	Enabled  bool           `json:"enabled"`
	Provider string         `json:"provider"`
	Aliyun   AliyunSetting  `json:"aliyun"`
	Tencent  TencentSetting `json:"tencent"`
	Risk     RiskSetting    `json:"risk"`
}

type PublicAliyunSetting struct {
	AccessKeyID        string `json:"accessKeyId"`
	HasAccessKeySecret bool   `json:"hasAccessKeySecret"`
	SignName           string `json:"signName"`
	TemplateCode       string `json:"templateCode"`
}

type PublicTencentSetting struct {
	SecretID     string `json:"secretId"`
	HasSecretKey bool   `json:"hasSecretKey"`
	SDKAppID     string `json:"sdkAppId"`
	SignName     string `json:"signName"`
	TemplateID   string `json:"templateId"`
}

type PublicSetting struct {
	Enabled   bool                 `json:"enabled"`
	Provider  string               `json:"provider"`
	Aliyun    PublicAliyunSetting  `json:"aliyun"`
	Tencent   PublicTencentSetting `json:"tencent"`
	Risk      RiskSetting          `json:"risk"`
	UpdatedBy string               `json:"updatedBy"`
	CreatedAt time.Time            `json:"createdAt"`
	UpdatedAt time.Time            `json:"updatedAt"`
}

type settingValue struct {
	SettingRequest
	ManagedChannelIDs map[string]string `json:"managedChannelIds,omitempty"`
}

type TestSettingRequest struct {
	Phone    string         `json:"phone"`
	Provider string         `json:"provider"`
	Aliyun   AliyunSetting  `json:"aliyun"`
	Tencent  TencentSetting `json:"tencent"`
}

type Policy struct {
	Enabled bool
	Risk    RiskSetting
}

func DefaultRisk() RiskSetting {
	return RiskSetting{MaxVerifyAttempts: 5, SendIntervalSeconds: 60, DailySendLimit: 20}
}

func normalizeRisk(risk RiskSetting) RiskSetting {
	defaults := DefaultRisk()
	if risk.MaxVerifyAttempts == 0 {
		risk.MaxVerifyAttempts = defaults.MaxVerifyAttempts
	}
	if risk.SendIntervalSeconds == 0 {
		risk.SendIntervalSeconds = defaults.SendIntervalSeconds
	}
	if risk.DailySendLimit == 0 {
		risk.DailySendLimit = defaults.DailySendLimit
	}
	return risk
}

func validateRisk(risk RiskSetting) error {
	if risk.MaxVerifyAttempts < 1 || risk.MaxVerifyAttempts > 10 {
		return kernel.BadAuthRequest("单条验证码可尝试次数需在 1-10 之间")
	}
	if risk.SendIntervalSeconds < 30 || risk.SendIntervalSeconds > 600 {
		return kernel.BadAuthRequest("验证码发送间隔需在 30-600 秒之间")
	}
	if risk.DailySendLimit < 1 || risk.DailySendLimit > 100 {
		return kernel.BadAuthRequest("每日验证码发送上限需在 1-100 条之间")
	}
	return nil
}

// Missing settings retain the native channel behavior; a saved switch gates all SMS.
func ReadPolicy(repo *repository.Repository) (Policy, error) {
	policy := Policy{Enabled: true, Risk: DefaultRisk()}
	setting, err := repo.SystemSettingOptional(SettingKey)
	if err != nil || setting == nil {
		return policy, err
	}
	var value SettingRequest
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return Policy{}, kernel.NewAppError(503, "短信配置格式无效")
	}
	value.Risk = normalizeRisk(value.Risk)
	if err := validateRisk(value.Risk); err != nil {
		return Policy{}, kernel.NewAppError(503, "短信风控配置无效")
	}
	return Policy{Enabled: value.Enabled, Risk: value.Risk}, nil
}

func normalizeSetting(req SettingRequest) SettingRequest {
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	req.Aliyun.AccessKeyID = strings.TrimSpace(req.Aliyun.AccessKeyID)
	req.Aliyun.AccessKeySecret = strings.TrimSpace(req.Aliyun.AccessKeySecret)
	req.Aliyun.SignName = strings.TrimSpace(req.Aliyun.SignName)
	req.Aliyun.TemplateCode = strings.TrimSpace(req.Aliyun.TemplateCode)
	req.Tencent.SecretID = strings.TrimSpace(req.Tencent.SecretID)
	req.Tencent.SecretKey = strings.TrimSpace(req.Tencent.SecretKey)
	req.Tencent.SDKAppID = strings.TrimSpace(req.Tencent.SDKAppID)
	req.Tencent.SignName = strings.TrimSpace(req.Tencent.SignName)
	req.Tencent.TemplateID = strings.TrimSpace(req.Tencent.TemplateID)
	req.Risk = normalizeRisk(req.Risk)
	return req
}

func providerComplete(req SettingRequest, provider string) bool {
	if provider == Aliyun {
		return req.Aliyun.AccessKeyID != "" && req.Aliyun.AccessKeySecret != "" && req.Aliyun.SignName != "" && req.Aliyun.TemplateCode != ""
	}
	return provider == Tencent && req.Tencent.SecretID != "" && req.Tencent.SecretKey != "" && req.Tencent.SDKAppID != "" && req.Tencent.SignName != "" && req.Tencent.TemplateID != ""
}

func validateSetting(req SettingRequest) error {
	if PluginID(req.Provider) == "" {
		return kernel.BadAuthRequest("请选择阿里云或腾讯云短信服务商")
	}
	if err := validateRisk(req.Risk); err != nil {
		return err
	}
	for _, field := range []string{req.Aliyun.AccessKeyID, req.Aliyun.AccessKeySecret, req.Tencent.SecretID, req.Tencent.SecretKey} {
		if len(field) > 512 || strings.ContainsAny(field, "\r\n") {
			return kernel.BadAuthRequest("短信凭据长度或格式无效")
		}
	}
	for _, field := range []string{req.Aliyun.SignName, req.Tencent.SignName, req.Tencent.SDKAppID} {
		if len(field) > 80 || strings.ContainsAny(field, "\r\n") {
			return kernel.BadAuthRequest("短信签名或 SDKAppID 长度或格式无效")
		}
	}
	for _, field := range []string{req.Aliyun.TemplateCode, req.Tencent.TemplateID} {
		if len(field) > 100 || strings.ContainsAny(field, "\r\n") {
			return kernel.BadAuthRequest("短信模板 ID 长度或格式无效")
		}
	}
	if req.Enabled && !providerComplete(req, req.Provider) {
		return kernel.BadAuthRequest("启用短信前请完整填写所选服务商的凭据、签名和模板")
	}
	return nil
}

func mergeSettingSecrets(next *SettingRequest, current SettingRequest) error {
	if next.Aliyun.AccessKeySecret == "" {
		if current.Aliyun.AccessKeySecret != "" && next.Aliyun.AccessKeyID != current.Aliyun.AccessKeyID {
			return kernel.BadAuthRequest("更换阿里云 AccessKeyId 时请同时填写新的 AccessKeySecret")
		}
		next.Aliyun.AccessKeySecret = current.Aliyun.AccessKeySecret
	}
	if next.Tencent.SecretKey == "" {
		if current.Tencent.SecretKey != "" && next.Tencent.SecretID != current.Tencent.SecretID {
			return kernel.BadAuthRequest("更换腾讯云 SecretId 时请同时填写新的 SecretKey")
		}
		next.Tencent.SecretKey = current.Tencent.SecretKey
	}
	return nil
}

func (s *Service) readSetting() (*model.SystemSetting, settingValue, error) {
	setting, err := s.repo.SystemSettingOptional(SettingKey)
	value := settingValue{SettingRequest: SettingRequest{Provider: Aliyun, Risk: DefaultRisk()}, ManagedChannelIDs: map[string]string{}}
	if err != nil || setting == nil {
		return setting, value, err
	}
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return nil, value, kernel.NewAppError(503, "短信配置格式无效")
	}
	value.SettingRequest = normalizeSetting(value.SettingRequest)
	value.Aliyun.AccessKeySecret, err = s.host.DecryptSecret(value.Aliyun.AccessKeySecret)
	if err != nil {
		return nil, value, err
	}
	value.Tencent.SecretKey, err = s.host.DecryptSecret(value.Tencent.SecretKey)
	if err != nil {
		return nil, value, err
	}
	if err := validateSetting(value.SettingRequest); err != nil {
		return nil, value, kernel.NewAppError(503, "短信配置格式无效")
	}
	if value.ManagedChannelIDs == nil {
		value.ManagedChannelIDs = map[string]string{}
	}
	return setting, value, nil
}

func publicSetting(setting *model.SystemSetting, value settingValue) *PublicSetting {
	result := &PublicSetting{
		Enabled: value.Enabled, Provider: value.Provider, Risk: value.Risk,
		Aliyun:  PublicAliyunSetting{AccessKeyID: value.Aliyun.AccessKeyID, HasAccessKeySecret: value.Aliyun.AccessKeySecret != "", SignName: value.Aliyun.SignName, TemplateCode: value.Aliyun.TemplateCode},
		Tencent: PublicTencentSetting{SecretID: value.Tencent.SecretID, HasSecretKey: value.Tencent.SecretKey != "", SDKAppID: value.Tencent.SDKAppID, SignName: value.Tencent.SignName, TemplateID: value.Tencent.TemplateID},
	}
	if setting != nil {
		result.UpdatedBy, result.CreatedAt, result.UpdatedAt = setting.UpdatedBy, setting.CreatedAt, setting.UpdatedAt
	}
	return result
}

func (s *Service) AdminSetting(actor *model.User) (*PublicSetting, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	setting, value, err := s.readSetting()
	if err != nil {
		return nil, err
	}
	if setting == nil {
		// Report actual existing availability without writing a new global switch.
		for _, purpose := range smsPurposes {
			available, err := s.Available(purpose)
			if err != nil {
				return nil, err
			}
			value.Enabled = value.Enabled || available
		}
	}
	return publicSetting(setting, value), nil
}

type providerActivator interface {
	ActivateSMSProvider(*model.User, string) (func() error, error)
}

func (s *Service) UpdateSetting(actor *model.User, req SettingRequest, audits ...*model.AdminAuditEvent) (*PublicSetting, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if err := validateRisk(req.Risk); err != nil {
		return nil, err
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	currentSetting, current, err := s.readSetting()
	if err != nil {
		return nil, err
	}
	next := normalizeSetting(req)
	if err := mergeSettingSecrets(&next, current.SettingRequest); err != nil {
		return nil, err
	}
	if err := validateSetting(next); err != nil {
		return nil, err
	}
	value := settingValue{SettingRequest: next, ManagedChannelIDs: current.ManagedChannelIDs}
	channels := make([]model.SMSChannel, 0, 2)
	for _, provider := range []string{Aliyun, Tencent} {
		id := value.ManagedChannelIDs[provider]
		if id == "" && !providerComplete(next, provider) {
			continue
		}
		row := &model.SMSChannel{ID: kernel.NewID(), CreatedAt: time.Now()}
		if id != "" {
			row, err = s.repo.SMSChannel(id)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, kernel.NewAppError(409, "托管短信渠道已变化，请重新读取配置")
			}
			if err != nil {
				return nil, err
			}
		}
		if providerComplete(next, provider) {
			if err := s.configureManagedChannel(row, next, provider); err != nil {
				return nil, err
			}
		}
		row.Enabled = next.Enabled && next.Provider == provider && providerComplete(next, provider)
		row.UpdatedAt = time.Now()
		value.ManagedChannelIDs[provider] = row.ID
		channels = append(channels, *row)
	}
	stored := value
	stored.Aliyun.AccessKeySecret, err = s.host.EncryptSecret(value.Aliyun.AccessKeySecret)
	if err != nil {
		return nil, err
	}
	stored.Tencent.SecretKey, err = s.host.EncryptSecret(value.Tencent.SecretKey)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	setting := &model.SystemSetting{Key: SettingKey, ValueJSON: string(raw), UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if currentSetting != nil {
		setting.CreatedAt = currentSetting.CreatedAt
	}
	var rollback func() error
	if next.Enabled {
		if activator, ok := s.host.(providerActivator); ok {
			rollback, err = activator.ActivateSMSProvider(actor, next.Provider)
		} else {
			var enabled bool
			enabled, err = s.ready(next.Provider)
			if err == nil && !enabled {
				err = kernel.BadAuthRequest("请先启用所选短信服务商插件")
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if err := s.repo.SaveSMSSettingAndChannels(setting, currentSetting, channels, audits...); err != nil {
		if rollback != nil {
			if rollbackErr := rollback(); rollbackErr != nil {
				return nil, kernel.NewAppError(503, "短信配置保存失败，恢复插件状态也失败，请在插件管理核对状态")
			}
		}
		if errors.Is(err, repository.ErrChannelConflict) {
			return nil, kernel.NewAppError(409, "短信配置已变化，请重新读取后保存")
		}
		return nil, err
	}
	return publicSetting(setting, value), nil
}

var smsPurposes = [...]string{"login", "register", "bind", "password_reset"}

func managedTemplates(provider, templateID string) []Template {
	name := "code"
	if provider == Tencent {
		name = "0"
	}
	result := make([]Template, 0, len(smsPurposes))
	for _, purpose := range smsPurposes {
		result = append(result, Template{Purpose: purpose, TemplateID: templateID, Parameters: []Parameter{{Name: name, Value: "code"}}})
	}
	return result
}

func (s *Service) configureManagedChannel(row *model.SMSChannel, req SettingRequest, provider string) error {
	id, key, sign, templateID, appID, name := req.Aliyun.AccessKeyID, req.Aliyun.AccessKeySecret, req.Aliyun.SignName, req.Aliyun.TemplateCode, "", "阿里云短信（系统配置）"
	if provider == Tencent {
		id, key, sign, templateID, appID, name = req.Tencent.SecretID, req.Tencent.SecretKey, req.Tencent.SignName, req.Tencent.TemplateID, req.Tencent.SDKAppID, "腾讯云短信（系统配置）"
	}
	raw, err := json.Marshal(credentials{ID: id, Key: key})
	if err != nil {
		return err
	}
	row.Credentials, err = s.host.EncryptSecret(string(raw))
	if err != nil {
		return err
	}
	raw, err = json.Marshal(managedTemplates(provider, templateID))
	if err != nil {
		return err
	}
	row.Name, row.Provider, row.SignName, row.AppID, row.TemplatesJSON = name, provider, sign, appID, string(raw)
	// Per-phone risk is enforced by auth; native channel quota is an independent cap.
	row.Priority, row.DailyLimit = 0, 100000
	return nil
}

func (s *Service) isManagedChannel(id string) (bool, error) {
	setting, err := s.repo.SystemSettingOptional(SettingKey)
	if err != nil || setting == nil {
		return false, err
	}
	var value settingValue
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return false, kernel.NewAppError(503, "短信配置格式无效")
	}
	for _, managedID := range value.ManagedChannelIDs {
		if id != "" && id == managedID {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) TestSetting(actor *model.User, ctx context.Context, req TestSettingRequest, code string) (*model.SMSRecord, error) {
	if err := s.host.RequireAdmin(actor); err != nil {
		return nil, err
	}
	phone, err := NormalizePhone(req.Phone)
	if err != nil {
		return nil, err
	}
	_, current, err := s.readSetting()
	if err != nil {
		return nil, err
	}
	trial := normalizeSetting(SettingRequest{Enabled: true, Provider: req.Provider, Aliyun: req.Aliyun, Tencent: req.Tencent, Risk: current.Risk})
	// A test may include only one provider; ignore the absent provider's fields.
	previous := current.SettingRequest
	if trial.Provider == Aliyun {
		previous.Tencent = TencentSetting{}
	} else {
		previous.Aliyun = AliyunSetting{}
	}
	if err := mergeSettingSecrets(&trial, previous); err != nil {
		return nil, err
	}
	if err := validateSetting(trial); err != nil {
		return nil, err
	}
	row := &model.SMSChannel{ID: "sms-settings-test-" + trial.Provider, Enabled: true}
	if err := s.configureManagedChannel(row, trial, trial.Provider); err != nil {
		return nil, err
	}
	row.Name = strings.TrimSuffix(row.Name, "（系统配置）") + "（测试草稿）"
	items := managedTemplates(trial.Provider, trial.Aliyun.TemplateCode)
	if trial.Provider == Tencent {
		items = managedTemplates(trial.Provider, trial.Tencent.TemplateID)
	}
	return s.deliver(ctx, row, &items[0], phone, code, true)
}
