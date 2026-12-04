package repository

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresConcurrentSubscriptionReservationAndWalletHistory(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	base, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	baseSQL, err := base.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer baseSQL.Close()
	schema := fmt.Sprintf("subscription_v132_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := base.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := db.AutoMigrate(
		&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}, &model.PaymentOrder{},
		&model.Task{}, &model.LogicalModel{}, &model.ChannelModel{},
		&model.SubscriptionPlan{}, &model.SubscriptionPlanSpec{}, &model.UserSubscription{},
		&model.SubscriptionQuotaGrant{}, &model.SubscriptionQuotaAllocation{},
	); err != nil {
		t.Fatal(err)
	}
	plan, sub := seedPlanWithQuota(t, db)
	plan.QuotaJSON = `{"weekly":{"enabled":true,"amountMicrocredits":10000000},"monthly":{"enabled":true,"amountMicrocredits":25000000}}`
	if err := db.Model(plan).Update("quota_json", plan.QuotaJSON).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CreditAccount{UserID: sub.UserID, AvailableMicrocredits: 10_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	orders := []*model.BillingOrder{
		{ID: "concurrent-1", UserID: sub.UserID, IdempotencyKey: "concurrent-1", AmountMicrocredits: 7_000_000, BillingMode: "fixed_request", Status: model.BillingStatusReserved},
		{ID: "concurrent-2", UserID: sub.UserID, IdempotencyKey: "concurrent-2", AmountMicrocredits: 7_000_000, BillingMode: "fixed_request", Status: model.BillingStatusReserved},
	}
	start := make(chan struct{})
	results := make(chan error, len(orders))
	var group sync.WaitGroup
	for _, order := range orders {
		group.Add(1)
		go func(order *model.BillingOrder) {
			defer group.Done()
			<-start
			results <- db.Transaction(func(tx *gorm.DB) error {
				return reserveBillingOrder(tx, order, &PlanQuotaDirective{SubscriptionID: sub.ID})
			})
		}(order)
	}
	close(start)
	group.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if orders[0].PlanReservedMicrocredits+orders[1].PlanReservedMicrocredits != 10_000_000 {
		t.Fatalf("plan reservations = %d, %d", orders[0].PlanReservedMicrocredits, orders[1].PlanReservedMicrocredits)
	}
	for _, period := range []model.QuotaPeriodType{model.QuotaPeriodTypeWeekly, model.QuotaPeriodTypeMonthly} {
		if used := grantUsedFor(t, db, sub.ID, period); used != 10_000_000 {
			t.Fatalf("%s used = %d", period, used)
		}
	}
	repo := New(db)
	for _, order := range orders {
		if err := repo.SettleBillingOrder(order.ID, "provider"); err != nil {
			t.Fatal(err)
		}
	}
	account := accountFor(t, db, sub.UserID)
	if account.AvailableMicrocredits != 6_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account = %+v", account)
	}
	entries, total, err := repo.WalletHistory(sub.UserID, "consume", 10, 0)
	if err != nil || total != 2 || len(entries) != 2 {
		t.Fatalf("history = %+v, total=%d, err=%v", entries, total, err)
	}
	var planSpent, accountSpent int64
	for _, entry := range entries {
		planSpent += entry.PlanAmountMicrocredits
		accountSpent += entry.AccountAmountMicrocredits
	}
	if planSpent != 10_000_000 || accountSpent != 4_000_000 {
		t.Fatalf("history split: plan=%d account=%d", planSpent, accountSpent)
	}
}
