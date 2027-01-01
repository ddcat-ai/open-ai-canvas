package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type promotionSimulation struct {
	s                        *Service
	db                       *gorm.DB
	admin, partner, customer *model.User
	month                    string
}

func newPromotionSimulation(t *testing.T) *promotionSimulation {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "promotion.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}, &model.ApiCallLog{}, &model.PromotionPartner{}, &model.PromotionRate{}, &model.PromotionBinding{}, &model.PromotionBindingHistory{}, &model.PromotionInvitation{}, &model.PromotionAudit{}); err != nil {
		t.Fatal(err)
	}
	f := &promotionSimulation{s: &Service{repo: repository.New(db)}, db: db, month: time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01")}
	f.admin = &model.User{ID: "admin", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	f.partner = &model.User{ID: "partner", Username: "partner", Role: model.UserRoleUser, Status: model.UserStatusActive}
	f.customer = &model.User{ID: "customer", Username: "customer", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{f.admin, f.partner, f.customer} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"customer", "partner"} {
		if err := db.Create(&model.CreditAccount{UserID: id, AvailableMicrocredits: 100_000_000_000}).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.configure(t, true, 500, 0)
	if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "partner", UserID: "customer", CustomerLabel: "Simulation company"}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *promotionSimulation) configure(t *testing.T, enabled bool, rate, version int64) {
	t.Helper()
	if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "partner", Enabled: enabled, RateBasisPoints: rate, Version: version}); err != nil {
		t.Fatal(err)
	}
}

func (f *promotionSimulation) reserve(t *testing.T, id, capability, mode string, amount int64) *model.BillingOrder {
	t.Helper()
	o := &model.BillingOrder{ID: id, UserID: "customer", IdempotencyKey: id, Capability: capability, BillingMode: mode, AmountMicrocredits: amount, MultiplierBasisPoints: 10000, Quantity: 1, Status: model.BillingStatusReserved}
	if err := f.s.repo.ReserveBillingOrder(o); err != nil {
		t.Fatal(err)
	}
	return o
}

func (f *promotionSimulation) preview(t *testing.T, credits, yuan string, orders int64) *PromotionPreview {
	t.Helper()
	p, err := f.s.PromotionMonthPreview(f.admin, "partner", f.month)
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	for _, row := range p.Items {
		count += row.OrderCount
	}
	if p.ConsumptionMicrocredits != credits || p.CommissionYuan != yuan || count != orders || p.Payable || p.Status != "preview" {
		t.Fatalf("got %+v (%d orders), want %s microcredits, %s yuan, %d orders", p, count, credits, yuan, orders)
	}
	return p
}

func (f *promotionSimulation) account(t *testing.T, id string) model.CreditAccount {
	t.Helper()
	var a model.CreditAccount
	if err := f.db.First(&a, "user_id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPromotionSimulationBillingLifecycle(t *testing.T) {
	t.Run("late_success_after_failure_refund_counted_once", func(t *testing.T) {
		f := newPromotionSimulation(t)
		before := f.account(t, "customer")
		f.reserve(t, "late", "image", "per_call", 100_000_000)
		if err := f.s.repo.RefundBillingOrder("late", "timeout"); err != nil {
			t.Fatal(err)
		}
		f.preview(t, "0", "0.00000000000", 0)
		for range 2 {
			if err := f.s.repo.RestoreRefundedBillingOrder("late", "late-provider-result"); err != nil {
				t.Fatal(err)
			}
		}
		f.preview(t, "100000000", "0.50000000000", 1)
		after := f.account(t, "customer")
		if before.AvailableMicrocredits-after.AvailableMicrocredits != 100_000_000 || after.ReservedMicrocredits != 0 {
			t.Fatalf("recovery balance: %+v", after)
		}
	})
	t.Run("reserve_running_uncertain_failure_and_duplicate_refund", func(t *testing.T) {
		f := newPromotionSimulation(t)
		before := f.account(t, "customer")
		f.reserve(t, "failure", "image", "per_call", 100_000_000)
		f.preview(t, "0", "0.00000000000", 0)
		if err := f.s.repo.MarkBillingRunning("failure"); err != nil {
			t.Fatal(err)
		}
		f.preview(t, "0", "0.00000000000", 0)
		if err := f.s.repo.MarkBillingUncertain("failure", "simulation timeout"); err != nil {
			t.Fatal(err)
		}
		f.preview(t, "0", "0.00000000000", 0)
		for range 2 {
			if err := f.s.repo.RefundBillingOrder("failure", "simulation failure"); err != nil {
				t.Fatal(err)
			}
		}
		f.preview(t, "0", "0.00000000000", 0)
		after := f.account(t, "customer")
		if after.AvailableMicrocredits != before.AvailableMicrocredits || after.ReservedMicrocredits != 0 {
			t.Fatalf("refund balance: %+v", after)
		}
		var count int64
		if err := f.db.Model(&model.CreditLedgerEntry{}).Where("type = ?", model.CreditLedgerRefund).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("duplicate refund: %d %v", count, err)
		}
	})
	for _, tc := range []struct {
		name, capability, mode                    string
		reserve, actual, tokens, unit, multiplier int64
		yuan                                      string
	}{
		{"image_fixed", "image", "per_call", 100_000_000, 100_000_000, 0, 0, 10000, "0.50000000000"},
		{"video_seconds", "video", "per_second", 50_000_000, 50_000_000, 0, 0, 10000, "0.25000000000"},
		{"text_token_refund_difference", "text", "token", 100_000_000, 80_000_000, 80_000_000, 0, 10000, "0.40000000000"},
		{"text_token_supplement", "text", "token", 10_000_000, 25_000_000, 25_000_000, 0, 10000, "0.12500000000"},
		{"audio_measured_seconds", "audio", "per_second", 12_000_000, 6_000_000, 0, 2_000_000, 10000, "0.03000000000"},
		{"discount_before_commission", "text", "token", 100_000_000, 80_000_000, 100_000_000, 0, 8000, "0.40000000000"},
		{"zero_cost", "image", "per_call", 0, 0, 0, 0, 10000, "0.00000000000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPromotionSimulation(t)
			before := f.account(t, "customer")
			f.reserve(t, "success", tc.capability, tc.mode, tc.reserve)
			if err := f.db.Model(&model.BillingOrder{}).Where("id = ?", "success").Updates(map[string]any{"output_token_price_microcredits": 1_000_000, "unit_price_microcredits": tc.unit, "multiplier_basis_points": tc.multiplier}).Error; err != nil {
				t.Fatal(err)
			}
			if tc.tokens > 0 {
				if err := f.db.Create(&model.ApiCallLog{ID: "usage", BillingOrderID: "success", Status: model.ApiCallStatusSucceeded, UsageAvailable: true, Billable: true, RequestKind: "generate", OutputTokens: tc.tokens}).Error; err != nil {
					t.Fatal(err)
				}
			}
			f.preview(t, "0", "0.00000000000", 0)
			for range 2 {
				var err error
				if tc.capability == "audio" {
					err = f.s.repo.SettleBillingOrderWithAudioDuration("success", "simulation", 2100)
				} else {
					err = f.s.repo.SettleBillingOrder("success", "simulation")
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			count := int64(1)
			if tc.actual == 0 {
				count = 0
			}
			f.preview(t, fmt.Sprint(tc.actual), tc.yuan, count)
			after := f.account(t, "customer")
			if before.AvailableMicrocredits-after.AvailableMicrocredits != tc.actual || after.ReservedMicrocredits != 0 {
				t.Fatalf("actual charge mismatch: %+v", after)
			}
			if err := f.s.repo.RefundBillingOrder("success", "post-settlement not supported"); err == nil {
				t.Fatal("settled refund unexpectedly supported")
			}
			f.preview(t, fmt.Sprint(tc.actual), tc.yuan, count)
		})
	}
}

func TestPromotionSimulationTinyCallsAndReadOnlyPreview(t *testing.T) {
	f := newPromotionSimulation(t)
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("tiny-%d", i)
		f.reserve(t, id, "text", "per_call", 3000)
		if err := f.s.repo.SettleBillingOrder(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	accounts := []model.CreditAccount{f.account(t, "customer"), f.account(t, "partner")}
	var audits, ledger int64
	if err := f.db.Model(&model.PromotionAudit{}).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.CreditLedgerEntry{}).Count(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	for range 10 {
		f.preview(t, "3000000", "0.01500000000", 1000)
	}
	if !reflect.DeepEqual(accounts, []model.CreditAccount{f.account(t, "customer"), f.account(t, "partner")}) {
		t.Fatal("preview changed balances")
	}
	var auditsAfter, ledgerAfter int64
	if err := f.db.Model(&model.PromotionAudit{}).Count(&auditsAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.CreditLedgerEntry{}).Count(&ledgerAfter).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 2 || auditsAfter != audits || ledgerAfter != ledger {
		t.Fatal("preview wrote ledger or per-call promotion audit")
	}
	for _, check := range []struct {
		model any
		want  int64
	}{
		{&model.PromotionPartner{}, 1}, {&model.PromotionRate{}, 1},
		{&model.PromotionBinding{}, 1}, {&model.PromotionAudit{}, 2},
		{&model.BillingOrder{}, 1000}, {&model.CreditLedgerEntry{}, 2000},
	} {
		var count int64
		if err := f.db.Model(check.model).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != check.want {
			t.Fatalf("%T count=%d want=%d", check.model, count, check.want)
		}
	}
}

func TestPromotionPrivatePartnerPolicy(t *testing.T) {
	t.Run("raw_relationship_is_admin_only", func(t *testing.T) {
		f := newPromotionSimulation(t)
		rows, err := f.s.PromotionCustomers(f.admin, "partner")
		if err != nil || len(rows) != 1 || rows[0].UserID != "customer" {
			t.Fatalf("admin binding read: %+v %v", rows, err)
		}
		for _, actor := range []*model.User{nil, f.customer, f.partner} {
			for _, id := range []string{"partner", "customer"} {
				rows, err := f.s.PromotionCustomers(actor, id)
				if err == nil || len(rows) != 0 {
					t.Fatalf("non-admin binding read: %+v %v", rows, err)
				}
			}
		}
	})
	t.Run("disabled_partner_cannot_become_customer", func(t *testing.T) {
		f := newPromotionSimulation(t)
		f.configure(t, false, 500, 1)
		if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "admin", Enabled: true, RateBasisPoints: 100}); err != nil {
			t.Fatal(err)
		}
		if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "admin", UserID: "partner", CustomerLabel: "disabled partner"}); err == nil {
			t.Fatal("disabled partner became customer")
		}
		f.configure(t, true, 500, 2)
		rows, err := f.s.PromotionCustomers(f.admin, "partner")
		if err != nil || len(rows) != 1 || rows[0].UserID != "customer" {
			t.Fatalf("disabling changed ownership: %+v %v", rows, err)
		}
	})
	t.Run("customer_cannot_acquire_any_partner_status", func(t *testing.T) {
		f := newPromotionSimulation(t)
		for _, enabled := range []bool{false, true} {
			if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "customer", Enabled: enabled, RateBasisPoints: 100}); err == nil {
				t.Fatalf("customer acquired partner status enabled=%t", enabled)
			}
		}
	})
	t.Run("partner_receives_only_own_customer_earnings", func(t *testing.T) {
		f := newPromotionSimulation(t)
		f.reserve(t, "earnings", "image", "per_call", 100_000_000)
		if err := f.s.repo.SettleBillingOrder("earnings", ""); err != nil {
			t.Fatal(err)
		}
		p, err := f.s.PromotionMonthPreview(f.partner, "partner", f.month)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Items) != 1 || p.Items[0].CustomerLabel != "Simulation company" || p.Items[0].CommissionYuan != "0.50000000000" {
			t.Fatalf("earnings: %+v", p)
		}
		raw, err := json.Marshal(p.Items[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if len(fields) != 5 {
			t.Fatalf("unexpected fields: %s", raw)
		}
		for _, key := range []string{"customerLabel", "rateBasisPoints", "microcredits", "orderCount", "commissionYuan"} {
			if _, exists := fields[key]; !exists {
				t.Fatalf("missing %s: %s", key, raw)
			}
		}
		for _, id := range []string{"customer", "partner"} {
			if result, err := f.s.PromotionMonthPreview(f.customer, id, f.month); err == nil || result != nil {
				t.Fatalf("customer sees attribution or commission: %+v %v", result, err)
			}
		}
	})
}

func TestPromotionSimulationHistoricalRatesAndDisabledGap(t *testing.T) {
	f := newPromotionSimulation(t)
	settle := func(id string) {
		f.reserve(t, id, "image", "per_call", 100_000_000)
		if err := f.s.repo.SettleBillingOrder(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	settle("old-5-percent")
	f.configure(t, true, 50, 1)
	settle("new-half-percent")
	f.preview(t, "200000000", "0.55000000000", 2)
	f.configure(t, false, 50, 2)
	settle("disabled-gap")
	f.preview(t, "200000000", "0.55000000000", 2)
	if _, err := f.s.PromotionMonthPreview(f.partner, "partner", f.month); err == nil {
		t.Fatal("disabled partner reads preview")
	}
	f.configure(t, true, 1000, 3)
	settle("reenabled-10-percent")
	f.preview(t, "300000000", "1.55000000000", 3)
	if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "partner", Enabled: true, RateBasisPoints: 100, Version: 1}); err == nil {
		t.Fatal("stale update accepted")
	}
	f.preview(t, "300000000", "1.55000000000", 3)
}

func TestPromotionSimulationMonthAndBindingBoundaries(t *testing.T) {
	f := newPromotionSimulation(t)
	start, end, err := promotionMonthBounds(f.month)
	if err != nil {
		t.Fatal(err)
	}
	bound := start.Add(time.Hour)
	if err := f.db.Model(&model.PromotionRate{}).Where("partner_id = ?", "partner").Update("starts_at", start.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.PromotionBinding{}).Where("user_id = ?", "customer").Update("created_at", bound).Error; err != nil {
		t.Fatal(err)
	}
	syncPromotionHistory(t, f.db)
	for i, at := range []time.Time{start.Add(-time.Nanosecond), start, bound.Add(-time.Nanosecond), bound, end.Add(-time.Nanosecond), end} {
		if i%2 == 0 {
			at = at.In(time.FixedZone("CST", 8*3600))
		}
		id := fmt.Sprint(i)
		if err := f.db.Create(&model.BillingOrder{ID: id, UserID: "customer", IdempotencyKey: id, Status: model.BillingStatusSettled, ActualAmountMicrocredits: 100_000_000, SettledAt: &at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.preview(t, "200000000", "1.00000000000", 2)
}

func TestPromotionSimulationPermissionsAndOwnership(t *testing.T) {
	f := newPromotionSimulation(t)
	t.Run("customer_denied", func(t *testing.T) {
		allowed, err := f.s.PromotionAccess(f.customer)
		if err != nil || allowed {
			t.Fatalf("%v %v", allowed, err)
		}
		if _, err := f.s.PromotionMonthPreview(f.customer, "customer", f.month); err == nil {
			t.Fatal("customer read")
		}
		if _, err := f.s.AdminPromotionPartners(f.customer); err == nil {
			t.Fatal("customer admin list")
		}
		if err := f.s.BindPromotionCustomer(f.customer, PromotionBindingRequest{PartnerID: "partner", UserID: "admin", CustomerLabel: "hijack"}); err == nil {
			t.Fatal("customer bind")
		}
	})
	t.Run("partner_own_scope_only", func(t *testing.T) {
		if _, err := f.s.PromotionMonthPreview(f.partner, "partner", f.month); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.PromotionMonthPreview(f.partner, "admin", f.month); err == nil {
			t.Fatal("cross partner preview")
		}
		if _, err := f.s.PromotionCustomers(f.partner, "admin"); err == nil {
			t.Fatal("cross partner customers")
		}
		if err := f.s.ConfigurePromotionPartner(f.partner, PromotionPartnerRequest{UserID: "partner", Enabled: true, RateBasisPoints: 10000, Version: 1}); err == nil {
			t.Fatal("self raised rate")
		}
	})
	t.Run("self_duplicate_and_multilevel_rejected", func(t *testing.T) {
		for _, req := range []PromotionBindingRequest{
			{PartnerID: "partner", UserID: "partner", CustomerLabel: "self"},
			{PartnerID: "partner", UserID: "customer", CustomerLabel: "duplicate"},
		} {
			if err := f.s.BindPromotionCustomer(f.admin, req); err == nil {
				t.Fatalf("allowed %+v", req)
			}
		}
		if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "customer", Enabled: true, RateBasisPoints: 500}); err == nil {
			t.Fatal("customer became partner")
		}
		if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "admin", Enabled: true, RateBasisPoints: 500}); err != nil {
			t.Fatal(err)
		}
		if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "admin", UserID: "partner", CustomerLabel: "chain"}); err == nil {
			t.Fatal("multilevel allowed")
		}
		if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "admin", UserID: "customer", CustomerLabel: "steal"}); err == nil {
			t.Fatal("ownership reassigned")
		}
	})
	t.Run("preview_minimizes_customer_data", func(t *testing.T) {
		f.reserve(t, "private", "image", "per_call", 100_000_000)
		if err := f.s.repo.SettleBillingOrder("private", ""); err != nil {
			t.Fatal(err)
		}
		p := f.preview(t, "100000000", "0.50000000000", 1)
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"userId", "customerId", "email", "prompt", "password", "resourceUrl"} {
			if strings.Contains(string(raw), `"`+field+`"`) {
				t.Fatalf("leaked %s", field)
			}
		}
	})
}
