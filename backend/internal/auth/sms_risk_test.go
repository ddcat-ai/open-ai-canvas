package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

type verificationSMSStub struct {
	repo     *repository.Repository
	code     string
	calls    int
	sendErr  error
	lastSend string
}

func (stub *verificationSMSStub) Available(string) (bool, error) {
	policy, err := sms.ReadPolicy(stub.repo)
	return policy.Enabled, err
}
func (stub *verificationSMSStub) SendCode(_ context.Context, purpose, _ string, code string) error {
	stub.code, stub.lastSend = code, purpose
	stub.calls++
	return stub.sendErr
}

func saveVerificationSmsRisk(t *testing.T, db *gorm.DB, enabled bool, risk sms.RiskSetting) {
	t.Helper()
	raw, _ := json.Marshal(sms.SettingRequest{Enabled: enabled, Provider: sms.Aliyun, Risk: risk})
	if err := db.Save(&model.SystemSetting{Key: sms.SettingKey, ValueJSON: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
}

func newSmsVerificationTestService(t *testing.T) (*Service, *gorm.DB, *model.User, *verificationSMSStub) {
	t.Helper()
	svc, db, user, _ := newProfileTestService(t)
	stub := &verificationSMSStub{repo: svc.repo}
	svc.SetSMSDelivery(stub)
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return svc, db, user, stub
}

func phoneBindRequest() VerificationRequest {
	return VerificationRequest{SessionCookie: "session-one.token", Purpose: "bind", Method: "sms", Phone: "13800138000", Password: "old-password"}
}

func TestSmsVerificationSwitchPreventsSendAndTicketWrites(t *testing.T) {
	svc, db, user, stub := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, false, sms.DefaultRisk())
	if _, err := svc.StartVerification(context.Background(), user, phoneBindRequest()); err == nil || stub.calls != 0 {
		t.Fatalf("disabled SMS allowed: err=%v calls=%d", err, stub.calls)
	}
	for _, entity := range []any{&model.AuthVerification{}, &model.NotificationQuota{}} {
		var count int64
		if err := db.Model(entity).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("disabled SMS wrote %T: count=%d err=%v", entity, count, err)
		}
	}
}

func TestSmsRecoveryUsesConfiguredRiskAtConsumption(t *testing.T) {
	svc, db, user, stub := newSmsVerificationTestService(t)
	risk := sms.RiskSetting{MaxVerifyAttempts: 6, SendIntervalSeconds: 120, DailySendLimit: 10}
	saveVerificationSmsRisk(t, db, true, risk)
	phone := normalizedPhone(t, phoneBindRequest().Phone)
	if err := db.Model(user).Updates(map[string]any{"phone": phone, "phone_verified_at": time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateVerificationPolicy(user, VerificationPolicy{SMSPasswordReset: true}); err != nil {
		t.Fatal(err)
	}
	ticket, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: passwordResetPurpose, Method: "sms", Phone: phone})
	if err != nil || ticket.RetryAfter != risk.SendIntervalSeconds || stub.lastSend != passwordResetPurpose {
		t.Fatalf("recovery send: ticket=%+v err=%v", ticket, err)
	}
	req := PasswordResetRequest{Ticket: ticket.Ticket, Phone: phone, SMSCode: "wrong", Password: "new-password"}
	for i := 1; i < risk.MaxVerifyAttempts; i++ {
		if err := svc.ResetPassword(req); err == nil {
			t.Fatal("accepted wrong code")
		}
	}
	req.SMSCode = stub.code
	if err := svc.ResetPassword(req); err != nil {
		t.Fatalf("last allowed attempt rejected: %v", err)
	}
}

func TestSmsVerificationCooldownAndDailyLimitUseSavedRisk(t *testing.T) {
	svc, db, user, stub := newSmsVerificationTestService(t)
	risk := sms.RiskSetting{MaxVerifyAttempts: 3, SendIntervalSeconds: 300, DailySendLimit: 2}
	saveVerificationSmsRisk(t, db, true, risk)
	started := time.Now()
	ticket, err := svc.StartVerification(context.Background(), user, phoneBindRequest())
	if err != nil || ticket.RetryAfter != risk.SendIntervalSeconds || stub.calls != 1 {
		t.Fatalf("first SMS: ticket=%+v err=%v calls=%d", ticket, err, stub.calls)
	}
	var quota model.NotificationQuota
	if err := db.Where("key LIKE ?", "auth-sms-cooldown:%").First(&quota).Error; err != nil {
		t.Fatal(err)
	}
	if quota.NextAt.Sub(started) < 299*time.Second || quota.NextAt.Sub(started) > 301*time.Second {
		t.Fatalf("configured cooldown ignored: %+v", quota)
	}
	if _, err := svc.StartVerification(context.Background(), user, phoneBindRequest()); !isVerificationRateLimited(err) || stub.calls != 1 {
		t.Fatalf("cooldown ignored: err=%v calls=%d", err, stub.calls)
	}
	if err := db.Model(&model.NotificationQuota{}).Where("key = ?", quota.Key).Update("next_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartVerification(context.Background(), user, phoneBindRequest()); err != nil || stub.calls != 2 {
		t.Fatalf("second SMS: err=%v calls=%d", err, stub.calls)
	}
	if err := db.Model(&model.NotificationQuota{}).Where("key = ?", quota.Key).Update("next_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartVerification(context.Background(), user, phoneBindRequest()); !isVerificationRateLimited(err) || stub.calls != 2 {
		t.Fatalf("daily limit ignored: err=%v calls=%d", err, stub.calls)
	}
}

func isVerificationRateLimited(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Status == 429
}

func TestSmsVerificationHourlyLimitRetainsNativeProtection(t *testing.T) {
	svc, db, user, stub := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, true, sms.RiskSetting{MaxVerifyAttempts: 10, SendIntervalSeconds: 30, DailySendLimit: 100})
	for i := 0; i < 6; i++ {
		ticket, err := svc.StartVerification(context.Background(), user, phoneBindRequest())
		if i < 5 {
			if err != nil || ticket == nil || ticket.RetryAfter != 30 {
				t.Fatalf("send %d: %+v %v", i+1, ticket, err)
			}
		} else if !isVerificationRateLimited(err) || stub.calls != 5 {
			t.Fatalf("hourly guard lost: calls=%d err=%v", stub.calls, err)
		}
		if err := db.Model(&model.NotificationQuota{}).Where("key LIKE ?", "auth-sms-cooldown:%").Update("next_at", time.Now().Add(-time.Second)).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestSmsVerificationRiskDoesNotChangeEmailLimits(t *testing.T) {
	svc, db, user, _ := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, true, sms.RiskSetting{MaxVerifyAttempts: 10, SendIntervalSeconds: 300, DailySendLimit: 1})
	svc.SetMailSender(func(EmailSettingValue, string, string, string) error { return nil })
	ticket, err := svc.StartVerification(context.Background(), user, VerificationRequest{Purpose: "bind", Method: "email", Email: "new@example.com", Password: "old-password"})
	if err != nil || ticket.RetryAfter != 60 {
		t.Fatalf("email inherited SMS cooldown: %+v %v", ticket, err)
	}
	var quota model.NotificationQuota
	if err := db.Where("key LIKE ?", "auth-day:%").First(&quota).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.NotificationQuota{}).Where("key = ?", quota.Key).Update("next_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartVerification(context.Background(), user, VerificationRequest{Purpose: "bind", Method: "email", Email: "new@example.com", Password: "old-password"}); err != nil {
		t.Fatalf("email inherited SMS daily limit: %v", err)
	}
}

func TestSmsVerificationDualDeliveryUsesLongestCooldown(t *testing.T) {
	for _, interval := range []int{30, 90} {
		t.Run(fmt.Sprintf("interval-%d", interval), func(t *testing.T) {
			svc, db, _, stub := newSmsVerificationTestService(t)
			saveVerificationSmsRisk(t, db, true, sms.RiskSetting{MaxVerifyAttempts: 5, SendIntervalSeconds: interval, DailySendLimit: 20})
			for _, setting := range []*model.SystemSetting{
				{Key: registrationSettingKey, ValueJSON: `{"enabled":true}`},
				{Key: authPolicyKey, ValueJSON: `{"smsAndEmailRegistration":true}`},
			} {
				if err := db.Save(setting).Error; err != nil {
					t.Fatal(err)
				}
			}
			emails := 0
			svc.SetMailSender(func(EmailSettingValue, string, string, string) error {
				emails++
				return nil
			})
			req := VerificationRequest{Purpose: "register", Method: "sms_email", Phone: "13800138000", Email: "dual@example.com"}
			ticket, err := svc.StartVerification(context.Background(), nil, req)
			if err != nil || ticket == nil || ticket.RetryAfter != max(interval, 60) || emails != 1 || stub.calls != 1 {
				t.Fatalf("dual delivery cooldown: ticket=%+v err=%v emails=%d sms=%d", ticket, err, emails, stub.calls)
			}
			if _, err := svc.StartVerification(context.Background(), nil, req); !isVerificationRateLimited(err) || !strings.Contains(err.Error(), fmt.Sprintf("%d 秒", max(interval, 60))) {
				t.Fatalf("dual delivery error advertises wrong cooldown: %v", err)
			}
		})
	}
}

func TestSmsVerificationAttemptLimitCanConsumeLastAllowedAttempt(t *testing.T) {
	for _, limit := range []int{1, 3, 6, 10} {
		t.Run(fmt.Sprintf("attempts-%d", limit), func(t *testing.T) {
			svc, db, user, stub := newSmsVerificationTestService(t)
			saveVerificationSmsRisk(t, db, true, sms.RiskSetting{MaxVerifyAttempts: limit, SendIntervalSeconds: 60, DailySendLimit: 20})
			ticket, err := svc.StartVerification(context.Background(), user, phoneBindRequest())
			if err != nil {
				t.Fatal(err)
			}
			wrong := "000000"
			if stub.code == wrong {
				wrong = "111111"
			}
			for i := 0; i < limit-1; i++ {
				if _, err := svc.BindVerification(user, VerificationConfirm{SessionCookie: "session-one.token", Ticket: ticket.Ticket, SMSCode: wrong}); err == nil {
					t.Fatal("wrong code accepted")
				}
			}
			result, err := svc.BindVerification(user, VerificationConfirm{SessionCookie: "session-one.token", Ticket: ticket.Ticket, SMSCode: stub.code})
			if err != nil || result == nil || result.User.Phone != "+8613800138000" {
				t.Fatalf("last allowed attempt could not consume ticket: result=%+v err=%v", result, err)
			}
			id, _, _ := strings.Cut(ticket.Ticket, ".")
			record, err := svc.repo.AuthVerification(id)
			if err != nil || record.Attempts != limit || record.UsedAt == nil {
				t.Fatalf("ticket not consumed: %+v %v", record, err)
			}
			if _, err := svc.BindVerification(user, VerificationConfirm{SessionCookie: "session-one.token", Ticket: ticket.Ticket, SMSCode: stub.code}); err == nil {
				t.Fatal("used ticket replay accepted")
			}
		})
	}
}

func TestSmsVerificationAttemptLimitRejectsCorrectCodeAfterExhaustion(t *testing.T) {
	svc, db, user, stub := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, true, sms.RiskSetting{MaxVerifyAttempts: 2, SendIntervalSeconds: 60, DailySendLimit: 20})
	ticket, err := svc.StartVerification(context.Background(), user, phoneBindRequest())
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if stub.code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.BindVerification(user, VerificationConfirm{SessionCookie: "session-one.token", Ticket: ticket.Ticket, SMSCode: wrong}); err == nil {
			t.Fatal("wrong code accepted")
		}
	}
	if _, err := svc.BindVerification(user, VerificationConfirm{SessionCookie: "session-one.token", Ticket: ticket.Ticket, SMSCode: stub.code}); err == nil {
		t.Fatal("correct code accepted after exhaustion")
	}
}

func TestSmsVerificationFailedSendDoesNotMakeTicketUsable(t *testing.T) {
	svc, db, user, stub := newSmsVerificationTestService(t)
	stub.sendErr = errors.New("mock rejection")
	saveVerificationSmsRisk(t, db, true, sms.DefaultRisk())
	if _, err := svc.StartVerification(context.Background(), user, phoneBindRequest()); err == nil {
		t.Fatal("sender failure treated as success")
	}
	var record model.AuthVerification
	if err := db.First(&record).Error; err != nil || record.Ready || record.PhoneHash == "" || strings.Contains(record.PhoneHash, stub.code) {
		t.Fatalf("failed send made usable ticket: %+v %v", record, err)
	}
	if err := svc.repo.AttemptAuthVerification(record.ID, time.Now(), 10); !errors.Is(err, repository.ErrVerificationInvalid) {
		t.Fatalf("failed delivery ticket can be attempted: %v", err)
	}
}
