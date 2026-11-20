package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/sms"
)

func TestFirstLoginRegistrationRequiresTicketAndSetsSession(t *testing.T) {
	for _, method := range []string{"sms", "email", "sms_email"} {
		t.Run(method, func(t *testing.T) {
			s, db, _, sender := newSmsVerificationTestService(t)
			saveVerificationSmsRisk(t, db, true, sms.DefaultRisk())
			policy := `{"smsLogin":true,"emailLogin":true,"smsRegistration":true,"emailRegistration":true}`
			if method == "sms_email" {
				policy = `{"smsAndEmailRegistration":true,"smsLogin":true,"emailLogin":true}`
			}
			for _, row := range []model.SystemSetting{{Key: registrationSettingKey, ValueJSON: `{"enabled":true,"emailVerificationRequired":false}`}, {Key: authPolicyKey, ValueJSON: policy}} {
				if err := db.Save(&row).Error; err != nil {
					t.Fatal(err)
				}
			}
			var emailCode string
			s.SetMailSender(func(_ EmailSettingValue, _, _, body string) error { emailCode = codeFromEmailBody(body); return nil })
			start := VerificationRequest{Purpose: "register", Method: method}
			if method != "email" {
				start.Phone = "139" + strings.Repeat("3", 8)
			}
			if method != "sms" {
				start.Email = "new@example.com"
			}
			req := RegisterRequest{FirstLogin: true, AcceptedTerms: true, Email: start.Email, Phone: start.Phone, Password: "member-password"}
			if _, err := s.Register(req); err == nil {
				t.Fatal("missing ticket accepted")
			}
			ticket, err := s.StartVerification(context.Background(), nil, start)
			if err != nil {
				t.Fatal(err)
			}
			req.Ticket = ticket.Ticket
			if _, err := s.Register(req); err == nil {
				t.Fatal("missing code accepted")
			}
			if method == "sms_email" {
				req.EmailCode = emailCode
				if _, err := s.Register(req); err == nil {
					t.Fatal("missing second code accepted")
				}
			}
			req.EmailCode, req.SMSCode = emailCode, sender.code
			changedContact := req
			if method == "email" {
				changedContact.Email = "other@example.com"
			} else {
				changedContact.Phone = "139" + strings.Repeat("4", 8)
			}
			if _, err := s.Register(changedContact); err == nil {
				t.Fatal("ticket was accepted for a different contact")
			}
			withoutPassword := req
			withoutPassword.Password = ""
			if _, err := s.Register(withoutPassword); err == nil {
				t.Fatal("missing password accepted")
			}
			if n, err := s.repo.UserCount(); err != nil || n != 1 {
				t.Fatalf("users before verification = %d, %v", n, err)
			}
			result, err := s.Register(req)
			if err != nil {
				t.Fatal(err)
			}
			user, err := s.CurrentUser(result.Session)
			if err != nil || user.ID != result.User.ID || user.Role != model.UserRoleUser || user.Username == "" || (user.EmailVerifiedAt != nil) != (start.Email != "") || (user.PhoneVerifiedAt != nil) != (start.Phone != "") {
				t.Fatalf("registered account or session incorrect: %v", err)
			}
			if _, err := s.Register(req); err == nil {
				t.Fatal("replayed registration")
			}
			if err := db.Model(&model.NotificationQuota{}).Where("next_at > ?", time.Now()).Update("next_at", time.Now().Add(-time.Minute)).Error; err != nil {
				t.Fatal(err)
			}
			login := VerificationRequest{Purpose: "login", Method: "sms", Phone: start.Phone}
			if start.Email != "" {
				login = VerificationRequest{Purpose: "login", Method: "email", Email: start.Email}
			}
			loginTicket, err := s.StartVerification(context.Background(), nil, login)
			if err != nil {
				t.Fatal(err)
			}
			logged, err := s.LoginVerification(VerificationConfirm{Ticket: loginTicket.Ticket, EmailCode: emailCode, SMSCode: sender.code})
			if err != nil || logged.User.ID != user.ID {
				t.Fatalf("returning code login failed: %v", err)
			}
			for _, account := range []string{user.Username, start.Email, start.Phone, user.Phone} {
				if account == "" {
					continue
				}
				logged, err := s.Login(LoginRequest{Username: account, Password: req.Password, AutoRegister: true})
				if err != nil || logged.User.ID != user.ID {
					t.Fatalf("password login failed for %s: %v", account, err)
				}
			}
		})
	}
}

func TestPasswordLoginPreservesNumericUsernameAndReadsCurrentPhone(t *testing.T) {
	s, db := newRegistrationTestService(t)
	seedRegistrationSetting(t, db, `{"enabled":true}`)
	national := "138" + strings.Repeat("2", 8)
	hash, err := HashPassword("member-password")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, u := range []model.User{{ID: "legacy", Username: national}, {ID: "bound", Username: "author", Phone: "+86" + national, PhoneVerifiedAt: &now}} {
		u.Status, u.PasswordHash = model.UserStatusActive, hash
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	for account, id := range map[string]string{national: "legacy", "+86" + national: "bound"} {
		result, err := s.Login(LoginRequest{Username: account, Password: "member-password"})
		if err != nil || result.User.ID != id {
			t.Fatalf("login for %s: %v", id, err)
		}
		subject, err := s.LoginRateLimitSubject(account)
		if err != nil || subject != "user:"+id {
			t.Fatalf("rate limit subject: %s %v", subject, err)
		}
	}
	if err := db.Model(&model.User{}).Where("id = ?", "bound").Update("phone", "+86139"+strings.Repeat("3", 8)).Error; err != nil {
		t.Fatal(err)
	}
	_, err = s.Login(LoginRequest{Username: "+86" + national, Password: "member-password", AutoRegister: true})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAccountNotRegistered || appErr.Details["accountKind"] != "phone" {
		t.Fatalf("old phone result: %v", err)
	}
	if _, err := s.Login(LoginRequest{Username: "", Password: "member-password"}); err == nil {
		t.Fatal("empty account accepted")
	}
}
