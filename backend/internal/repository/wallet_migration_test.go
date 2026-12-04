package repository

import (
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

func TestMigratedWalletSettlesAndRefundsLegacyHoldsOnce(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) { verifyMigratedWalletHolds(t, driver) })
	}
}

func verifyMigratedWalletHolds(t *testing.T, driver string) {
	t.Helper()
	db := newBillingTerminalDB(t, driver)
	repo := New(db)
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	account := model.CreditAccount{ID: model.PersonalCreditAccountID("buyer"), Kind: model.CreditAccountPersonal, UserID: "buyer", AvailableMicrocredits: 7, ReservedMicrocredits: 13}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	for _, order := range []model.BillingOrder{
		{ID: "settle", UserID: "buyer", BillingAccountID: account.ID, IdempotencyKey: "one", AmountMicrocredits: 40, ReservedAmountMicrocredits: 40, Status: model.BillingStatusRunning, Capability: "image", BillingMode: "fixed_request"},
		// A pre-snapshot order only has AmountMicrocredits for its total reservation.
		{ID: "refund", UserID: "buyer", BillingAccountID: account.ID, IdempotencyKey: "two", AmountMicrocredits: 22, Status: model.BillingStatusReserved, Capability: "video", BillingMode: "fixed_request"},
	} {
		if err := db.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		`DELETE FROM yingce_schema_migrations WHERE version=6`,
		`ALTER TABLE credit_accounts ADD COLUMN image_available_microcredits bigint`,
		`ALTER TABLE credit_accounts ADD COLUMN video_available_microcredits bigint`,
		`ALTER TABLE credit_accounts ADD COLUMN image_reserved_microcredits bigint`,
		`ALTER TABLE credit_accounts ADD COLUMN video_reserved_microcredits bigint`,
		`UPDATE credit_accounts SET image_available_microcredits=10,video_available_microcredits=15,image_reserved_microcredits=29,video_reserved_microcredits=20 WHERE user_id='buyer'`,
		`ALTER TABLE billing_orders ADD COLUMN image_reserved_microcredits bigint`,
		`ALTER TABLE billing_orders ADD COLUMN video_reserved_microcredits bigint`,
		`UPDATE billing_orders SET image_reserved_microcredits=29 WHERE id='settle'`,
		`UPDATE billing_orders SET video_reserved_microcredits=20 WHERE id='refund'`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := database.MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := repo.SettleBillingOrder("settle", ""); err != nil {
			t.Fatal(err)
		}
		if err := repo.RefundBillingOrder("refund", "cancel"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.CreditAccount("buyer")
	if err != nil || got.AvailableMicrocredits != 54 || got.ReservedMicrocredits != 0 {
		t.Fatalf("wallet=%+v err=%v", got, err)
	}
	var entries []model.CreditLedgerEntry
	if err := db.Where("user_id=?", "buyer").Order("billing_order_id").Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("ledger=%+v", entries)
	}
	refund, consume := entries[0], entries[1]
	if refund.BillingOrderID != "refund" || refund.Type != model.CreditLedgerRefund || refund.AvailableDeltaMicrocredits != 22 || refund.ReservedDeltaMicrocredits != -22 || consume.BillingOrderID != "settle" || consume.Type != model.CreditLedgerConsume || consume.AmountMicrocredits != -40 || consume.AvailableDeltaMicrocredits != 0 || consume.ReservedDeltaMicrocredits != -40 {
		t.Fatalf("ledger=%+v", entries)
	}
}
