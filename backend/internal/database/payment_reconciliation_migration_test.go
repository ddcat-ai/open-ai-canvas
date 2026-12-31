package database

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func TestPostgresPaymentReconciliationMigrationPreservesFullExternalOrderNumbers(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	db, err := Open(Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	rollback := errors.New("roll back the isolated test schema")
	err = db.Transaction(func(tx *gorm.DB) error {
		schema := fmt.Sprintf("payment_reconciliation_%d", time.Now().UnixNano())
		for _, sql := range []string{
			"CREATE SCHEMA " + schema,
			"SET LOCAL search_path TO " + schema,
			"CREATE TABLE payment_reconciliation_runs (id varchar(36) PRIMARY KEY)",
			`CREATE TABLE payment_reconciliation_items (id varchar(36) PRIMARY KEY,
				merchant_order_no varchar(32), provider_trade_no varchar(96), currency varchar(8))`,
			"CREATE INDEX idx_payment_reconciliation_items_merchant_order_no ON payment_reconciliation_items (merchant_order_no)",
			"INSERT INTO payment_reconciliation_items (id, merchant_order_no) VALUES ('old', 'original')",
		} {
			if err := tx.Exec(sql).Error; err != nil {
				return err
			}
		}
		if err := migratePaymentReconciliationBillImport(tx); err != nil {
			return err
		}
		longNumber := strings.Repeat("A", 3000)
		if err := tx.Exec("INSERT INTO payment_reconciliation_items (id, merchant_order_no) VALUES ('new', ?)", longNumber).Error; err != nil {
			return err
		}
		var items []model.PaymentReconciliationItem
		if err := tx.Order("id desc").Find(&items).Error; err != nil {
			return err
		}
		if len(items) != 2 || items[0].MerchantOrderNo != "original" || items[1].MerchantOrderNo != longNumber {
			return fmt.Errorf("migration did not preserve both order numbers: read %d rows", len(items))
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("verify reconciliation migration: %v", err)
	}
}
