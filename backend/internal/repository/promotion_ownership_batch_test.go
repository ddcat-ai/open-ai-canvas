package repository

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// One rate, more than promotionWindowBatch windows, and a customer whose
// windows straddle the old fixed 300-window boundary. Each customer's orders
// share one spec, so the snapshot must carry exactly one row per customer.
func TestPromotionWindowBatchesKeepCustomerTogether(t *testing.T) {
	r, db := promotionTestRepo(t)
	if err := db.AutoMigrate(&model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionCapPolicy{}); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	month := start.AddDate(0, 1, 0)
	// Rate 1000 is reopened 151 times: each reopening adds one window per customer.
	for i := 0; i < 151; i++ {
		from := start.Add(time.Duration(2*i) * time.Hour)
		to := from.Add(time.Hour)
		rate := model.PromotionRate{ID: fmt.Sprintf("r%03d", i), PartnerID: "partner", RateBasisPoints: 1000, StartsAt: from, EndsAt: &to}
		if err := db.Create(&rate).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Two customers × 151 windows = 302 windows; the first customer fills 151,
	// so a fixed split at 300 would cut the second customer's windows in two.
	for _, user := range []string{"customer", "other"} {
		if err := db.Create(&model.PromotionBinding{UserID: user, PartnerID: "partner", CustomerLabel: user, CreatedAt: start}).Error; err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 151; i++ {
			at := start.Add(time.Duration(2*i)*time.Hour + time.Minute)
			id := fmt.Sprintf("%s-%03d", user, i)
			if err := db.Create(&model.BillingOrder{ID: id, UserID: user, IdempotencyKey: id, Status: model.BillingStatusSettled, SettledAt: &at, SettledAtNS: at.UnixNano(), ActualAmountMicrocredits: 1_000_000, Model: "M", Capability: "text", BillingMode: "fixed_request", UnitPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10000, Quantity: 1}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	syncPromotionHistory(t, db)
	rows, err := promotionGroupedConsumption(r.db, "partner", start, month)
	if err != nil {
		t.Fatal(err)
	}
	perCustomer := map[string]int{}
	for _, row := range rows {
		perCustomer[row.CustomerID]++
		if row.OrderCount != 151 || row.Microcredits != 151_000_000 {
			t.Fatalf("row for %s split: %+v", row.CustomerID, row)
		}
	}
	if len(rows) != 2 || perCustomer["customer"] != 1 || perCustomer["other"] != 1 {
		t.Fatalf("expected one row per customer, got %d rows %v", len(rows), perCustomer)
	}
}

func TestPromotionWindowBatchesSplitOnlyAtCustomerBoundary(t *testing.T) {
	windows := []promotionWindow{}
	for _, c := range []struct {
		user string
		n    int
	}{{"a", 200}, {"b", 200}, {"c", 400}, {"d", 1}} {
		for i := 0; i < c.n; i++ {
			windows = append(windows, promotionWindow{user: c.user, from: int64(i), to: int64(i + 1)})
		}
	}
	batches := promotionWindowBatches(windows)
	total := 0
	seen := map[string]int{}
	for i, batch := range batches {
		total += len(batch)
		users := map[string]bool{}
		for _, w := range batch {
			users[w.user] = true
		}
		for user := range users {
			seen[user]++
		}
		if len(batch) > promotionWindowBatch && len(users) != 1 {
			t.Fatalf("batch %d has %d windows across %d customers", i, len(batch), len(users))
		}
	}
	if total != len(windows) {
		t.Fatalf("lost windows: %d of %d", total, len(windows))
	}
	for user, n := range seen {
		if n != 1 {
			t.Fatalf("customer %s split across %d batches", user, n)
		}
	}
}

// Dirty data: an open history interval with no binding row. Binding must fail
// with the existing friendly error and roll back the binding row.
func TestPromotionBindOpenHistoryConflictIsBindingError(t *testing.T) {
	r, db := promotionTestRepo(t)
	if err := db.Exec("CREATE UNIQUE INDEX idx_promotion_binding_history_open_user ON promotion_binding_histories (user_id) WHERE ends_at IS NULL").Error; err != nil {
		t.Fatal(err)
	}
	if err := r.SavePromotionPartner("admin", "partner", true, 500, 0); err != nil {
		t.Fatal(err)
	}
	stale := model.PromotionBindingHistory{ID: "stale", UserID: "customer", PartnerID: "partner", StartsAt: time.Now().UTC().Add(-time.Hour), CreatedAt: time.Now().UTC()}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatal(err)
	}
	err := r.BindPromotionCustomer("admin", "partner", "customer", "Company")
	if !errors.Is(err, ErrPromotionBinding) {
		t.Fatalf("bind error = %v, want ErrPromotionBinding", err)
	}
	var bindings, history, audits int64
	db.Model(&model.PromotionBinding{}).Where("user_id = ?", "customer").Count(&bindings)
	db.Model(&model.PromotionBindingHistory{}).Where("user_id = ?", "customer").Count(&history)
	db.Model(&model.PromotionAudit{}).Where("action = ?", "customer.bind").Count(&audits)
	if bindings != 0 || history != 1 || audits != 0 {
		t.Fatalf("transaction not rolled back: bindings=%d history=%d bind audits=%d", bindings, history, audits)
	}
}
