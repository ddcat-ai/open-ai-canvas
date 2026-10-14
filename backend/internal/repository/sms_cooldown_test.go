package repository

import (
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func TestSmsRecipientCooldownPersistsAcrossUTCMidnight(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.NotificationQuota{}, &model.AuthVerification{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	repo := New(db)
	beforeMidnight := time.Date(time.Now().UTC().Year()+1, 1, 1, 23, 59, 59, 0, time.UTC)
	limits := func(now time.Time) []NotificationLimit {
		return []NotificationLimit{
			{Key: "auth-sms-cooldown:test-phone-hmac", CooldownOnly: true, Cooldown: 600 * time.Second, ExpiresAt: now.Add(48 * time.Hour)},
			{Key: "auth-day:test-phone-hmac:" + now.Format("2006-01-02"), Limit: 20, ExpiresAt: now.Add(48 * time.Hour)},
			{Key: "auth-hour:test-phone-hmac:" + now.Format("2006-01-02T15"), Limit: 5, ExpiresAt: now.Add(2 * time.Hour)},
		}
	}
	createTicket := func(now time.Time) error {
		return repo.CreateAuthVerification(&model.AuthVerification{ID: kernel.NewID(), CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute)}, limits(now))
	}
	if err := createTicket(beforeMidnight); err != nil {
		t.Fatal(err)
	}
	afterMidnight := beforeMidnight.Add(2 * time.Second)
	if beforeMidnight.Format("2006-01-02") == afterMidnight.Format("2006-01-02") {
		t.Fatal("test did not cross a UTC date boundary")
	}
	if err := createTicket(afterMidnight); !errors.Is(err, ErrNotificationLimit) {
		t.Fatalf("midnight bypassed sliding cooldown: %v", err)
	}
	afterCooldown := beforeMidnight.Add(600 * time.Second)
	if err := createTicket(afterCooldown); err != nil {
		t.Fatalf("expired cooldown rejected: %v", err)
	}
	var stored model.NotificationQuota
	if err := db.First(&stored, "key = ?", "auth-sms-cooldown:test-phone-hmac").Error; err != nil {
		t.Fatal(err)
	}
	if !stored.NextAt.Equal(afterCooldown.Add(600*time.Second)) || !stored.ExpiresAt.Equal(afterCooldown.Add(48*time.Hour)) {
		t.Fatalf("sliding quota did not renew: %+v", stored)
	}
	nearOriginalExpiry := beforeMidnight.Add(48*time.Hour - 2*time.Second)
	if err := createTicket(nearOriginalExpiry); err != nil {
		t.Fatalf("send near original TTL failed: %v", err)
	}
	if err := createTicket(beforeMidnight.Add(48*time.Hour + 2*time.Second)); !errors.Is(err, ErrNotificationLimit) {
		t.Fatalf("original TTL bypassed renewed cooldown: %v", err)
	}
	if err := db.First(&stored, "key = ?", "auth-sms-cooldown:test-phone-hmac").Error; err != nil || !stored.ExpiresAt.Equal(nearOriginalExpiry.Add(48*time.Hour)) {
		t.Fatalf("cooldown TTL did not slide with latest send: %+v %v", stored, err)
	}
	var count int64
	if err := db.Model(&model.AuthVerification{}).Count(&count).Error; err != nil || count != 3 {
		t.Fatalf("rejected cooldown left a ticket: count=%d err=%v", count, err)
	}
}

func TestSmsRecipientCooldownRenewalSurvivesCleanupPastOriginalExpiry(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.NotificationQuota{}, &model.AuthVerification{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	repo := New(db)
	beforeOriginalExpiry := time.Now().Add(-2 * time.Second)
	key := "auth-sms-cooldown:renewal-test-hmac"
	if err := db.Create(&model.NotificationQuota{Key: key, NextAt: beforeOriginalExpiry, ExpiresAt: beforeOriginalExpiry.Add(time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	limits := []NotificationLimit{{Key: key, CooldownOnly: true, Cooldown: 600 * time.Second, ExpiresAt: beforeOriginalExpiry.Add(48 * time.Hour)}}
	if err := repo.ReserveNotificationLimits(limits, beforeOriginalExpiry); err != nil {
		t.Fatal(err)
	}
	afterOriginalExpiry := beforeOriginalExpiry.Add(2 * time.Second)
	if err := repo.CreateAuthVerification(&model.AuthVerification{ID: kernel.NewID(), CreatedAt: afterOriginalExpiry, ExpiresAt: afterOriginalExpiry.Add(10 * time.Minute)}, limits); !errors.Is(err, ErrNotificationLimit) {
		t.Fatalf("cleanup of old expiry removed renewed cooldown: %v", err)
	}
	var count int64
	if err := db.Model(&model.AuthVerification{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("renewed cooldown allowed a ticket: count=%d err=%v", count, err)
	}
}
