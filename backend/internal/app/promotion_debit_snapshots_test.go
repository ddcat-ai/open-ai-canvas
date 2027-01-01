package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestPromotionDebitAccessAndPagination(t *testing.T) {
	s := &Service{}
	admin := &model.User{Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	for _, tc := range []struct {
		actor              *model.User
		page, size, status int
	}{
		{nil, 1, 1, http.StatusUnauthorized},
		{&model.User{ID: "partner", Role: model.UserRoleUser, Status: model.UserStatusActive}, 1, 1, http.StatusForbidden},
		{&model.User{Role: model.UserRoleAdmin, Status: model.UserStatusDisabled}, 1, 1, http.StatusForbidden},
		{admin, 0, 1, 400}, {admin, 10001, 1, 400}, {admin, 1, 0, 400}, {admin, 1, 51, 400},
	} {
		_, detailErr := s.PromotionStatementDebits(t.Context(), tc.actor, "statement", tc.page, tc.size)
		_, reviewErr := s.PromotionReviewDebits(t.Context(), tc.actor, tc.page, tc.size)
		for _, err := range []error{detailErr, reviewErr} {
			var ae *AppError
			if !errors.As(err, &ae) || ae.Status != tc.status {
				t.Fatalf("error = %v, want HTTP %d", err, tc.status)
			}
		}
	}
}

func TestPromotionDebitSnapshotScopes(t *testing.T) {
	f, start, _ := promotionSettlementFixture(t)
	cutoff := start.Add(48 * time.Hour)
	const company = "1234567890abcdef1234567890abcdef"
	const private = "hidden-payer@example.invalid"
	stmt := model.PromotionStatement{ID: "direct-statement", PartnerID: "partner", Month: f.month, CutoffAt: cutoff}
	if err := f.db.Create(&stmt).Error; err != nil {
		t.Fatal(err)
	}
	add := func(id, partner, state, key string, at time.Time, status model.BillingStatus, amount int64) {
		settlementOrder(t, f, id, at, amount, func(o *model.BillingOrder) {
			o.UserID = private
			o.PromotionPartnerID, o.PromotionAttributionState, o.PromotionSubjectKey = partner, state, key
			o.Status = status
			o.ReservedAmountMicrocredits = 1
			o.ProviderRequestID = "sensitive-request"
		})
	}
	const settled = model.BillingStatusSettled
	add("a-company", "partner", "bound", "co:"+company, cutoff.Add(-time.Nanosecond), settled, 9007199254740993)
	add("b-personal", "partner", "bound", private, cutoff.Add(-time.Nanosecond), settled, 200)
	add("month-start", "partner", "bound", private, start, settled, 1)
	add("previous-month", "partner", "bound", private, start.Add(-time.Nanosecond), settled, 1)
	add("at-cutoff", "partner", "bound", private, cutoff, settled, 1)
	add("downline", "other", "bound", "co:"+company, start, settled, 1)
	add("legacy", "", "", "", start, settled, 1)
	add("unbound", "", "unbound", private, start, settled, 1)
	add("free", "partner", "bound", private, start, settled, 0)
	add("not-settled", "partner", "bound", private, start, model.BillingStatusReserved, 1)
	add("pending-reservation", "", "review", "", start, model.BillingStatusReserved, 1)
	add("review-earlier", "", "review", "co:"+private, start.AddDate(0, -1, 0), settled, 5)
	add("review-later", "other", "review", "", cutoff.AddDate(0, 1, 0), settled, 7)

	for i, id := range []string{"a-company", "b-personal", "month-start", ""} {
		page, err := f.s.PromotionStatementDebits(t.Context(), f.admin, stmt.ID, i+1, 1)
		if err != nil || page.Total != 3 {
			t.Fatalf("page %d: %+v, %v", i+1, page, err)
		}
		if id == "" {
			if page.Items == nil || len(page.Items) != 0 {
				t.Fatal("want empty page")
			}
			continue
		}
		if len(page.Items) != 1 || page.Items[0].OrderID != id {
			t.Fatalf("page %d: %+v", i+1, page)
		}
		data, err := json.Marshal(page.Items[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), private) || strings.Contains(string(data), "sensitive-request") || fields["attributionState"] != "bound" {
			t.Fatalf("wrong projection: %s", data)
		}
		if i == 0 {
			if len(fields) != 6 || fields["companyId"] != company || fields["payerType"] != "company" || fields["actualMicrocredits"] != "9007199254740993" {
				t.Fatalf("wrong company snapshot: %s", data)
			}
		} else if len(fields) != 5 || fields["payerType"] != "personal" {
			t.Fatalf("wrong personal snapshot: %s", data)
		}
	}
	for i, id := range []string{"review-later", "review-earlier"} {
		page, err := f.s.PromotionReviewDebits(t.Context(), f.admin, i+1, 1)
		if err != nil || page.Total != 2 || len(page.Items) != 1 {
			t.Fatalf("review page: %+v, %v", page, err)
		}
		row := page.Items[0]
		if row.OrderID != id || row.AttributionState != "review" || row.PayerType != "unknown" || row.CompanyID != "" {
			t.Fatalf("review snapshot: %+v", row)
		}
	}
	if _, err := f.s.PromotionStatementDebits(t.Context(), f.admin, "missing", 1, 15); err == nil {
		t.Fatal("missing statement returned data")
	}
}
