package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func capFixture(t *testing.T) (*promotionSimulation, time.Time, time.Time) {
	f, start, now := promotionSettlementFixture(t)
	if err := f.db.Model(&model.PromotionRate{}).Where("partner_id = ?", "partner").Update("rate_basis_points", 1000).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", true, 5000, 0, start); err != nil {
		t.Fatal(err)
	}
	return f, start, now
}
func capOrder(t *testing.T, f *promotionSimulation, id string, at time.Time, cost *int64) {
	settlementOrder(t, f, id, at, 100_000_000, func(o *model.BillingOrder) {
		o.SettledCostMicrocredits = cost
		o.Capability = "text"
		o.UnitPriceMicrocredits = 100_000_000
	})
}
func capCost(v int64) *int64 { return &v }

func TestPromotionCapUsesDiscountedSettlementNotOfficialOrSalePrice(t *testing.T) {
	for _, tc := range []struct {
		name       string
		multiplier int64
		want       string
	}{{"regular", 10000, "350000000"}, {"enterprise", 9000, "100000000"}} {
		t.Run(tc.name, func(t *testing.T) {
			f, start, now := capFixture(t)
			actual, err := creditAmount(500000, 1, tc.multiplier)
			if err != nil {
				t.Fatal(err)
			}
			settlementOrder(t, f, tc.name, start.Add(time.Hour), actual, func(order *model.BillingOrder) {
				order.UnitPriceMicrocredits = 500000
				order.MultiplierBasisPoints = tc.multiplier
				order.SettledCostMicrocredits = capCost(430000)
			})
			statement := settlementRefresh(t, f, f.month, now)
			if statement.CommissionNumerator != tc.want {
				t.Fatalf("discounted margin cap: got %s, want %s", statement.CommissionNumerator, tc.want)
			}
		})
	}
}

func TestPromotionCapSQLGroupsEachOrderBeforeSumming(t *testing.T) {
	f, start, now := capFixture(t)
	for _, c := range []struct {
		id   string
		cost *int64
	}{{"normal", capCost(60_000_000)}, {"cap", capCost(90_000_000)}, {"low", capCost(98_000_000)}, {"zero", capCost(100_000_000)}, {"loss", capCost(120_000_000)}, {"missing", nil}, {"free", capCost(0)}} {
		capOrder(t, f, c.id, start.Add(time.Hour), c.cost)
	}
	s := settlementRefresh(t, f, f.month, now)
	if s.CommissionNumerator != "260000000000" || s.NominalNumerator != "700000000000" || s.CapReductionNumerator != "340000000000" || s.PendingNumerator != "100000000000" || s.PendingOrderCount != 1 || s.CappedOrderCount != 4 {
		t.Fatalf("wrong cap totals %+v", s)
	}
	if _, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now); err == nil {
		t.Fatal("unknown cost approved")
	}
	page, err := f.s.PromotionStatementDetails(f.partner, s.ID, 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(page)
	for _, field := range []string{"settledCostMicrocredits", "grossProfitMicrocredits", "costPricing", "customerId", "actorId"} {
		if strings.Contains(string(data), `"`+field+`"`) {
			t.Fatalf("private cost field leaked: %s", field)
		}
	}
	if page.Statement.CommissionYuan != "2.60000000000" {
		t.Fatal(page.Statement.CommissionYuan)
	}
	pending, err := f.s.PromotionPendingCosts(f.admin, s.ID, 1, 20)
	if err != nil || pending.Total != 1 || pending.Items[0].OrderID != "missing" {
		t.Fatalf("pending %+v %v", pending, err)
	}
	if _, err := f.s.PromotionPendingCosts(f.partner, s.ID, 1, 20); err == nil {
		t.Fatal("partner reads pending source orders")
	}
}

func TestPromotionCapHistoricalPolicyAndBoundary(t *testing.T) {
	f, start, now := capFixture(t)
	boundary := start.Add(2*time.Hour + 123*time.Nanosecond)
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", true, 3000, 1, boundary); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", false, 3000, 1, boundary.Add(time.Hour)); err == nil {
		t.Fatal("stale version accepted")
	}
	capOrder(t, f, "before", boundary.Add(-time.Nanosecond), capCost(90_000_000))
	capOrder(t, f, "at", boundary, capCost(90_000_000))
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", false, 3000, 2, boundary.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	capOrder(t, f, "disabled", boundary.Add(2*time.Hour), nil)
	s := settlementRefresh(t, f, f.month, now)
	if s.CommissionNumerator != "180000000000" || s.PendingOrderCount != 0 {
		t.Fatalf("historical policy mismatch %+v", s)
	}
	if _, err := f.s.SavePromotionCapPolicy(f.partner, PromotionCapRequest{Enabled: true, ProfitBasisPoints: 5000, Version: 3}); err == nil {
		t.Fatal("partner edits cap")
	}
	if _, err := f.s.ReadPromotionCapPolicy(f.customer); err == nil {
		t.Fatal("customer sees cap")
	}
}

func TestPromotionCapRefundRecomputesRemainingMargin(t *testing.T) {
	f, start, now := capFixture(t)
	capOrder(t, f, "order", start.Add(time.Hour), capCost(90_000_000))
	s := settlementRefresh(t, f, f.month, now)
	approved, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "order", "refund1", "partial", 10_000_000, now)
		if err != nil || r.CommissionNumerator != "50000000000" || r.CalculationPending {
			t.Fatalf("refund %+v %v", r, err)
		}
	}
	r, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "order", "refund2", "remaining", 90_000_000, now.Add(time.Second))
	if err != nil || r.CommissionNumerator != "0" {
		t.Fatalf("over-reversed %+v %v", r, err)
	}
	unchanged := settlementRefresh(t, f, f.month, now)
	if unchanged.CommissionNumerator != s.CommissionNumerator || unchanged.Version != approved.Version {
		t.Fatal("sealed history changed")
	}
}

func TestPromotionCapMissingCostResolutionAndPendingRefund(t *testing.T) {
	f, start, now := capFixture(t)
	capOrder(t, f, "unknown", start.Add(time.Hour), nil)
	refund, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "unknown", "unknown-refund", "partial", 1_000_000, now)
	if err != nil || !refund.CalculationPending {
		t.Fatalf("unknown refund %+v %v", refund, err)
	}
	if err := f.s.ResolvePromotionCost(f.partner, "partner", PromotionCostRequest{OrderID: "unknown", Microcredits: "90000000", Reason: "invoice"}); err == nil {
		t.Fatal("partner resolves cost")
	}
	if err := f.s.repo.ResolvePromotionCost("admin", "partner", "unknown", "invoice", 90_000_000, now); err != nil {
		t.Fatal(err)
	}
	s := settlementRefresh(t, f, f.month, now)
	if s.PendingOrderCount != 0 || s.CommissionNumerator != "50000000000" || s.AdjustmentNumerator != "-5000000000" {
		t.Fatalf("resolved %+v", s)
	}
	if err := f.s.repo.ResolvePromotionCost("admin", "partner", "unknown", "overwrite", 1, now); err == nil {
		t.Fatal("known cost overwritten")
	}
	ref, _, err := f.s.repo.PromotionAdjustments("partner", f.month, 20, 0)
	if err != nil || len(ref) != 1 || ref[0].CalculationPending {
		t.Fatalf("pending not resolved %+v %v", ref, err)
	}
	if _, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now); err != nil {
		t.Fatal(err)
	}
}

func TestPromotionCapTinyAmountsAndSQLPrecisionGuard(t *testing.T) {
	f, start, now := capFixture(t)
	for i := 0; i < 1000; i++ {
		settlementOrder(t, f, time.Duration(i).String(), start.Add(time.Hour), 1, func(o *model.BillingOrder) { o.SettledCostMicrocredits = capCost(0) })
	}
	s := settlementRefresh(t, f, f.month, now)
	if s.CommissionNumerator != "1000000" {
		t.Fatal("micro amounts truncated", s.CommissionNumerator)
	}
	settlementOrder(t, f, "overflow", start.Add(time.Hour), 922337203685478, func(o *model.BillingOrder) { o.SettledCostMicrocredits = capCost(0) })
	if _, err := f.s.repo.RefreshPromotionMonth("partner", f.month, now); err == nil {
		t.Fatal("unsafe SQL integer multiplication allowed")
	}
}

func TestPromotionCapCostSnapshotsFinalUsage(t *testing.T) {
	f, _, _ := capFixture(t)
	o := f.reserve(t, "token-final", "text", "token", 1000000)
	o.InputTokenPriceMicrocredits = 1_000_000
	o.OutputTokenPriceMicrocredits = 2_000_000
	o.CostPricing = model.CreditCostPricing{Configured: true, InputTokenPriceMicrocredits: 500_000, OutputTokenPriceMicrocredits: 1_000_000}
	o.CostBillingMode = "token"
	if err := f.db.Save(o).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.ApiCallLog{ID: "usage", BillingOrderID: o.ID, Status: model.ApiCallStatusSucceeded, UsageAvailable: true, InputTokens: 1000, OutputTokens: 1000}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.repo.SettleBillingOrder(o.ID, ""); err != nil {
		t.Fatal(err)
	}
	final, err := f.s.repo.BillingOrder(o.ID)
	if err != nil || final.SettledCostMicrocredits == nil || *final.SettledCostMicrocredits != 1500 {
		t.Fatalf("final cost %+v %v", final, err)
	}
}

func TestPromotionCapCostSnapshotsFixedAudioAndRecovery(t *testing.T) {
	for _, scenario := range []string{"fixed", "audio", "recovered", "missing"} {
		t.Run(scenario, func(t *testing.T) {
			f, _, _ := capFixture(t)
			mode, capability := "fixed_request", "image"
			if scenario == "audio" {
				mode, capability = "per_second", "audio"
			}
			o := f.reserve(t, scenario, capability, mode, 10_000_000)
			o.UnitPriceMicrocredits = 2_000_000
			o.CostPricing = model.CreditCostPricing{Configured: scenario != "missing", UnitPriceMicrocredits: 500_000}
			o.CostBillingMode = mode
			o.CostQuantity = 1
			if err := f.db.Save(o).Error; err != nil {
				t.Fatal(err)
			}
			var err error
			switch scenario {
			case "audio":
				err = f.s.repo.SettleBillingOrderWithAudioDuration(o.ID, "", 2500)
			case "recovered":
				if err = f.s.repo.RefundBillingOrder(o.ID, "timeout"); err != nil {
					t.Fatal(err)
				}
				err = f.s.repo.RestoreRefundedBillingOrder(o.ID, "")
			default:
				err = f.s.repo.SettleBillingOrder(o.ID, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			final, err := f.s.repo.BillingOrder(o.ID)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing" {
				if final.SettledCostMicrocredits != nil {
					t.Fatal("unknown cost became zero")
				}
				return
			}
			want := int64(500_000)
			if scenario == "audio" {
				want = 1_500_000
			}
			if final.SettledCostMicrocredits == nil || *final.SettledCostMicrocredits != want {
				t.Fatalf("cost mismatch %+v", final)
			}
			if err := f.s.repo.SettleBillingOrder(o.ID, ""); err != nil {
				t.Fatal(err)
			}
			final, _ = f.s.repo.BillingOrder(o.ID)
			if *final.SettledCostMicrocredits != want {
				t.Fatal("repeated settlement changed cost")
			}
		})
	}
}
