package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestAgreementsDefaultEmptyAndNotConfigured(t *testing.T) {
	svc, _, _, admin := newAppearanceTestService(t)

	setting, err := svc.AdminAgreements(admin)
	if err != nil {
		t.Fatal(err)
	}
	if setting.Configured || setting.User.Content != "" || setting.Privacy.Content != "" || setting.Credits.Content != "" {
		t.Fatalf("AdminAgreements() default = %#v", setting)
	}
	docs, err := svc.PublicAgreements()
	if err != nil {
		t.Fatal(err)
	}
	if docs.User.Content != "" || docs.Privacy.Content != "" || docs.Credits.Content != "" {
		t.Fatalf("PublicAgreements() default = %#v", docs)
	}
}

func TestAgreementsReadLegacyFlatFields(t *testing.T) {
	svc, db, _, _ := newAppearanceTestService(t)
	if err := db.Create(&model.SystemSetting{
		Key:       agreementsSettingKey,
		ValueJSON: `{"privacyPolicy":"Fixture policy","termsOfService":"Fixture terms"}`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	docs, err := svc.PublicAgreements()
	if err != nil {
		t.Fatal(err)
	}
	if docs.User.Content != "Fixture terms" || docs.Privacy.Content != "Fixture policy" {
		t.Fatalf("legacy agreements = %#v", docs)
	}
}

func TestAgreementsReadLegacyRegistrationContent(t *testing.T) {
	svc, db, _, _ := newAppearanceTestService(t)
	if err := db.Create(&model.SystemSetting{
		Key:       registrationSettingKey,
		ValueJSON: `{"enabled":true,"agreementTitle":"旧服务协议","agreementContent":"Legacy terms"}`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	docs, err := svc.PublicAgreements()
	if err != nil {
		t.Fatal(err)
	}
	if docs.User.Content != "Legacy terms" || docs.Privacy.Content != "" || docs.Credits.Content != "" {
		t.Fatalf("legacy registration agreement = %#v", docs)
	}
}

func sameAgreementTime(a *time.Time, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func TestAgreementsUpdateRequiresAdmin(t *testing.T) {
	svc, _, _, _ := newAppearanceTestService(t)
	user := &model.User{ID: "member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if _, err := svc.AdminAgreements(user); err == nil {
		t.Fatal("AdminAgreements(non-admin) should fail")
	}
	if _, err := svc.UpdateAgreements(user, AgreementsUpdateRequest{User: "# 协议"}); err == nil {
		t.Fatal("UpdateAgreements(non-admin) should fail")
	}
}

func TestAgreementsUpdatePublishesAndKeepsUnchangedStamp(t *testing.T) {
	svc, _, _, admin := newAppearanceTestService(t)

	first, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{
		User:    "# 用户协议\r\n\r\n第一条 内容\r\n",
		Privacy: "## 隐私协议",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Configured {
		t.Fatalf("UpdateAgreements() configured = %#v", first)
	}
	// \r\n 统一为 \n，首尾空行去除。
	if first.User.Content != "# 用户协议\n\n第一条 内容" {
		t.Fatalf("User.Content normalized = %q", first.User.Content)
	}
	if first.User.UpdatedAt == nil || first.User.UpdatedBy != admin.ID {
		t.Fatalf("User stamp = %#v", first.User)
	}
	if first.Privacy.UpdatedAt == nil || first.Credits.UpdatedAt != nil {
		t.Fatalf("Privacy/Credits stamp = %#v / %#v", first.Privacy, first.Credits)
	}

	// 只改积分协议：隐私协议的署名保持原样，公开视图不回传 UpdatedBy。
	second, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{
		User:    first.User.Content,
		Privacy: first.Privacy.Content,
		Credits: "# 积分协议",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sameAgreementTime(second.User.UpdatedAt, first.User.UpdatedAt) || !sameAgreementTime(second.Privacy.UpdatedAt, first.Privacy.UpdatedAt) {
		t.Fatalf("unchanged docs should keep stamp: %#v vs %#v / %#v vs %#v", second.User, first.User, second.Privacy, first.Privacy)
	}
	if second.Credits.UpdatedAt == nil {
		t.Fatalf("changed credits doc should restamp = %#v", second.Credits)
	}

	docs, err := svc.PublicAgreements()
	if err != nil {
		t.Fatal(err)
	}
	if docs.User.Content != first.User.Content || docs.Credits.Content != "# 积分协议" {
		t.Fatalf("PublicAgreements() content = %#v", docs)
	}
	// 公开视图没有 UpdatedBy 字段：JSON 序列化不应出现管理员账号 ID。
	encoded, err := json.Marshal(docs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "UpdatedBy") || strings.Contains(string(encoded), "updatedBy") {
		t.Fatalf("PublicAgreements() json must not leak UpdatedBy = %s", encoded)
	}
}

func TestAgreementsUpdateRejectsOversizeContent(t *testing.T) {
	svc, _, _, admin := newAppearanceTestService(t)
	tooLong := strings.Repeat("长", agreementContentMaxRunes+1)
	if _, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{User: tooLong}); err == nil {
		t.Fatal("oversize user agreement should fail")
	}
	if _, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{Credits: tooLong}); err == nil {
		t.Fatal("oversize credits agreement should fail")
	}
}

func TestAgreementsClearAllDeletesSetting(t *testing.T) {
	svc, db, _, admin := newAppearanceTestService(t)

	if err := db.Create(&model.SystemSetting{
		Key:       registrationSettingKey,
		ValueJSON: `{"enabled":true,"agreementTitle":"旧服务协议","agreementContent":"Legacy terms"}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{User: "# 用户协议"}); err != nil {
		t.Fatal(err)
	}
	cleared, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Configured || cleared.User.Content != "" {
		t.Fatalf("cleared setting = %#v", cleared)
	}
	docs, err := svc.PublicAgreements()
	if err != nil {
		t.Fatal(err)
	}
	if docs.User.Content != "" || docs.Privacy.Content != "" || docs.Credits.Content != "" {
		t.Fatalf("cleared public docs = %#v", docs)
	}
	// 全空更新不应重新创建配置行；从未配置时清空也应保持无行。
	if _, err := svc.UpdateAgreements(admin, AgreementsUpdateRequest{}); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", agreementsSettingKey).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("agreements setting rows = %d, want 0", count)
	}
	var legacy model.SystemSetting
	if err := db.Where("key = ?", registrationSettingKey).First(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(legacy.ValueJSON, "agreementContent") || strings.Contains(legacy.ValueJSON, "agreementTitle") {
		t.Fatalf("legacy registration agreement was not cleared: %s", legacy.ValueJSON)
	}
}
