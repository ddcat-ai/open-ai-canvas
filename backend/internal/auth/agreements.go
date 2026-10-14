package auth

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/kernel"

	"gorm.io/gorm"
)

// The consent check stays in the auth domain so all login methods enforce it.
func (s *Service) agreementConsentRequired() (bool, error) {
	setting, err := s.repo.SystemSetting("agreements")
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var value struct {
		User struct {
			Content string `json:"content"`
		} `json:"user"`
		Privacy struct {
			Content string `json:"content"`
		} `json:"privacy"`
	}
	if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
		return false, errors.New("站点协议配置格式无效")
	}
	return strings.TrimSpace(value.User.Content) != "" && strings.TrimSpace(value.Privacy.Content) != "", nil
}

func (s *Service) requireAgreementConsent(accepted bool) error {
	required, err := s.agreementConsentRequired()
	if err != nil {
		return err
	}
	if required && !accepted {
		return kernel.BadAuthRequest("请先阅读并勾选同意《用户协议》与《隐私协议》")
	}
	return nil
}
