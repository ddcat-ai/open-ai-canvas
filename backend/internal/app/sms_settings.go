package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

type SmsSettingRequest = sms.SettingRequest
type PublicSmsSetting = sms.PublicSetting
type SmsTestRequest = sms.TestSettingRequest

func (s *Service) AdminSmsSetting(actor *model.User) (*PublicSmsSetting, error) {
	return s.smsDomain().AdminSetting(actor)
}

func (s *Service) UpdateSmsSetting(actor *model.User, req SmsSettingRequest) (*PublicSmsSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	event, err := newAdminAuditEvent(actor, "sms.settings.update", "setting", sms.SettingKey, "更新短信配置", map[string]any{"enabled": req.Enabled, "provider": req.Provider})
	if err != nil {
		return nil, err
	}
	var result *PublicSmsSetting
	err = s.repo.WithSMSConfigurationLock(func(repo *repository.Repository) error {
		host := smsSettingsHost{authHost: authHost{svc: s}, repo: repo}
		var err error
		result, err = s.smsDomain().WithRepository(repo, host).UpdateSetting(actor, req, event)
		return err
	})
	return result, err
}

func (s *Service) TestSmsSetting(actor *model.User, ctx context.Context, req SmsTestRequest) (*model.SMSRecord, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	value, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	return s.smsDomain().TestSetting(actor, ctx, req, fmt.Sprintf("%06d", value.Int64()))
}

// A configuration save enables the selected official provider. If persistence
// fails, restore both its runtime and platform state to the prior values.
type smsSettingsHost struct {
	authHost
	repo *repository.Repository
}

func (h smsSettingsHost) ActivateSMSProvider(actor *model.User, provider string) (func() error, error) {
	if h.svc == nil {
		return nil, errors.New("短信插件运行时未初始化")
	}
	s := h.svc
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if err := s.reloadSMSPluginRuntime(); err != nil {
		return nil, err
	}
	id := sms.PluginID(provider)
	runtime, exists := runtimePluginByID(s.Plugins(), id)
	if !exists || id == "" {
		return nil, errors.New("官方短信插件不可用")
	}
	previousRuntimeEnabled := runtime.Status == "enabled"
	previousPlatform, err := h.repo.PluginPlatformState(id)
	if err != nil {
		return nil, err
	}
	if previousRuntimeEnabled && (previousPlatform == nil || previousPlatform.Available) {
		return nil, nil
	}
	rollback := func() error {
		var platformErr error
		if previousPlatform == nil {
			platformErr = h.repo.DeletePluginPlatformState(id)
		} else {
			platformErr = h.repo.SavePluginPlatformState(previousPlatform)
		}
		_, runtimeErr := s.SetPluginEnabled(id, previousRuntimeEnabled)
		return errors.Join(platformErr, runtimeErr)
	}
	if _, err := s.SetPluginEnabled(id, true); err != nil {
		return nil, err
	}
	now := time.Now()
	state := &model.PluginPlatformState{PluginID: id, Available: true, UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if previousPlatform != nil {
		state.CreatedAt = previousPlatform.CreatedAt
	}
	if err := h.repo.SavePluginPlatformState(state); err != nil {
		if rollbackErr := rollback(); rollbackErr != nil {
			return nil, errors.Join(err, rollbackErr)
		}
		return nil, err
	}
	return rollback, nil
}

func (s *Service) reloadSMSPluginRuntime() error {
	if s.pluginRuntime == nil {
		return errors.New("短信插件运行时未初始化")
	}
	s.pluginRuntime.mutationMu.Lock()
	defer s.pluginRuntime.mutationMu.Unlock()
	return s.pluginRuntime.reload()
}

func (s *Service) setSMSPluginPlatformAvailability(actor *model.User, pluginID string, available bool) (AdminPluginStateView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return AdminPluginStateView{}, err
	}
	var result AdminPluginStateView
	err := s.repo.WithSMSConfigurationLock(func(repo *repository.Repository) error {
		if err := s.reloadSMSPluginRuntime(); err != nil {
			return err
		}
		runtime, exists := runtimePluginByID(s.Plugins(), pluginID)
		if !exists {
			return errors.New("官方短信插件不可用")
		}
		previousRuntimeEnabled := runtime.Status == "enabled"
		event, err := newAdminAuditEvent(actor, "plugin.availability.update", "plugin", pluginID, "更新插件平台可用状态", map[string]any{"available": available, "kind": PluginKindSMS, "origin": PluginOriginSystem})
		if err != nil {
			return err
		}
		if _, err := s.SetPluginEnabled(pluginID, available); err != nil {
			return err
		}
		now := time.Now()
		state := &model.PluginPlatformState{PluginID: pluginID, Available: available, UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
		if err := repo.SaveSMSPluginStateAndAudit(state, event); err != nil {
			_, restoreErr := s.SetPluginEnabled(pluginID, previousRuntimeEnabled)
			return errors.Join(err, restoreErr)
		}
		blocked := "系统插件由管理员统一管理"
		if !available {
			blocked = "管理员已停用该插件"
		}
		result = AdminPluginStateView{PluginStateView: PluginStateView{PluginID: pluginID, PlatformAvailable: available, EffectiveEnabled: available, BlockedReason: blocked}}
		return nil
	})
	return result, err
}
