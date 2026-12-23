package repository

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestSplitVideoTokenBilling(t *testing.T) {
	for _, tc := range []struct {
		name, kind              string
		input, output           int64
		wantIn, wantOut, amount int64
		source                  string
	}{
		{"provider detail", model.VideoTokensDetail, 40, 25, 40, 25, 1800, "provider"},
		{"zero input", model.VideoTokensDetail, 0, 100, 0, 100, 4000, "provider"},
		{"aggregate", model.VideoTokensTotal, 0, 200, 150, 50, 5000, "video_allocated"},
		{"output", model.VideoTokensOutput, 0, 100, 75, 100, 5500, "video_output"},
		{"formula", "", 0, 0, 75, 25, 2500, "video_formula"},
	} {
		for _, restore := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				repo, db := newRefundedBillingRecoveryRepository(t)
				order := model.BillingOrder{ID: "order", UserID: "user", IdempotencyKey: "order", Capability: "video", BillingMode: "token", Status: model.BillingStatusRunning,
					VideoFormulaTokens: 100, VideoInputFormulaTokens: 75, ReferenceVideoBilled: true, ReferenceVideoCount: 1,
					InputTokenPriceMicrocredits: 10_000_000, OutputTokenPriceMicrocredits: 20_000_000,
					Quantity: 110, MultiplierBasisPoints: 20_000, AmountMicrocredits: 2200, ReservedAmountMicrocredits: 2200}
				account := model.CreditAccount{UserID: "user", AvailableMicrocredits: 7800, ReservedMicrocredits: 2200}
				settle := repo.SettleBillingOrder
				if restore {
					settle = repo.RestoreRefundedBillingOrder
					order.Status = model.BillingStatusRefunded
					order.RefundedAmountMicrocredits = 2200
					account.AvailableMicrocredits = 10000
					account.ReservedMicrocredits = 0
				}
				if err := db.Create(&account).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Create(&order).Error; err != nil {
					t.Fatal(err)
				}
				if tc.output > 0 {
					log := model.ApiCallLog{ID: "log", UserID: order.UserID, Capability: order.Capability, BillingOrderID: order.ID, Status: model.ApiCallStatusSucceeded, UsageAvailable: true, InputTokens: tc.input, OutputTokens: tc.output}
					log.VideoTokenKind = tc.kind
					if err := db.Create(&log).Error; err != nil {
						t.Fatal(err)
					}
				}
				for range 2 {
					if err := settle(order.ID, "id"); err != nil {
						t.Fatal(err)
					}
				}
				if err := db.First(&order).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.First(&account).Error; err != nil {
					t.Fatal(err)
				}
				if order.ActualAmountMicrocredits != tc.amount || order.InputTokens != tc.wantIn || order.OutputTokens != tc.wantOut || order.UsageSource != tc.source || account.AvailableMicrocredits != 10000-tc.amount || account.ReservedMicrocredits != 0 {
					t.Fatalf("restore=%v amount=%d tokens=%d/%d source=%s balance=%d", restore, order.ActualAmountMicrocredits, order.InputTokens, order.OutputTokens, order.UsageSource, account.AvailableMicrocredits)
				}
			})
		}
	}
}

func TestVideoSecondsSettlementKeepsReferencePrice(t *testing.T) {
	repo, db := newRefundedBillingRecoveryRepository(t)
	order := model.BillingOrder{ID: "o", UserID: "user", IdempotencyKey: "o", Capability: "video", BillingMode: "per_second", Status: model.BillingStatusRunning,
		Quantity: 15, VideoInputSeconds: 10, ReferenceVideoMillis: 10000, ReferenceVideoCount: 1, ReferenceVideoBilled: true,
		UnitPriceMicrocredits: 90, VideoInputUnitPriceMicrocredits: 54, MultiplierBasisPoints: 10000, AmountMicrocredits: 990, ReservedAmountMicrocredits: 990}
	order.CostBillingMode = "per_second"
	order.CostQuantity = 5
	order.CostVideoInputSeconds = 10
	account := model.CreditAccount{UserID: "user", AvailableMicrocredits: 1010, ReservedMicrocredits: 990}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrderWithAudioDuration(order.ID, "id", 4000); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&account).Error; err != nil {
		t.Fatal(err)
	}
	if order.ActualAmountMicrocredits != 900 || order.CostQuantity != 4 || order.CostVideoInputSeconds != 10 || order.Quantity != 14 || account.AvailableMicrocredits != 1100 || account.ReservedMicrocredits != 0 {
		t.Fatalf("settled order=%+v balance=%+v", order, account)
	}
}
