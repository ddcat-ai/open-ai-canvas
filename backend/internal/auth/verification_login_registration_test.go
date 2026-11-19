package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/sms"
)

func normalizedPhone(t *testing.T, raw string) string {
	t.Helper()
	value, err := sms.NormalizePhone(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func enableLoginSms(t *testing.T, db *gorm.DB) {
	t.Helper()
	saveVerificationSmsRisk(t, db, true, sms.DefaultRisk())
	raw, _ := json.Marshal(VerificationPolicy{SMSLogin: true})
	if err := db.Save(&model.SystemSetting{Key: authPolicyKey, ValueJSON: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestStartLoginVerificationUnknownContactRedirectsToRegistration(t *testing.T) {
	t.Setenv("CANVAS_REGISTRATION_ENABLED", "1")
	svc, db, _, stub := newSmsVerificationTestService(t)
	enableLoginSms(t, db)
	_, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: "13900139000"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 404 || appErr.Reason != kernel.ReasonAccountNotRegistered {
		t.Fatalf("unknown login contact error = %v", err)
	}
	if appErr.Details["accountKind"] != "phone" {
		t.Fatalf("accountKind = %v", appErr.Details["accountKind"])
	}
	if stub.calls != 0 {
		t.Fatalf("code sent to unknown contact: %d", stub.calls)
	}
	var count int64
	if err := db.Model(&model.AuthVerification{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unknown contact wrote verification rows: count=%d err=%v", count, err)
	}
}

func TestStartLoginVerificationRejectsDisabledAndUnverifiedAccounts(t *testing.T) {
	t.Setenv("CANVAS_REGISTRATION_ENABLED", "1")
	for _, tc := range []struct {
		name     string
		status   model.UserStatus
		verified bool
		want     string
	}{
		{name: "disabled", status: model.UserStatusDisabled, verified: true, want: "停用"},
		{name: "unverified", status: model.UserStatusActive, verified: false, want: "尚未验证"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db, _, stub := newSmsVerificationTestService(t)
			enableLoginSms(t, db)
			phone := "13700137000"
			user := &model.User{ID: "phone-user-" + tc.name, Username: "phone-user-" + tc.name, Phone: normalizedPhone(t, phone), Status: tc.status}
			if tc.verified {
				now := time.Now()
				user.PhoneVerifiedAt = &now
			}
			if err := db.Create(user).Error; err != nil {
				t.Fatal(err)
			}
			_, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: phone})
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != 403 || !strings.Contains(appErr.Message, tc.want) {
				t.Fatalf("error = %v", err)
			}
			if stub.calls != 0 {
				t.Fatalf("code sent to unusable account: %d", stub.calls)
			}
		})
	}
}

func TestStartLoginVerificationSendsToActiveVerifiedAccount(t *testing.T) {
	t.Setenv("CANVAS_REGISTRATION_ENABLED", "1")
	svc, db, _, stub := newSmsVerificationTestService(t)
	enableLoginSms(t, db)
	phone := "13600136000"
	now := time.Now()
	if err := db.Create(&model.User{ID: "verified-user", Username: "verified-user", Phone: normalizedPhone(t, phone), PhoneVerifiedAt: &now, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	ticket, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: phone})
	if err != nil || ticket == nil || ticket.Ticket == "" {
		t.Fatalf("ticket = %v, %v", ticket, err)
	}
	if stub.calls != 1 || stub.lastSend != "login" {
		t.Fatalf("send calls=%d purpose=%q", stub.calls, stub.lastSend)
	}
}

func TestStartLoginVerificationStaysSilentWhenRegistrationClosed(t *testing.T) {
	t.Setenv("CANVAS_REGISTRATION_ENABLED", "0")
	svc, db, _, stub := newSmsVerificationTestService(t)
	enableLoginSms(t, db)
	ticket, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: "13500135000"})
	if err != nil || ticket == nil || stub.calls != 0 {
		t.Fatalf("closed registration should keep silent ticket: ticket=%v err=%v calls=%d", ticket, err, stub.calls)
	}
}
