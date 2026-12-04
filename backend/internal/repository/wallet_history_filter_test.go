package repository

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestWalletHistoryDatePrecision(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			db := newBillingTerminalDB(t, driver)
			if err := db.AutoMigrate(&model.PaymentOrder{}); err != nil {
				t.Fatal(err)
			}
			base := time.Date(2026, 6, 4, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
			for _, row := range []model.CreditLedgerEntry{
				{ID: "start", UserID: "wallet", Type: model.CreditLedgerConsume, CreatedAt: base},
				{ID: "next", UserID: "wallet", Type: model.CreditLedgerConsume, CreatedAt: base.Add(time.Microsecond)},
			} {
				if err := db.Create(&row).Error; err != nil {
					t.Fatal(err)
				}
			}
			between := base.UTC().Add(time.Nanosecond)
			for _, tc := range []struct {
				filter WalletHistoryFilter
				want   string
			}{
				{WalletHistoryFilter{To: &between}, "start"},
				{WalletHistoryFilter{From: &between}, "next"},
			} {
				rows, total, err := New(db).FilteredWalletHistory("wallet", "all", 20, 0, tc.filter)
				if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != tc.want {
					t.Errorf("want %s, got rows=%+v total=%d err=%v", tc.want, rows, total, err)
				}
			}
		})
	}
}
