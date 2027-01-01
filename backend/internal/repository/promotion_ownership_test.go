package repository

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// ownershipFixture: partner A and partner B, one customer, one open rate per
// partner, and settled orders at the given times.
func ownershipFixture(t *testing.T, history []model.PromotionBindingHistory, orders map[string]time.Time) *Repository {
	t.Helper()
	r, db := promotionTestRepo(t)
	if err := db.AutoMigrate(&model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionCapPolicy{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "partner-b", Username: "partner-b", Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	origin := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range []any{
		&model.PromotionPartner{UserID: "partner", Enabled: true, RateBasisPoints: 1000, Version: 1},
		&model.PromotionPartner{UserID: "partner-b", Enabled: true, RateBasisPoints: 500, Version: 1},
		&model.PromotionRate{ID: "rate-a", PartnerID: "partner", RateBasisPoints: 1000, StartsAt: origin},
		&model.PromotionRate{ID: "rate-b", PartnerID: "partner-b", RateBasisPoints: 500, StartsAt: origin},
		&model.PromotionBinding{UserID: "customer", PartnerID: history[len(history)-1].PartnerID, CustomerLabel: "Company", CreatedAt: history[len(history)-1].StartsAt},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := range history {
		if err := db.Create(&history[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	for id, at := range orders {
		at := at
		if err := db.Create(&model.BillingOrder{ID: id, UserID: "customer", IdempotencyKey: id, Status: model.BillingStatusSettled, SettledAt: &at, SettledAtNS: at.UnixNano(), ActualAmountMicrocredits: 100_000_000}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func consumptionOrders(t *testing.T, r *Repository, partner string, start, end time.Time) int64 {
	t.Helper()
	rows, err := r.PromotionConsumption(partner, start, end)
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, row := range rows {
		n += row.OrderCount
	}
	return n
}

func groupedOrders(t *testing.T, r *Repository, partner string, start, end time.Time) int64 {
	t.Helper()
	rows, err := promotionGroupedConsumption(r.db, partner, start, end)
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, row := range rows {
		n += row.OrderCount
	}
	return n
}

func TestPromotionOwnershipHalfOpenInterval(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	ends := start.AddDate(0, 0, 10)
	history := []model.PromotionBindingHistory{{ID: "h1", UserID: "customer", PartnerID: "partner", StartsAt: start, EndsAt: &ends}}
	r := ownershipFixture(t, history, map[string]time.Time{
		"before":   start.Add(-time.Nanosecond), // outside
		"at-start": start,                       // inside: starts_at <= settled_at
		"inside":   start.AddDate(0, 0, 5),      // inside
		"last":     ends.Add(-time.Nanosecond),  // inside
		"at-end":   ends,                        // outside: settled_at < ends_at
		"after":    ends.AddDate(0, 0, 1),       // outside
	})
	month := start.AddDate(0, 1, 0)
	if got := consumptionOrders(t, r, "partner", start.AddDate(0, 0, -1), month); got != 3 {
		t.Fatalf("preview counted %d orders, want 3 inside [starts_at, ends_at)", got)
	}
	if got := groupedOrders(t, r, "partner", start.AddDate(0, 0, -1), month); got != 3 {
		t.Fatalf("statement counted %d orders, want 3", got)
	}
	for id, want := range map[string]bool{"before": false, "at-start": true, "last": true, "at-end": false} {
		var order model.BillingOrder
		if err := r.db.First(&order, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		_, matched, err := promotionOrderRate(r.db, "partner", order)
		if err != nil || matched != want {
			t.Fatalf("order %s matched=%v err=%v, want %v", id, matched, err, want)
		}
	}
}

func TestPromotionOwnershipOpenIntervalHasNoEnd(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	history := []model.PromotionBindingHistory{{ID: "h1", UserID: "customer", PartnerID: "partner", StartsAt: start}}
	r := ownershipFixture(t, history, map[string]time.Time{"early": start.AddDate(0, 0, 1), "late": start.AddDate(0, 0, 25)})
	if got := groupedOrders(t, r, "partner", start, start.AddDate(0, 1, 0)); got != 2 {
		t.Fatalf("open interval counted %d orders, want 2", got)
	}
}

func TestPromotionOwnershipClosedThenReopenedKeepsOriginalOwner(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	transfer := start.AddDate(0, 0, 15)
	history := []model.PromotionBindingHistory{
		{ID: "h1", UserID: "customer", PartnerID: "partner", StartsAt: start, EndsAt: &transfer},
		{ID: "h2", UserID: "customer", PartnerID: "partner-b", StartsAt: transfer},
	}
	r := ownershipFixture(t, history, map[string]time.Time{
		"old-1": start.AddDate(0, 0, 3), "old-2": transfer.Add(-time.Nanosecond),
		"new-1": transfer, "new-2": start.AddDate(0, 0, 20), "new-3": start.AddDate(0, 0, 25),
	})
	month := start.AddDate(0, 1, 0)
	if a, b := groupedOrders(t, r, "partner", start, month), groupedOrders(t, r, "partner-b", start, month); a != 2 || b != 3 {
		t.Fatalf("statement split old=%d new=%d, want 2 and 3", a, b)
	}
	if a, b := consumptionOrders(t, r, "partner", start, month), consumptionOrders(t, r, "partner-b", start, month); a != 2 || b != 3 {
		t.Fatalf("preview split old=%d new=%d, want 2 and 3", a, b)
	}
	var order model.BillingOrder
	if err := r.db.First(&order, "id = ?", "old-1").Error; err != nil {
		t.Fatal(err)
	}
	if _, matched, err := promotionOrderRate(r.db, "partner", order); err != nil || !matched {
		t.Fatalf("old-interval order should still belong to the original partner: %v %v", matched, err)
	}
	if _, matched, err := promotionOrderRate(r.db, "partner-b", order); err != nil || matched {
		t.Fatalf("old-interval order must not belong to the new partner: %v %v", matched, err)
	}
}

func TestPromotionBindWritesOpenHistory(t *testing.T) {
	r, db := promotionTestRepo(t)
	if err := r.SavePromotionPartner("admin", "partner", true, 500, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.BindPromotionCustomer("admin", "partner", "customer", "Company"); err != nil {
		t.Fatal(err)
	}
	var binding model.PromotionBinding
	if err := db.First(&binding, "user_id = ?", "customer").Error; err != nil {
		t.Fatal(err)
	}
	var history []model.PromotionBindingHistory
	if err := db.Find(&history, "user_id = ?", "customer").Error; err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 {
		t.Fatalf("history rows = %d, want 1", len(history))
	}
	h := history[0]
	if h.PartnerID != "partner" || h.EndsAt != nil || !h.StartsAt.Equal(binding.CreatedAt) || h.Operator != "admin" || h.Reason != PromotionBindingHistoryBindReason {
		t.Fatalf("history %+v does not match binding %+v", h, binding)
	}
	// A rejected rebinding must not leave a second open interval.
	if err := r.BindPromotionCustomer("admin", "partner", "customer", "again"); err == nil {
		t.Fatal("rebinding allowed")
	}
	var count int64
	db.Model(&model.PromotionBindingHistory{}).Where("user_id = ?", "customer").Count(&count)
	if count != 1 {
		t.Fatalf("history rows after rejected rebinding = %d", count)
	}
}

func TestPromotionOwnershipRejectsOverlappingHistory(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	ends := start.AddDate(0, 0, 20)
	history := []model.PromotionBindingHistory{
		{ID: "h1", UserID: "customer", PartnerID: "partner", StartsAt: start, EndsAt: &ends},
		{ID: "h2", UserID: "customer", PartnerID: "partner", StartsAt: start.AddDate(0, 0, 10)},
	}
	r := ownershipFixture(t, history, map[string]time.Time{"a": start.AddDate(0, 0, 12)})
	if _, err := promotionGroupedConsumption(r.db, "partner", start, start.AddDate(0, 1, 0)); err == nil {
		t.Fatal("overlapping ownership history was not rejected")
	}
}
