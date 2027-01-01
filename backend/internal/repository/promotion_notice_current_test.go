package repository

import (
	"encoding/json"
	"errors"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionNoticeCurrentRateBoundary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.PromotionPartner{}, &model.PromotionRate{}, &model.PromotionCapPolicy{}, &model.PromotionNoticeAcceptance{}); err != nil {
		t.Fatal(err)
	}
	parent := "parent"
	cap := int64(2000)
	boundary := time.Date(2026, 11, 5, 16, 0, 0, 0, time.UTC)
	before := boundary.Add(-time.Nanosecond)
	for _, p := range []model.PromotionPartner{{UserID: parent, Enabled: true, Level: 1, RateBasisPoints: 900}, {UserID: "child", ParentPartnerID: &parent, Enabled: true, Level: 2, RateBasisPoints: 800}} {
		if err = db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, rate := range []model.PromotionRate{{ID: "p-now", PartnerID: parent, RateBasisPoints: 200, StartsAt: boundary.Add(-time.Hour), EndsAt: &boundary}, {ID: "p-next", PartnerID: parent, RateBasisPoints: 400, StartsAt: boundary}, {ID: "c-now", PartnerID: "child", RateBasisPoints: 300, CapBasisPoints: &cap, StartsAt: boundary.Add(-time.Hour), EndsAt: &boundary}, {ID: "c-next", PartnerID: "child", RateBasisPoints: 100, CapBasisPoints: &cap, StartsAt: boundary}} {
		if err = db.Create(&rate).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := New(db)
	n, err := r.promotionNoticeAt("child", before)
	if err != nil {
		t.Fatal(err)
	}
	if n.RateBasisPoints != 200 {
		t.Fatalf("current rate %d", n.RateBasisPoints)
	}
	raw, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	json.Unmarshal(raw, &data)
	if len(data) != 5 || data["effectiveRateBasisPoints"] != float64(200) || data["role"] != "l2" {
		t.Fatal(string(raw))
	}
	for _, key := range []string{"token", "acceptedAt", "role", "effectiveRateBasisPoints", "asOf"} {
		if _, ok := data[key]; !ok {
			t.Fatal("missing", key)
		}
	}
	calls := 0
	accepted, err := r.acceptPromotionNoticeAt("child", n.Token, func() time.Time { calls++; return before })
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || accepted.AcceptedAt == nil || !accepted.AcceptedAt.Equal(before) || !accepted.asOf.Equal(before) {
		t.Fatal("acceptance uses different clock")
	}
	var ack model.PromotionNoticeAcceptance
	db.First(&ack, "partner_id = ?", "child")
	if ack.RateBasisPoints != 200 {
		t.Fatal("persisted non-effective rate")
	}
	// Replacing a not-yet-effective approval must not invalidate the current acknowledgement.
	db.Model(&model.PromotionRate{}).Where("id = ?", "c-next").Update("rate_basis_points", 150)
	still, err := r.promotionNoticeAt("child", before)
	if err != nil {
		t.Fatal(err)
	}
	if still.Token != n.Token || still.AcceptedAt == nil || still.RateBasisPoints != 200 {
		t.Fatal("future terms affected current notice")
	}
	next, err := r.promotionNoticeAt("child", boundary)
	if err != nil {
		t.Fatal(err)
	}
	if next.RateBasisPoints != 150 || next.Token == n.Token || next.AcceptedAt != nil {
		t.Fatal("boundary failed")
	}
	if _, err = r.acceptPromotionNoticeAt("child", n.Token, func() time.Time { return boundary }); !errors.Is(err, ErrPromotionConflict) {
		t.Fatal("old confirmation accepted", err)
	}
	var count int64
	db.Model(&model.PromotionNoticeAcceptance{}).Count(&count)
	if count != 1 {
		t.Fatal("rejected confirmation wrote row")
	}
	renewed, err := r.acceptPromotionNoticeAt("child", next.Token, func() time.Time { return boundary })
	if err != nil {
		t.Fatal(err)
	}
	if renewed.AcceptedAt == nil || !renewed.AcceptedAt.Equal(boundary) || renewed.RateBasisPoints != 150 {
		t.Fatal("new confirmation incorrect")
	}
}
