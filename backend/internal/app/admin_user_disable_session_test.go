package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestUpdateUserEmailVerificationFollowsNormalizedAddress(t *testing.T) {
	for _, tc := range []struct {
		name     string
		current  string
		next     string
		verified bool
		keep     bool
	}{
		{name: "changed", current: "old@example.com", next: " NEW@Example.com ", verified: true},
		{name: "case-only", current: "Member@Example.com", next: " MEMBER@example.COM ", verified: true, keep: true},
		{name: "unchanged", current: "member@example.com", next: "member@example.com", verified: true, keep: true},
		{name: "unverified", current: "member@example.com", next: "MEMBER@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newBulkUserTestDB(t)
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = sqlDB.Close() })
			verifiedAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
			actor := model.User{ID: "admin", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
			user := model.User{ID: "member", Username: "member", Email: tc.current, Role: model.UserRoleUser, Status: model.UserStatusActive}
			if tc.verified {
				user.EmailVerifiedAt = &verifiedAt
			}
			if err := db.Create(&[]model.User{actor, user}).Error; err != nil {
				t.Fatal(err)
			}
			svc := &Service{repo: repository.New(db)}
			updated, err := svc.UpdateUser(&actor, user.ID, UpdateUserRequest{Email: tc.next})
			if err != nil {
				t.Fatal(err)
			}
			stored, err := svc.repo.User(user.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, actual := range []*model.User{updated, stored} {
				if actual.Email != normalizeEmail(tc.next) {
					t.Fatalf("email = %q, want %q", actual.Email, normalizeEmail(tc.next))
				}
				if tc.keep {
					if actual.EmailVerifiedAt == nil || !actual.EmailVerifiedAt.Equal(verifiedAt) {
						t.Fatalf("verification = %v, want %v", actual.EmailVerifiedAt, verifiedAt)
					}
				} else if actual.EmailVerifiedAt != nil {
					t.Fatalf("verification = %v, want nil", actual.EmailVerifiedAt)
				}
			}
		})
	}
}

func TestUpdateUserDisableRevokesSessions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db)}
	actor := &model.User{ID: "admin", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := model.User{ID: "member", Username: "member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	other := model.User{ID: "other", Username: "other", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{actor, &user, &other} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, session := range []model.AuthSession{
		{ID: "one", UserID: user.ID, TokenHash: hashToken("token-one"), ExpiresAt: time.Now().Add(time.Hour)},
		{ID: "two", UserID: user.ID, TokenHash: hashToken("token-two"), ExpiresAt: time.Now().Add(time.Hour)},
		{ID: "other", UserID: other.ID, TokenHash: hashToken("token-other"), ExpiresAt: time.Now().Add(time.Hour)},
	} {
		if err := db.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.UpdateUser(actor, user.ID, UpdateUserRequest{DisplayName: "Creator"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CurrentUser("one.token-one"); err != nil {
		t.Fatalf("profile edit revoked session: %v", err)
	}
	if _, err := svc.UpdateUser(actor, user.ID, UpdateUserRequest{Status: model.UserStatusDisabled}); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.AuthSession{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("disabled user session count = %d, want 0", count)
	}
	if _, err := svc.UpdateUser(actor, user.ID, UpdateUserRequest{Status: model.UserStatusActive}); err != nil {
		t.Fatal(err)
	}
	for _, cookie := range []string{"one.token-one", "two.token-two"} {
		if _, err := svc.CurrentUser(cookie); err == nil {
			t.Errorf("old cookie revived after re-enable: %s", cookie)
		}
	}
	if _, err := svc.CurrentUser("other.token-other"); err != nil {
		t.Fatalf("other user's session revoked: %v", err)
	}
}
