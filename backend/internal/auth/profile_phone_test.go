package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/sms"
)

func TestProfilePhoneSwitchRevokesSessionsAndMovesSMSLogin(t *testing.T) {
	s, db, user, sender := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, true, sms.DefaultRisk())
	if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: `{"smsLogin":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	oldPhone := "+86139" + strings.Repeat("1", 8)
	if err := db.Model(user).Updates(map[string]any{"phone": oldPhone, "phone_verified_at": time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	login := VerificationRequest{Purpose: "login", Method: "sms", Phone: oldPhone}
	oldTicket, err := s.StartVerification(context.Background(), nil, login)
	if err != nil {
		t.Fatal(err)
	}
	oldCode := sender.code
	bind := phoneBindRequest()
	bind.Password = "wrong"
	if _, err := s.StartVerification(context.Background(), user, bind); err == nil || sender.calls != 1 {
		t.Fatal("incorrect password allowed a new SMS")
	}
	bind.Password = "old-password"
	ticket, err := s.StartVerification(context.Background(), user, bind)
	if err != nil {
		t.Fatal(err)
	}
	confirm := VerificationConfirm{Ticket: ticket.Ticket, SMSCode: sender.code, SessionCookie: "session-two.token"}
	if _, err := s.BindVerification(user, confirm); err == nil {
		t.Fatal("different session accepted")
	}
	confirm.SessionCookie = bind.SessionCookie
	result, err := s.BindVerification(user, confirm)
	if err != nil {
		t.Fatal(err)
	}
	phone, err := sms.NormalizePhone(bind.Phone)
	if err != nil || result.User.Phone != phone || result.User.PhoneVerifiedAt == nil || !result.SessionInvalidated {
		t.Fatalf("invalid bind result: %+v, %v", result, err)
	}
	var sessions int64
	if err := db.Model(&model.AuthSession{}).Where("user_id = ?", user.ID).Count(&sessions).Error; err != nil || sessions != 0 {
		t.Fatalf("sessions remaining: %d, %v", sessions, err)
	}
	if _, err := s.LoginVerification(VerificationConfirm{Ticket: oldTicket.Ticket, SMSCode: oldCode}); err == nil {
		t.Fatal("old phone login ticket accepted")
	}
	// The shared SMS cooldown also applies to a login code requested after binding.
	if err := db.Model(&model.NotificationQuota{}).Where("key LIKE ?", "auth-sms-cooldown:%").Update("next_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	login.Phone = phone
	fresh, err := s.StartVerification(context.Background(), nil, login)
	if err != nil {
		t.Fatal(err)
	}
	logged, err := s.LoginVerification(VerificationConfirm{Ticket: fresh.Ticket, SMSCode: sender.code})
	if err != nil || logged.User.ID != user.ID {
		t.Fatalf("new phone login failed: %v", err)
	}
}

func TestProfilePhoneRequiresFreshCredentialsAndUniqueNumber(t *testing.T) {
	s, db, user, sender := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, true, sms.DefaultRisk())
	bind := phoneBindRequest()
	ticket, err := s.StartVerification(context.Background(), user, bind)
	if err != nil {
		t.Fatal(err)
	}
	confirm := VerificationConfirm{Ticket: ticket.Ticket, SMSCode: sender.code, SessionCookie: bind.SessionCookie}
	if err := db.Model(user).Update("password_hash", "updated-hash").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindVerification(user, confirm); err == nil {
		t.Fatal("stale credential ticket accepted")
	}
	hash, err := HashPassword(bind.Password)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(user).Update("password_hash", hash).Error; err != nil {
		t.Fatal(err)
	}
	bind.Phone = "139" + strings.Repeat("2", 8)
	ticket, err = s.StartVerification(context.Background(), user, bind)
	if err != nil {
		t.Fatal(err)
	}
	confirm.Ticket, confirm.SMSCode = ticket.Ticket, sender.code
	phone, err := sms.NormalizePhone(bind.Phone)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "other", Username: "other", Phone: phone, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindVerification(user, confirm); err == nil {
		t.Fatal("number claimed after send accepted")
	}
	if _, err := s.StartVerification(context.Background(), user, bind); err == nil || sender.calls != 2 {
		t.Fatal("code sent to an occupied number")
	}
	current, _, err := s.profileSession(user, bind.SessionCookie)
	if err != nil || current.Phone != "" {
		t.Fatalf("failed confirmation changed account: %v", err)
	}
}

func TestProfilePhoneRechecksOAuthReauthenticationOnConfirmation(t *testing.T) {
	s, db, user, sender := newSmsVerificationTestService(t)
	saveVerificationSmsRisk(t, db, true, sms.DefaultRisk())
	if err := db.Model(user).Update("password_hash", "").Error; err != nil {
		t.Fatal(err)
	}
	req := phoneBindRequest()
	req.Password = ""
	if _, err := s.StartVerification(context.Background(), user, req); err == nil {
		t.Fatal("missing reauthentication accepted")
	}
	session := db.Model(&model.AuthSession{}).Where("id = ?", "session-one")
	if err := session.Update("reauthenticated_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	ticket, err := s.StartVerification(context.Background(), user, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Update("reauthenticated_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	confirm := VerificationConfirm{SessionCookie: req.SessionCookie, Ticket: ticket.Ticket, SMSCode: sender.code}
	if _, err := s.BindVerification(user, confirm); err == nil {
		t.Fatal("expired reauthentication accepted")
	}
	if err := session.Update("reauthenticated_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindVerification(user, confirm); err != nil {
		t.Fatal(err)
	}
}
