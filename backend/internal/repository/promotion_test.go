package repository

import (
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func promotionTestRepo(t *testing.T) (*Repository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newRepositoryID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	t.Cleanup(func() { conn.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.BillingOrder{}, &model.PromotionPartner{}, &model.PromotionRate{}, &model.PromotionBinding{}, &model.PromotionBindingHistory{}, &model.PromotionInvitation{}, &model.PromotionAudit{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"partner", "customer", "other"} {
		if err := db.Create(&model.User{ID: id, Username: id, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return New(db), db
}

func TestPromotionBindingAndVersionGuards(t *testing.T) {
	r, db := promotionTestRepo(t)
	if err := r.SavePromotionPartner("admin", "partner", true, 50, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.BindPromotionCustomer("admin", "partner", "partner", "self"); err == nil {
		t.Fatal("self binding allowed")
	}
	if err := r.BindPromotionCustomer("admin", "partner", "customer", "Company"); err != nil {
		t.Fatal(err)
	}
	if err := r.BindPromotionCustomer("admin", "partner", "customer", "again"); err == nil {
		t.Fatal("rebinding allowed")
	}
	if err := r.SavePromotionPartner("admin", "customer", true, 100, 0); err == nil {
		t.Fatal("customer became partner")
	}
	if err := r.SavePromotionPartner("admin", "partner", true, 100, 0); err == nil {
		t.Fatal("stale edit allowed")
	}
	if err := r.SavePromotionPartner("admin", "partner", false, 100, 1); err != nil {
		t.Fatal(err)
	}
	if err := r.BindPromotionCustomer("admin", "partner", "other", "Other"); err == nil {
		t.Fatal("disabled partner binding allowed")
	}
	var open int64
	db.Model(&model.PromotionRate{}).Where("ends_at IS NULL").Count(&open)
	if open != 0 {
		t.Fatal("disabled rate remains active")
	}
	var audits int64
	db.Model(&model.PromotionAudit{}).Count(&audits)
	if audits != 3 {
		t.Fatalf("audit count %d", audits)
	}
}

func TestPromotionUsesOnlyFinalActualAmountsAndHistoricalRates(t *testing.T) {
	r, db := promotionTestRepo(t)
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	mid := start.AddDate(0, 0, 10)
	end := start.AddDate(0, 1, 0)
	for _, value := range []any{
		&model.PromotionBinding{UserID: "customer", PartnerID: "partner", CustomerLabel: "Company", CreatedAt: start},
		&model.PromotionRate{ID: "rate1", PartnerID: "partner", RateBasisPoints: 50, StartsAt: start, EndsAt: &mid},
		&model.PromotionRate{ID: "rate2", PartnerID: "partner", RateBasisPoints: 1000, StartsAt: mid},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	syncPromotionHistory(t, db)
	cases := []struct {
		status model.BillingStatus
		at     time.Time
		actual int64
		user   string
	}{
		{model.BillingStatusSettled, start, 80_000_000, "customer"},
		{model.BillingStatusSettled, mid, 2_350_000, "customer"},
		{model.BillingStatusRefunded, mid, 100_000_000, "customer"},
		{model.BillingStatusReserved, mid, 100_000_000, "customer"},
		{model.BillingStatusRunning, mid, 100_000_000, "customer"},
		{model.BillingStatusUncertain, mid, 100_000_000, "customer"},
		{model.BillingStatusSettled, start.Add(-time.Second), 100_000_000, "customer"},
		{model.BillingStatusSettled, end, 100_000_000, "customer"},
		{model.BillingStatusSettled, mid, 100_000_000, "other"},
	}
	for i, c := range cases {
		id := fmt.Sprint(i)
		if err := db.Create(&model.BillingOrder{ID: id, UserID: c.user, IdempotencyKey: id, Status: c.status, SettledAt: &c.at, ActualAmountMicrocredits: c.actual, ReservedAmountMicrocredits: 100_000_000, RefundedAmountMicrocredits: 20_000_000}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		rows, err := r.PromotionConsumption("partner", start, end)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 || rows[0].RateBasisPoints != 50 || rows[0].Microcredits != 80_000_000 || rows[1].RateBasisPoints != 1000 || rows[1].Microcredits != 2_350_000 {
			t.Fatalf("unexpected totals: %+v", rows)
		}
	}
}

func TestPromotionMixedTimezoneExactBoundary(t *testing.T) {
	r, db := promotionTestRepo(t)
	at := time.Date(2026, 10, 1, 0, 0, 0, 123456000, time.FixedZone("CST", 8*3600))
	before := at.Add(-time.Hour)
	for _, row := range []any{
		&model.PromotionBinding{UserID: "customer", PartnerID: "partner", CreatedAt: before},
		&model.PromotionRate{ID: "a", PartnerID: "partner", RateBasisPoints: 100, StartsAt: before, EndsAt: &at},
		&model.PromotionRate{ID: "b", PartnerID: "partner", RateBasisPoints: 500, StartsAt: at},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	syncPromotionHistory(t, db)
	utc := at.UTC()
	if err := db.Create(&model.BillingOrder{ID: "utc", UserID: "customer", IdempotencyKey: "utc", Status: model.BillingStatusSettled, SettledAt: &utc, ActualAmountMicrocredits: 100}).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := r.PromotionConsumption("partner", at.Add(-time.Minute), at.Add(time.Minute))
	if err != nil || len(rows) != 1 || rows[0].RateBasisPoints != 500 || rows[0].Microcredits != 100 {
		t.Fatalf("%+v %v", rows, err)
	}
}
