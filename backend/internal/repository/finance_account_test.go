package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCreditAccountReturnsBalanceWhenConcurrentGrantCreatesAccount(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "account.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	openDB := func() *gorm.DB {
		t.Helper()
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })
		return db
	}
	reader, writer := openDB(), openDB()
	if err := reader.AutoMigrate(&model.CreditAccount{}, &model.CreditLedgerEntry{}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	missed := make(chan struct{})
	grantDone := make(chan struct{})
	// Hold the missing-account read until the other caller commits its grant.
	if err := reader.Callback().Query().After("gorm:query").Register("test:credit-account-miss", func(tx *gorm.DB) {
		if tx.Statement.Table != "credit_accounts" || !errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return
		}
		close(missed)
		select {
		case <-grantDone:
		case <-ctx.Done():
			tx.Error = ctx.Err()
		}
	}); err != nil {
		t.Fatal(err)
	}
	type grantResult struct {
		account *model.CreditAccount
		granted bool
		err     error
	}
	grants := make(chan grantResult, 1)
	go func() {
		defer close(grantDone)
		select {
		case <-missed:
		case <-ctx.Done():
			grants <- grantResult{err: ctx.Err()}
			return
		}
		account, granted, err := New(writer).WithContext(ctx).GrantCreditsOnce(
			"user-1", model.CreditLedgerSignupBonus, 100_000_000, "signup:user-1", "signup bonus",
		)
		grants <- grantResult{account: account, granted: granted, err: err}
	}()

	account, err := New(reader).WithContext(ctx).CreditAccount("user-1")
	if err != nil {
		t.Fatal(err)
	}
	grant := <-grants
	if grant.err != nil || !grant.granted {
		t.Fatalf("concurrent grant = %#v", grant)
	}
	if account.UserID != grant.account.UserID ||
		account.AvailableMicrocredits != grant.account.AvailableMicrocredits ||
		account.ReservedMicrocredits != grant.account.ReservedMicrocredits ||
		account.Version != grant.account.Version {
		t.Fatalf("CreditAccount returned %#v after concurrent grant committed %#v", account, grant.account)
	}
	var count int64
	if err := reader.Model(&model.CreditAccount{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("account count = %d, want 1", count)
	}
}
