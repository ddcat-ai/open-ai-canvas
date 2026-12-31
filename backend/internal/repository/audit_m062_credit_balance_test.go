package repository

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 缺少 credit_accounts 表时必须返回真实错误，不能静默把余额当成 0。
func TestTotalCreditBalanceReturnsMissingTableError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:m062-missing-credit-table?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	if _, err := repo.TotalCreditBalance(); err == nil {
		t.Fatal("expected error when credit_accounts table is missing")
	}
}
