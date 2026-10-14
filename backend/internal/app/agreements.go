package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 站点协议（用户协议 / 隐私协议 / 积分协议）。管理员以轻量 Markdown 维护，
// 登录与注册在协议发布后强制勾选，公开协议页向未登录访客展示全文。
// 全部协议存 system_settings 单键 JSON，不引入新表。

const (
	agreementsSettingKey   = "agreements"
	registrationSettingKey = "registration"
	agreementsSchemaVer    = 1
	// 协议是纯文本 Markdown；8 万字符远超正常篇幅，主要用于拦截误粘贴的
	// 二进制或日志等超长内容，避免单键 JSON 无限膨胀。
	agreementContentMaxRunes = 80_000
)

const (
	AgreementKindUser    = "user"
	AgreementKindPrivacy = "privacy"
	AgreementKindCredits = "credits"
)

type AgreementDoc struct {
	Content   string     `json:"content"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	UpdatedBy string     `json:"updatedBy,omitempty"`
}

type AgreementsSetting struct {
	SchemaVersion int          `json:"schemaVersion"`
	User          AgreementDoc `json:"user"`
	Privacy       AgreementDoc `json:"privacy"`
	Credits       AgreementDoc `json:"credits"`
}

type AdminAgreementsSetting struct {
	User       AgreementDoc `json:"user"`
	Privacy    AgreementDoc `json:"privacy"`
	Credits    AgreementDoc `json:"credits"`
	Configured bool         `json:"configured"`
	UpdatedAt  *time.Time   `json:"updatedAt,omitempty"`
	UpdatedBy  string       `json:"updatedBy,omitempty"`
}

type AgreementsUpdateRequest struct {
	User    string `json:"user"`
	Privacy string `json:"privacy"`
	Credits string `json:"credits"`
}

// 公开视图不回传 UpdatedBy：管理员账号 ID 不应暴露给未登录访客。
type PublicAgreementDoc struct {
	Content   string     `json:"content"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type PublicAgreements struct {
	User    PublicAgreementDoc `json:"user"`
	Privacy PublicAgreementDoc `json:"privacy"`
	Credits PublicAgreementDoc `json:"credits"`
}

func (s *Service) readAgreements() (*model.SystemSetting, AgreementsSetting, error) {
	setting, err := s.repo.SystemSetting(agreementsSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		setting = nil
	} else if err != nil {
		return nil, AgreementsSetting{}, err
	}
	value := AgreementsSetting{SchemaVersion: agreementsSchemaVer}
	if setting != nil && strings.TrimSpace(setting.ValueJSON) != "" {
		if err := decodeAgreementsSetting(setting.ValueJSON, &value); err != nil {
			return nil, AgreementsSetting{}, errors.New("站点协议配置格式无效")
		}
	}
	value.SchemaVersion = agreementsSchemaVer
	value.User.Content = normalizeAgreementContent(value.User.Content)
	value.Privacy.Content = normalizeAgreementContent(value.Privacy.Content)
	value.Credits.Content = normalizeAgreementContent(value.Credits.Content)
	if value.User.Content == "" {
		legacyContent, err := s.readLegacyRegistrationAgreement()
		if err != nil {
			return nil, AgreementsSetting{}, err
		}
		value.User.Content = normalizeAgreementContent(legacyContent)
	}
	return setting, value, nil
}

func (s *Service) readLegacyRegistrationAgreement() (string, error) {
	setting, err := s.repo.SystemSetting(registrationSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(setting.ValueJSON) == "" {
		return "", nil
	}
	var value struct {
		AgreementContent string `json:"agreementContent"`
	}
	if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
		return "", errors.New("用户注册配置格式无效")
	}
	return value.AgreementContent, nil
}

// decodeAgreementsSetting reads the current nested format and the flat format
// used by older deployments. The migration is intentionally read-only: the
// next administrator save rewrites the setting in the current format.
func decodeAgreementsSetting(raw string, value *AgreementsSetting) error {
	var wire struct {
		SchemaVersion  int             `json:"schemaVersion"`
		User           json.RawMessage `json:"user"`
		Privacy        json.RawMessage `json:"privacy"`
		Credits        json.RawMessage `json:"credits"`
		PrivacyPolicy  string          `json:"privacyPolicy"`
		TermsOfService string          `json:"termsOfService"`
	}
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return err
	}
	value.SchemaVersion = wire.SchemaVersion
	if err := decodeAgreementDoc(wire.User, &value.User); err != nil {
		return err
	}
	if err := decodeAgreementDoc(wire.Privacy, &value.Privacy); err != nil {
		return err
	}
	if err := decodeAgreementDoc(wire.Credits, &value.Credits); err != nil {
		return err
	}
	if strings.TrimSpace(value.User.Content) == "" {
		value.User.Content = wire.TermsOfService
	}
	if strings.TrimSpace(value.Privacy.Content) == "" {
		value.Privacy.Content = wire.PrivacyPolicy
	}
	return nil
}

func decodeAgreementDoc(raw json.RawMessage, value *AgreementDoc) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if raw[0] == '"' {
		var content string
		if err := json.Unmarshal(raw, &content); err != nil {
			return err
		}
		value.Content = content
		return nil
	}
	return json.Unmarshal(raw, value)
}

// normalizeAgreementContent 统一换行并去掉首尾空行；Markdown 语义对结尾换行不敏感。
func normalizeAgreementContent(value string) string {
	return strings.Trim(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
}

func validateAgreementContent(kind string, value string) error {
	if utf8.RuneCountInString(value) > agreementContentMaxRunes {
		return BadAuthRequest("协议内容过长：" + kind + " 最多 " + strconv.Itoa(agreementContentMaxRunes) + " 个字符")
	}
	return nil
}

func (s *Service) AdminAgreements(actor *model.User) (*AdminAgreementsSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	setting, value, err := s.readAgreements()
	if err != nil {
		return nil, err
	}
	configured := value.User.Content != "" || value.Privacy.Content != "" || value.Credits.Content != ""
	result := &AdminAgreementsSetting{
		User:       value.User,
		Privacy:    value.Privacy,
		Credits:    value.Credits,
		Configured: configured,
	}
	if setting != nil {
		result.UpdatedAt = copyAgreementTime(&setting.UpdatedAt)
		result.UpdatedBy = setting.UpdatedBy
	}
	return result, nil
}

func (s *Service) UpdateAgreements(actor *model.User, req AgreementsUpdateRequest) (*AdminAgreementsSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	next := AgreementsSetting{
		SchemaVersion: agreementsSchemaVer,
		User:          AgreementDoc{Content: normalizeAgreementContent(req.User)},
		Privacy:       AgreementDoc{Content: normalizeAgreementContent(req.Privacy)},
		Credits:       AgreementDoc{Content: normalizeAgreementContent(req.Credits)},
	}
	if err := validateAgreementContent(AgreementKindUser, next.User.Content); err != nil {
		return nil, err
	}
	if err := validateAgreementContent(AgreementKindPrivacy, next.Privacy.Content); err != nil {
		return nil, err
	}
	if err := validateAgreementContent(AgreementKindCredits, next.Credits.Content); err != nil {
		return nil, err
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	current, before, err := s.readAgreements()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	next.User = stampAgreementDoc(before.User, next.User, actor.ID, now)
	next.Privacy = stampAgreementDoc(before.Privacy, next.Privacy, actor.ID, now)
	next.Credits = stampAgreementDoc(before.Credits, next.Credits, actor.ID, now)

	if next.User.Content == "" && next.Privacy.Content == "" && next.Credits.Content == "" {
		// 三篇全部清空视为放弃协议功能：删除整键，登录注册不再强制勾选。
		if current != nil {
			if err := s.repo.DeleteSystemSetting(agreementsSettingKey); err != nil {
				return nil, err
			}
		}
		if err := s.clearLegacyRegistrationAgreement(); err != nil {
			return nil, err
		}
	} else {
		encoded, err := json.Marshal(next)
		if err != nil {
			return nil, err
		}
		setting := model.SystemSetting{Key: agreementsSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
		if current != nil {
			setting.CreatedAt = current.CreatedAt
		}
		if err := s.repo.SaveSystemSetting(&setting); err != nil {
			return nil, err
		}
	}
	if err := s.appendAdminAudit(actor, "agreements.update", "system_setting", agreementsSettingKey, "更新站点协议", map[string]any{
		"before": map[string]int{"user": utf8.RuneCountInString(before.User.Content), "privacy": utf8.RuneCountInString(before.Privacy.Content), "credits": utf8.RuneCountInString(before.Credits.Content)},
		"after":  map[string]int{"user": utf8.RuneCountInString(next.User.Content), "privacy": utf8.RuneCountInString(next.Privacy.Content), "credits": utf8.RuneCountInString(next.Credits.Content)},
	}); err != nil {
		return nil, err
	}
	return s.AdminAgreements(actor)
}

func (s *Service) clearLegacyRegistrationAgreement() error {
	setting, err := s.repo.SystemSetting(registrationSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(setting.ValueJSON) == "" {
		return nil
	}
	var value struct {
		AgreementTitle   string `json:"agreementTitle,omitempty"`
		AgreementContent string `json:"agreementContent,omitempty"`
	}
	if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
		return errors.New("用户注册配置格式无效")
	}
	if value.AgreementTitle == "" && value.AgreementContent == "" {
		return nil
	}
	// Keep registration enabled/disabled and any future fields intact while
	// removing only the legacy agreement that the new editor explicitly cleared.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(setting.ValueJSON), &raw); err != nil {
		return errors.New("用户注册配置格式无效")
	}
	delete(raw, "agreementTitle")
	delete(raw, "agreementContent")
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	setting.ValueJSON = string(encoded)
	return s.repo.SaveSystemSetting(setting)
}

// stampAgreementDoc 只在内容变化时刷新署名，未改动的协议保留原更新时间。
func stampAgreementDoc(before AgreementDoc, next AgreementDoc, actorID string, now time.Time) AgreementDoc {
	if next.Content == before.Content {
		next.UpdatedAt = before.UpdatedAt
		next.UpdatedBy = before.UpdatedBy
		return next
	}
	if next.Content == "" {
		return AgreementDoc{}
	}
	return AgreementDoc{Content: next.Content, UpdatedAt: &now, UpdatedBy: actorID}
}

func (s *Service) PublicAgreements() (*PublicAgreements, error) {
	_, value, err := s.readAgreements()
	if err != nil {
		return nil, err
	}
	return &PublicAgreements{
		User:    PublicAgreementDoc{Content: value.User.Content, UpdatedAt: copyAgreementTime(value.User.UpdatedAt)},
		Privacy: PublicAgreementDoc{Content: value.Privacy.Content, UpdatedAt: copyAgreementTime(value.Privacy.UpdatedAt)},
		Credits: PublicAgreementDoc{Content: value.Credits.Content, UpdatedAt: copyAgreementTime(value.Credits.UpdatedAt)},
	}, nil
}

func copyAgreementTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
