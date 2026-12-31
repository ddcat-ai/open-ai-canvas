package auth

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVerificationLoginSignup(t *testing.T) {
	for _, tc := range []struct {
		name, method, step string
	}{
		{"phone", "sms", ""},
		{"email", "email", ""},
		{"phone_then_email", "sms", "email"},
		{"email_then_phone", "email", "sms"},
		{"required_address", "sms", "email_address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, admin, _ := newProfileTestService(t)
			host := &signupBonusSpyHost{Host: s.host}
			s.host = host
			sms, mail := &captureResetSMS{}, &captureResetSMS{}
			s.SetSMSDelivery(sms)
			s.SetMailSender(func(_ EmailSettingValue, _, _, body string) error {
				mail.setCode(codeFromEmailBody(body))
				return nil
			})
			if tc.step == "email_address" {
				seedRegistrationSetting(t, db, `{"enabled":true,"emailRequired":true}`)
			} else {
				seedRegistrationSetting(t, db, `{"enabled":true}`)
			}
			dual := tc.step == "sms" || tc.step == "email"
			policy := VerificationPolicy{SMSLogin: true, EmailLogin: true, SMSRegistration: !dual, EmailRegistration: !dual, SMSAndEmailRegistration: dual}
			if _, err := s.UpdateVerificationPolicy(admin, policy); err != nil {
				t.Fatal(err)
			}
			const email, phone = "new@example.com", "+8613900001234"
			send := func(method, pending string) VerificationConfirm {
				t.Helper()
				req := VerificationRequest{Purpose: "login", Method: method, AutoRegister: true}
				if pending != "" {
					req.Purpose, req.RegistrationTicket = registrationExtra, pending
				}
				if method == "sms" {
					req.Phone = phone
					sms.setCode("")
				} else {
					req.Email = email
					mail.setCode("")
				}
				ticket, err := s.StartVerification(t.Context(), nil, req)
				if err != nil || ticket.LoginOnly {
					t.Fatalf("start %s: %v", method, err)
				}
				confirm := VerificationConfirm{Ticket: ticket.Ticket, RegistrationTicket: pending, AcceptedTerms: true}
				if method == "sms" {
					confirm.SMSCode = waitWP04Code(t, sms.getCode)
				} else {
					confirm.EmailCode = waitWP04Code(t, mail.getCode)
				}
				if len(confirm.SMSCode+confirm.EmailCode) != 6 {
					t.Fatalf("no %s code delivered", method)
				}
				return confirm
			}
			before, err := s.repo.UserCount()
			if err != nil {
				t.Fatal(err)
			}
			confirm := send(tc.method, "")
			wrong := confirm
			wrong.SMSCode, wrong.EmailCode = "wrong", "wrong"
			if _, err := s.LoginVerification(wrong); err == nil {
				t.Fatal("incorrect code accepted")
			}
			if tc.step != "" {
				next, err := s.LoginVerification(confirm)
				if err != nil || next.RegistrationStep != tc.step || next.RegistrationTicket == "" || next.AuthSessionResult != nil {
					t.Fatalf("expected %s without a session: %v", tc.step, err)
				}
				if _, err := s.LoginVerification(confirm); err == nil {
					t.Fatal("first ticket still usable")
				}
				if dual {
					confirm = send(tc.step, next.RegistrationTicket)
				} else {
					confirm = VerificationConfirm{RegistrationTicket: next.RegistrationTicket, AcceptedTerms: true, Email: email}
				}
			}
			if n, err := s.repo.UserCount(); err != nil || n != before || len(host.userIDs) != 0 {
				t.Fatalf("unexpected signup before confirmation: count=%d err=%v", n, err)
			}
			result, err := s.LoginVerification(confirm)
			if err != nil || !result.Registered || result.Session == "" {
				t.Fatalf("expected signup and login: %v", err)
			}
			u, err := s.repo.User(result.User.ID)
			if err != nil || u.Role != model.UserRoleUser || u.PasswordHash != "" || strings.Contains(u.Username, phone) || strings.Contains(u.Username, email) {
				t.Fatalf("invalid passwordless account: %v", err)
			}
			if (u.EmailVerifiedAt != nil) != (tc.method == "email" || dual) || (u.PhoneVerifiedAt != nil) != (tc.method == "sms" || dual) || (tc.step == "email_address" && u.Email != email) {
				t.Fatal("incorrect verification status")
			}
			if _, err := s.LoginVerification(confirm); err == nil {
				t.Fatal("signup ticket reused")
			}
			if err := db.Where("1 = 1").Delete(&model.NotificationQuota{}).Error; err != nil {
				t.Fatal(err)
			}
			login, err := s.LoginVerification(send(tc.method, ""))
			if err != nil || login.Registered || login.User.ID != u.ID || len(host.userIDs) != 1 || host.userIDs[0] != u.ID {
				t.Fatalf("expected same user and exactly one bonus: %v", err)
			}
			if err := s.ChangeProfilePassword(u, login.Session, ProfilePasswordRequest{NewPassword: "first-password"}); err != nil {
				t.Fatalf("initial password setup: %v", err)
			}
		})
	}
}

func TestVerificationLoginSignupRestrictions(t *testing.T) {
	s, db, admin, _ := newProfileTestService(t)
	seedRegistrationSetting(t, db, `{"enabled":true}`)
	if _, err := s.UpdateVerificationPolicy(admin, VerificationPolicy{EmailLogin: true, EmailRegistration: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "disabled", Username: "disabled", Email: "disabled@example.com", Status: model.UserStatusDisabled}).Error; err != nil {
		t.Fatal(err)
	}
	checkInactive := func(email string, optIn, loginOnly bool) {
		t.Helper()
		ticket, err := s.StartVerification(t.Context(), nil, VerificationRequest{Purpose: "login", Method: "email", Email: email, AutoRegister: optIn})
		if err != nil || ticket == nil || ticket.LoginOnly != loginOnly {
			t.Fatalf("unexpected public response for %s: %v", email, err)
		}
		id, _, _ := strings.Cut(ticket.Ticket, ".")
		v, err := s.repo.AuthVerification(id)
		if err != nil || v.Ready || v.UserID != "" {
			t.Fatalf("expected unusable ticket for %s: %v", email, err)
		}
	}
	checkInactive(admin.Email, true, false) // 已占用但未经验证
	checkInactive("disabled@example.com", true, false)
	checkInactive("legacy@example.com", false, false)
	checkInactive("outside@external.example", true, true)
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", registrationSettingKey).Update("value_json", `{"enabled":false}`).Error; err != nil {
		t.Fatal(err)
	}
	checkInactive("closed@example.com", true, true)
}
