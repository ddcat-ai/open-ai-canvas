package repository

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWP04RevokeAuthSessionDeletesRowWithNonCanonicalExpiresAtText(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "revoke.db")+"?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.LoginLog{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "revoke-user", Username: "revoke-user"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	expires := time.Now().UTC().Add(time.Hour)
	session := model.AuthSession{ID: "revoke-session", UserID: user.ID, TokenHash: "token-hash", ExpiresAt: expires, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	// Legacy rows may store a zone offset string that does not round-trip to the exact SQL literal.
	rawExpires := expires.In(time.FixedZone("UTC+8", 8*60*60)).Format("2006-01-02T15:04:05+08:00")
	if err := db.Exec("UPDATE auth_sessions SET expires_at = ? WHERE id = ?", rawExpires, session.ID).Error; err != nil {
		t.Fatal(err)
	}
	event := &model.LoginLog{ID: "revoke-log", Event: "logout", Result: "success", Method: "password", SessionRef: session.ID, CreatedAt: time.Now()}
	if err := New(db).RevokeAuthSessionWithLog(session.ID, "token-hash", event); err != nil {
		t.Fatalf("RevokeAuthSessionWithLog error = %v", err)
	}
	var count int64
	if err := db.Model(&model.AuthSession{}).Where("id = ?", session.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("session row still present after successful revoke: count=%d", count)
	}
}

func TestWP04BulkDisableUsersNeverRemovesAllAdmins(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bulk-admin.db")+"?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetMaxOpenConns(4)
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.TaskTextDelta{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	admins := []model.User{
		{ID: "admin-a", Username: "admin-a", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		{ID: "admin-b", Username: "admin-b", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		{ID: "admin-c", Username: "admin-c", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
	}
	if err := db.Create(&admins).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	now := time.Now()
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, _ = repo.BulkDisableUsers("admin-a", []string{"admin-c"}, nil, now)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, _ = repo.BulkDisableUsers("admin-b", []string{"admin-a"}, nil, now)
	}()
	close(start)
	wg.Wait()

	var activeCount int64
	if err := db.Model(&model.User{}).Where("role = ? AND status = ?", model.UserRoleAdmin, model.UserStatusActive).Count(&activeCount).Error; err != nil {
		t.Fatal(err)
	}
	if activeCount < 1 {
		t.Fatalf("concurrent bulk disables removed all active admins (count=%d)", activeCount)
	}
}
