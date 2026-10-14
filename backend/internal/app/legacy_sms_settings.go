package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

type LegacySMSMigrationReport struct {
	Needed                  bool `json:"needed"`
	Migrated                bool `json:"migrated"`
	LegacyPolicyInitialized bool `json:"legacyPolicyInitialized"`
}

// MigrateLegacySMSSetting is an explicit maintenance operation. It preserves the
// original administrator identity and requires the original encryption key.
func (s *Service) MigrateLegacySMSSetting(restoreLegacyPolicy bool) (LegacySMSMigrationReport, error) {
	var report LegacySMSMigrationReport
	err := s.repo.WithSMSConfigurationLock(func(repo *repository.Repository) error {
		host := smsSettingsHost{authHost: authHost{svc: s}, repo: repo}
		domain := s.smsDomain().WithRepository(repo, host)
		needed, err := domain.LegacySettingMigrationNeeded()
		report.Needed = needed
		if err != nil {
			return err
		}
		policy, err := repo.SystemSettingOptional("auth_verification_policy")
		if err != nil {
			return err
		}
		initializePolicy := restoreLegacyPolicy && policy == nil
		if !needed && !initializePolicy {
			return nil
		}
		setting, err := repo.SystemSettingOptional(sms.SettingKey)
		if err != nil {
			return err
		}
		if setting == nil {
			if needed {
				return errors.New("旧短信配置在转换前已变化，请重新检查")
			}
			return nil
		}
		if !needed {
			var metadata struct {
				ManagedChannelIDs map[string]string `json:"managedChannelIds"`
			}
			if json.Unmarshal([]byte(setting.ValueJSON), &metadata) != nil {
				return errors.New("短信配置格式无效")
			}
			if len(metadata.ManagedChannelIDs) == 0 {
				return nil
			}
		}
		key, err := os.ReadFile(filepath.Join(s.dataDir, ".settings-key"))
		if err != nil || len(key) != 32 {
			return errors.New("旧短信配置转换需要原数据目录中的 .settings-key；拒绝生成替代密钥")
		}
		actor, err := repo.User(setting.UpdatedBy)
		if err != nil || s.RequireAdmin(actor) != nil {
			return errors.New("旧短信配置的管理员已不可用，请由当前管理员在后台重新保存短信配置")
		}
		event, err := newAdminAuditEvent(actor, "sms.settings.migrate", "setting", sms.SettingKey, "迁移旧短信配置为托管渠道", nil)
		if err != nil {
			return err
		}
		var initialPolicy *model.SystemSetting
		if initializePolicy {
			view, err := domain.AdminSetting(actor)
			if err != nil {
				return err
			}
			email, err := repo.SystemSettingOptional("email")
			if err != nil {
				return err
			}
			emailEnabled := false
			if email != nil {
				var metadata struct {
					Enabled bool `json:"enabled"`
				}
				if json.Unmarshal([]byte(email.ValueJSON), &metadata) != nil {
					return errors.New("旧邮件配置格式无效，请在后台核对注册方式")
				}
				emailEnabled = metadata.Enabled
			}
			encoded, err := json.Marshal(auth.VerificationPolicy{
				SMSRegistration: view.Enabled,
				// The old fork always required verified contact registration.
				// Keep that gate even when both delivery services are disabled.
				EmailRegistration: emailEnabled || !view.Enabled,
			})
			if err != nil {
				return err
			}
			initialPolicy = &model.SystemSetting{Key: "auth_verification_policy", ValueJSON: string(encoded), UpdatedBy: actor.ID}
		}
		if needed {
			report.Migrated, err = domain.MigrateLegacySetting(actor, event)
			if err != nil {
				return err
			}
		}
		if initialPolicy != nil {
			policyEvent, err := newAdminAuditEvent(actor, "auth.policy.migrate", "setting", initialPolicy.Key, "保留旧短信和邮箱注册方式", nil)
			if err != nil {
				return err
			}
			report.LegacyPolicyInitialized, err = repo.CreateSystemSettingIfMissing(initialPolicy, policyEvent)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return report, err
}
