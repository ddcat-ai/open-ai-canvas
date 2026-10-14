package sms

import (
	"encoding/json"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// LegacySettingMigrationNeeded reads metadata only; it does not decrypt or save credentials.
func (s *Service) LegacySettingMigrationNeeded() (bool, error) {
	setting, err := s.repo.SystemSettingOptional(SettingKey)
	if err != nil || setting == nil {
		return false, err
	}
	var value settingValue
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return false, kernel.NewAppError(503, "短信配置格式无效")
	}
	return len(value.ManagedChannelIDs) == 0 &&
		(value.Enabled || providerComplete(value.SettingRequest, Aliyun) || providerComplete(value.SettingRequest, Tencent)), nil
}

// MigrateLegacySetting creates managed channels through the normal validated,
// transactional settings path. It never calls a delivery provider.
func (s *Service) MigrateLegacySetting(actor *model.User, audits ...*model.AdminAuditEvent) (bool, error) {
	needed, err := s.LegacySettingMigrationNeeded()
	if err != nil || !needed {
		return false, err
	}
	if err := s.host.RequireAdmin(actor); err != nil {
		return false, err
	}
	_, value, err := s.readSetting()
	if err != nil {
		return false, err
	}
	// A disabled configuration with no complete credentials has no channel to migrate.
	if !value.Enabled && !providerComplete(value.SettingRequest, Aliyun) && !providerComplete(value.SettingRequest, Tencent) {
		return false, nil
	}
	if _, err := s.UpdateSetting(actor, value.SettingRequest, audits...); err != nil {
		return false, err
	}
	return true, nil
}
