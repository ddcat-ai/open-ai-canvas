package repository

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestProfilePhoneConcurrentClaimsPreserveLosingSessionAndTicket(t *testing.T) {
	db, _ := profileRepositoryDB(t)
	if err := db.Exec(`CREATE UNIQUE INDEX idx_users_phone_nonempty ON users(phone) WHERE phone <> ''`).Error; err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []string{"first", "second"} {
		user := &model.User{ID: id, Username: id, PasswordHash: "hash", Status: model.UserStatusActive}
		session := &model.AuthSession{ID: id, UserID: id, TokenHash: "hash", ExpiresAt: expires}
		v := &model.AuthVerification{ID: id, UserID: id, SessionID: id, CredentialHash: PhoneBindingCredentialHash(user), Purpose: "bind", Method: "sms", Phone: "+86139" + "00000001", Ready: true, ExpiresAt: expires}
		for _, record := range []any{user, session, v} {
			if err := db.Create(record).Error; err != nil {
				t.Fatal(err)
			}
		}
		go func() { <-start; _, err := New(db).ChangeProfilePhone(user, session, v, 5); results <- err }()
	}
	close(start)
	successes := 0
	for range 2 {
		err := <-results
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrPhoneUnavailable) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful claims = %d", successes)
	}
	var remaining []model.AuthSession
	if err := db.Find(&remaining).Error; err != nil || len(remaining) != 1 {
		t.Fatalf("remaining sessions: %v %v", remaining, err)
	}
	loser := remaining[0].UserID
	v, err := New(db).AuthVerification(loser)
	if err != nil || v.UsedAt != nil {
		t.Fatalf("losing verification consumed: %v", err)
	}
	u, err := New(db).User(loser)
	if err != nil || u.Phone != "" {
		t.Fatalf("losing account changed: %v", err)
	}
}

func TestProfilePhoneChangeRevokesOutstandingSMSChallenges(t *testing.T) {
	db, _ := profileRepositoryDB(t)
	now := time.Now()
	expires := now.Add(time.Hour)
	user := &model.User{ID: "owner", Username: "owner", PasswordHash: "hash", Status: model.UserStatusActive, Phone: "+8613900000001", PhoneVerifiedAt: &now}
	session := &model.AuthSession{ID: "session", UserID: user.ID, TokenHash: "hash", ExpiresAt: expires}
	bind := &model.AuthVerification{ID: "change", UserID: user.ID, SessionID: session.ID, CredentialHash: PhoneBindingCredentialHash(user), Purpose: "bind", Method: "sms", Phone: "+8613900000002", Ready: true, ExpiresAt: expires}
	for _, record := range []any{user, session, bind} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, purpose := range []string{"bind", "login", "password_reset"} {
		if err := db.Create(&model.AuthVerification{ID: purpose, Purpose: purpose, UserID: user.ID, Method: "sms", Phone: user.Phone, Ready: true, ExpiresAt: expires}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := New(db).ChangeProfilePhone(user, session, bind, 5); err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := db.Model(&model.AuthVerification{}).Where("user_id = ? AND used_at IS NULL", user.ID).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("remaining SMS challenges: %d, err: %v", remaining, err)
	}
}
