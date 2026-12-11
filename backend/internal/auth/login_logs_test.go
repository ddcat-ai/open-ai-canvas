package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestEmailLoginVerificationStartEligibility(t *testing.T) {
	for _, mode := range []string{"missing", "unverified", "disabled", "delivery-failure"} {
		t.Run(mode, func(t *testing.T) {
			s, db, user, _ := newProfileTestService(t)
			if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: `{"emailLogin":true}`}).Error; err != nil {
				t.Fatal(err)
			}
			email := user.Email
			if mode == "missing" {
				email = "missing@example.com"
			}
			if mode == "disabled" || mode == "delivery-failure" {
				if err := db.Model(user).Update("email_verified_at", time.Now()).Error; err != nil {
					t.Fatal(err)
				}
			}
			if mode == "disabled" {
				if err := db.Model(user).Update("status", model.UserStatusDisabled).Error; err != nil {
					t.Fatal(err)
				}
			}
			deliveries := 0
			s.SetMailSender(func(_ EmailSettingValue, _, _, _ string) error {
				deliveries++
				return errors.New("SMTP unavailable")
			})
			ticket, err := s.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "email", Email: email})
			if mode == "delivery-failure" {
				if err == nil || ticket != nil || deliveries != 1 {
					t.Fatalf("failed delivery returned ticket=%v err=%v deliveries=%d", ticket, err, deliveries)
				}
			} else {
				if err != nil || ticket == nil || deliveries != 0 {
					t.Fatalf("ineligible account disclosed eligibility or sent mail: ticket=%v err=%v deliveries=%d", ticket, err, deliveries)
				}
				id, secret, ok := strings.Cut(ticket.Ticket, ".")
				if !ok || id == "" || len(secret) != 64 || ticket.ExpiresIn != 600 || ticket.RetryAfter != 60 {
					t.Fatal("ineligible account received a differently shaped ticket")
				}
				if _, err := s.LoginVerification(VerificationConfirm{Ticket: ticket.Ticket, EmailCode: "123456"}); err == nil {
					t.Fatal("ineligible ticket accepted")
				}
			}
			var stored model.AuthVerification
			if err := db.First(&stored).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Ready || stored.UsedAt != nil || stored.Attempts != 0 {
				t.Fatalf("undelivered ticket became usable: ready=%v used=%v attempts=%d", stored.Ready, stored.UsedAt != nil, stored.Attempts)
			}
			if mode != "delivery-failure" && (stored.UserID != "" || stored.CredentialHash != "") {
				t.Fatal("ineligible ticket was bound to an account")
			}
			if err := s.repo.AttemptAuthVerification(stored.ID, time.Now()); !errors.Is(err, repository.ErrVerificationInvalid) {
				t.Fatalf("undelivered ticket allowed an attempt: %v", err)
			}
		})
	}
}

func TestEmailLoginVerificationLifecycle(t *testing.T) {
	for _, mode := range []string{"mixed-case-replay", "profile-password", "reset-password", "attempts-exhausted", "fifth-attempt", "expired", "unverified", "missing-credential"} {
		t.Run(mode, func(t *testing.T) {
			s, db, user, cookie := newProfileTestService(t)
			policy, err := json.Marshal(VerificationPolicy{EmailLogin: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: string(policy)}).Error; err != nil {
				t.Fatal(err)
			}
			email := user.Email
			if mode == "mixed-case-replay" {
				email = "Old@Example.COM"
			}
			if err := db.Model(user).Updates(map[string]any{"email": email, "email_verified_at": time.Now()}).Error; err != nil {
				t.Fatal(err)
			}
			var deliveredCode string
			s.SetMailSender(func(_ EmailSettingValue, _, _, body string) error {
				deliveredCode = codeFromEmailBody(body)
				return nil
			})
			ticket, err := s.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "email", Email: " OLD@example.com "})
			if err != nil {
				t.Fatal(err)
			}
			if len(deliveredCode) != 6 {
				t.Fatal("login code was not delivered")
			}
			id, _, _ := strings.Cut(ticket.Ticket, ".")
			var stored model.AuthVerification
			if err := db.First(&stored, "id = ?", id).Error; err != nil {
				t.Fatal(err)
			}
			if stored.CredentialHash != repository.ProfileCredentialHash(user.PasswordHash) || stored.Email != "old@example.com" {
				t.Fatal("login ticket lost its current credentials or normalized contact")
			}
			req := VerificationConfirm{Ticket: ticket.Ticket, EmailCode: deliveredCode}
			wantSessions, wantAttempts := int64(2), 1
			switch mode {
			case "profile-password":
				if err := s.ChangeProfilePassword(user, cookie, ProfilePasswordRequest{CurrentPassword: "old-password", NewPassword: "new-password"}); err != nil {
					t.Fatal(err)
				}
				wantSessions = 0
			case "reset-password":
				wantAttempts = 0
				if err := s.SendPasswordResetEmailCode(EmailCodeRequest{Email: "old@example.com"}); err != nil {
					t.Fatal(err)
				}
				if err := s.ResetPassword(PasswordResetRequest{Email: "old@example.com", EmailCode: deliveredCode, Password: "new-password"}); err != nil {
					t.Fatal(err)
				}
				wantSessions = 0
			case "attempts-exhausted", "fifth-attempt":
				wrongAttempts := 5
				if mode == "fifth-attempt" {
					wrongAttempts = 4
				}
				wrong := req
				wrong.EmailCode = "wrong-code"
				for i := 0; i < wrongAttempts; i++ {
					if _, err := s.LoginVerification(wrong); err == nil {
						t.Fatal("wrong login code accepted")
					}
				}
				wantAttempts = 5
			case "expired":
				if err := db.Model(&model.AuthVerification{}).Where("id = ?", id).Update("expires_at", time.Now().Add(-time.Second)).Error; err != nil {
					t.Fatal(err)
				}
				wantAttempts = 0
			case "unverified":
				if err := db.Model(user).Update("email_verified_at", nil).Error; err != nil {
					t.Fatal(err)
				}
			case "missing-credential":
				if err := db.Model(&model.AuthVerification{}).Where("id = ?", id).Update("credential_hash", "").Error; err != nil {
					t.Fatal(err)
				}
			}
			wantSuccess := mode == "mixed-case-replay" || mode == "fifth-attempt"
			result, err := s.LoginVerification(req)
			if (err == nil) != wantSuccess {
				t.Fatalf("login success=%v, want %v: %v", err == nil, wantSuccess, err)
			}
			if wantSuccess {
				wantSessions++
				if result.User.ID != user.ID {
					t.Fatal("login returned a different account")
				}
				if _, err := s.LoginVerification(req); err == nil {
					t.Fatal("consumed login ticket was replayed")
				}
			}
			if err := db.First(&stored, "id = ?", id).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Attempts != wantAttempts || (stored.UsedAt != nil) != (wantSuccess || mode == "reset-password") {
				t.Fatalf("ticket attempts=%d used=%v, want attempts=%d used=%v", stored.Attempts, stored.UsedAt != nil, wantAttempts, wantSuccess)
			}
			var sessions int64
			if err := db.Model(&model.AuthSession{}).Where("user_id = ?", user.ID).Count(&sessions).Error; err != nil {
				t.Fatal(err)
			}
			if sessions != wantSessions {
				t.Fatalf("sessions=%d, want %d", sessions, wantSessions)
			}
		})
	}
}

func TestLoginLogMasksAttemptedContacts(t *testing.T) {
	for _, account := range []string{"unknown@example.com", "+8613812345678", "1234567", "\n1234567\t"} {
		masked := MaskLoginAccount(account)
		if !strings.Contains(masked, "*") || strings.Contains(masked, "unknown") || strings.Contains(masked, "1234567") || strings.ContainsAny(masked, "\n\t") {
			t.Fatalf("contact not masked: %q", masked)
		}
	}
}

func TestLoginLogsExcludeIncompleteProfileReauthentication(t *testing.T) {
	s, db, user, cookie := newProfileTestService(t)
	state := model.OAuthState{ID: "reauth-state", Provider: "linuxdo", StateHash: HashToken("profile-reauth-state"), ReauthUserID: user.ID, ReauthSessionID: "session-one", ExpiresAt: time.Now().Add(time.Hour)}
	if err := db.Create(&state).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteLinuxDOLogin("profile-reauth-state", "", cookie); err == nil {
		t.Fatal("missing code accepted")
	}
	var count int64
	if err := db.Model(&model.LoginLog{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("profile reauthentication logged as login: %d %v", count, err)
	}
}

func TestLoginLogRegistrationSource(t *testing.T) {
	s, db := newRegistrationTestService(t)
	result, err := s.Register(RegisterRequest{Username: "creator", Password: "test-password", AcceptedTerms: true, LoginContext: LoginContext{IP: "192.0.2.2", UserAgent: "test-client"}})
	if err != nil {
		t.Fatal(err)
	}
	var event model.LoginLog
	if err := db.First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Source != "registration" || event.Result != "success" || event.UserID == nil || *event.UserID != result.User.ID || event.IP != "192.0.2.2" {
		t.Fatalf("registration log: %#v", event)
	}
	if event.SessionRef == "" || strings.Contains(result.Session, event.SessionRef) {
		t.Fatal("session ref exposes cookie identifier")
	}
}

func TestLoginLogVerificationMethodsAndInvalidCode(t *testing.T) {
	for _, method := range []string{"email", "sms"} {
		for _, valid := range []bool{true, false} {
			t.Run(method+map[bool]string{true: "/success", false: "/failure"}[valid], func(t *testing.T) {
				s, db, u, _ := newProfileTestService(t)
				bonusHost := &signupBonusSpyHost{Host: s.host}
				s.host = bonusHost
				policy := VerificationPolicy{SMSLogin: true, EmailLogin: true}
				raw, _ := json.Marshal(policy)
				if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: string(raw)}).Error; err != nil {
					t.Fatal(err)
				}
				secret := strings.Repeat("s", 64)
				v := model.AuthVerification{ID: "login-verification", TokenHash: HashToken(secret), Purpose: "login", Method: method, UserID: u.ID, CredentialHash: repository.ProfileCredentialHash(u.PasswordHash), PolicyHash: policy.hash(), Ready: true, ExpiresAt: time.Now().Add(time.Hour)}
				if method == "email" {
					v.Email = u.Email
					v.EmailHash, _ = s.verificationHash(v.ID + ":email:" + v.Email + ":123456")
					if err := db.Model(u).Update("email_verified_at", time.Now()).Error; err != nil {
						t.Fatal(err)
					}
				} else {
					v.Phone = "+8613812345678"
					v.PhoneHash, _ = s.verificationHash(v.ID + ":sms:" + v.Phone + ":123456")
					if err := db.Model(u).Updates(map[string]any{"phone": v.Phone, "phone_verified_at": time.Now()}).Error; err != nil {
						t.Fatal(err)
					}
				}
				if err := db.Create(&v).Error; err != nil {
					t.Fatal(err)
				}
				code := "123456"
				if !valid {
					code = "000000"
				}
				_, err := s.LoginVerification(VerificationConfirm{Ticket: v.ID + "." + secret, EmailCode: code, SMSCode: code, LoginContext: LoginContext{IP: "192.0.2.3"}})
				if (err == nil) != valid {
					t.Fatalf("verification error: %v", err)
				}
				var event model.LoginLog
				if err := db.First(&event).Error; err != nil {
					t.Fatal(err)
				}
				want := "success"
				if !valid {
					want = "failed"
				}
				if event.Method != method || event.Result != want || event.UserID == nil || *event.UserID != u.ID {
					t.Fatalf("verification log: %#v", event)
				}
				if len(bonusHost.userIDs) != 0 {
					t.Fatalf("login verification signup bonus calls = %v, want none", bonusHost.userIDs)
				}
			})
		}
	}
}
