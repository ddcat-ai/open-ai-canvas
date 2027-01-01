package repository

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

func promotionL2PostgresFixture(t *testing.T) (*gorm.DB, *gorm.DB, string, time.Time) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Hostname() != "127.0.0.1" || parsed.Port() != "15440" || parsed.Path != "/l2check" {
		t.Fatal("L2 PostgreSQL test requires the approved isolated database on loopback port 15440")
	}
	base, err := database.Open(database.Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	baseSQL, err := base.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baseSQL.Close() })
	schema := fmt.Sprintf("l2_concurrency_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := base.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Error(err)
		}
	})
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	open := func() *gorm.DB {
		db, err := database.Open(database.Config{Driver: "postgres", DSN: parsed.String()})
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
	first, second := open(), open()
	if err := database.MigrateSchema(first); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, time.November, 2, 8, 0, 0, 0, time.UTC)
	parent := "l2-pg-parent"
	for _, row := range []any{
		&model.PromotionPartner{UserID: parent, Enabled: true, Level: 1, RateBasisPoints: 500, CreatedAt: at.Add(-48 * time.Hour)},
		&model.PromotionPartner{UserID: "l2-pg-child", Enabled: true, Level: 2, ParentPartnerID: &parent, RateBasisPoints: 300, CreatedAt: at.Add(-48 * time.Hour)},
		&model.PromotionRate{ID: "l2-pg-rate-parent", PartnerID: parent, RateBasisPoints: 500, StartsAt: at.Add(-48 * time.Hour)},
		&model.PromotionRate{ID: "l2-pg-rate-child", PartnerID: "l2-pg-child", RateBasisPoints: 300, CapBasisPoints: ptrInt64(2000), StartsAt: at.Add(-48 * time.Hour)},
		&model.PromotionCapPolicy{Version: 1, Enabled: true, ProfitBasisPoints: 4000, StartsAt: at.Add(-72 * time.Hour), StartsAtNS: at.Add(-72 * time.Hour).UnixNano()},
		&model.PromotionBinding{UserID: "l2-pg-customer", PartnerID: "l2-pg-child", CustomerLabel: "PG check", CreatedAt: at.Add(-48 * time.Hour)},
		&model.PromotionBindingHistory{ID: "l2-pg-history", UserID: "l2-pg-customer", PartnerID: "l2-pg-child", StartsAt: at.Add(-48 * time.Hour)},
		&model.CreditAccount{UserID: "l2-pg-customer", AvailableMicrocredits: 100_000_000},
		&model.BillingOrder{ID: "l2-pg-order", UserID: "l2-pg-customer", IdempotencyKey: "l2-pg-order", Model: "Model A", Capability: "text", BillingMode: "fixed_request", UnitPriceMicrocredits: 100_000_000, MultiplierBasisPoints: 10000, Quantity: 1, ActualAmountMicrocredits: 100_000_000, Status: model.BillingStatusSettled, SettledAt: &at, SettledAtNS: at.UnixNano(), SettledCostMicrocredits: ptrInt64(95_000_000)},
	} {
		if err := first.Create(row).Error; err != nil {
			t.Fatalf("create fixture %T: %v", row, err)
		}
	}
	return first, second, schema, at.Add(48 * time.Hour)
}

func ptrInt64(value int64) *int64 { return &value }

func TestPromotionL2PostgresConcurrentRefundReplay(t *testing.T) {
	first, second, _, now := promotionL2PostgresFixture(t)
	blocker := first.Begin()
	if blocker.Error != nil {
		t.Fatal(blocker.Error)
	}
	defer blocker.Rollback()
	var partner model.PromotionPartner
	if err := blocker.Clauses(clause.Locking{Strength: "UPDATE"}).First(&partner, "user_id = ?", "l2-pg-parent").Error; err != nil {
		t.Fatal(err)
	}
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	for _, db := range []*gorm.DB{first, second} {
		go func(db *gorm.DB) {
			row, err := New(db).RefundPromotionConsumption("admin", "l2-pg-child", "l2-pg-order", "l2-pg-request", "refund", 50_000_000, now)
			if row != nil {
				results <- result{row.ID, err}
			} else {
				results <- result{"", err}
			}
		}(db)
	}
	time.Sleep(200 * time.Millisecond)
	if err := blocker.Commit().Error; err != nil {
		t.Fatal(err)
	}
	var left, right result
	select {
	case left = <-results:
	case <-time.After(8 * time.Second):
		t.Fatal("first refund stalled")
	}
	select {
	case right = <-results:
	case <-time.After(8 * time.Second):
		t.Fatal("second refund stalled")
	}
	if left.err != nil || right.err != nil || left.id == "" || left.id != right.id {
		t.Fatalf("same request across independent pools: %+v %+v", left, right)
	}
	var order model.BillingOrder
	var account model.CreditAccount
	if err := first.First(&order, "id = ?", "l2-pg-order").Error; err != nil {
		t.Fatal(err)
	}
	if err := first.First(&account, "user_id = ?", "l2-pg-customer").Error; err != nil {
		t.Fatal(err)
	}
	var refunds, ledger int64
	if err := first.Model(&model.PromotionRefund{}).Count(&refunds).Error; err != nil {
		t.Fatal(err)
	}
	if err := first.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerRefund).Count(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if order.SettledRefundMicrocredits != 50_000_000 || account.AvailableMicrocredits != 150_000_000 || refunds != 2 || ledger != 1 {
		t.Fatalf("refund side effects order=%d balance=%d refundRows=%d ledger=%d", order.SettledRefundMicrocredits, account.AvailableMicrocredits, refunds, ledger)
	}
}

func TestPromotionL2PostgresConcurrentDistinctRefunds(t *testing.T) {
	first, second, _, now := promotionL2PostgresFixture(t)
	type outcome struct {
		id  string
		err error
	}
	results := make(chan outcome, 2)
	for index, db := range []*gorm.DB{first, second} {
		go func(index int, db *gorm.DB) {
			row, err := New(db).RefundPromotionConsumption("admin", "l2-pg-child", "l2-pg-order", fmt.Sprintf("l2-pg-distinct-%d", index), "refund", 60_000_000, now)
			if row != nil && err == nil {
				results <- outcome{row.ID, err}
			} else {
				results <- outcome{"", err}
			}
		}(index, db)
	}
	var success, rejected int
	for i := 0; i < 2; i++ {
		select {
		case result := <-results:
			if result.err == nil && result.id != "" {
				success++
			} else if result.err != nil {
				rejected++
			} else {
				t.Fatal("empty refund result")
			}
		case <-time.After(8 * time.Second):
			t.Fatal("refund contention stalled")
		}
	}
	var order model.BillingOrder
	var account model.CreditAccount
	if err := first.First(&order, "id = ?", "l2-pg-order").Error; err != nil {
		t.Fatal(err)
	}
	if err := first.First(&account, "user_id = ?", "l2-pg-customer").Error; err != nil {
		t.Fatal(err)
	}
	var refunds, ledger int64
	if err := first.Model(&model.PromotionRefund{}).Count(&refunds).Error; err != nil {
		t.Fatal(err)
	}
	if err := first.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerRefund).Count(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if success != 1 || rejected != 1 || order.SettledRefundMicrocredits != 60_000_000 || account.AvailableMicrocredits != 160_000_000 || refunds != 2 || ledger != 1 {
		t.Fatalf("distinct requests success=%d rejected=%d refunded=%d balance=%d rows=%d ledger=%d", success, rejected, order.SettledRefundMicrocredits, account.AvailableMicrocredits, refunds, ledger)
	}
}
