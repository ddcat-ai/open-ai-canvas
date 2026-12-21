package app

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func videoSettlementFixture(t *testing.T, order model.BillingOrder) (*Service, *gorm.DB) {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.Task{}, &model.CreditAccount{}, &model.BillingOrder{}, &model.ApiCallLog{}, &model.CreditLedgerEntry{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	order.IdempotencyKey = order.ID
	order.ReservedAmountMicrocredits = order.AmountMicrocredits
	account := model.CreditAccount{UserID: order.UserID, AvailableMicrocredits: 20_000_000}
	if order.Status == model.BillingStatusRefunded {
		order.RefundedAmountMicrocredits = order.AmountMicrocredits
	} else {
		account.ReservedMicrocredits = order.AmountMicrocredits
		account.AvailableMicrocredits -= order.AmountMicrocredits
	}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}, db
}

func TestVideoSecondsSettlementPaths(t *testing.T) {
	for _, path := range []string{"normal", "restore", "manual"} {
		t.Run(path, func(t *testing.T) {
			order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", Status: model.BillingStatusRunning,
				Capability: "video", BillingMode: "per_second", MultiplierBasisPoints: 10_000, Quantity: 15, AmountMicrocredits: 990,
				VideoInputSeconds: 10, VideoInputUnitPriceMicrocredits: 54, UnitPriceMicrocredits: 90, ReferenceVideoCount: 1, ReferenceVideoBilled: true}
			order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoUnitPriceMicrocredits: 30, UnitPriceMicrocredits: 60}
			order.CostBillingMode, order.CostQuantity, order.CostVideoInputSeconds = "per_second", 5, 10
			if path == "restore" {
				order.Status = model.BillingStatusRefunded
			} else if path == "manual" {
				order.Status = model.BillingStatusUncertain
			}
			s, db := videoSettlementFixture(t, order)
			task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded,
				ResultJSON: `{"usage":{"output_video_duration":3.6,"duration":13.6}}`}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			var err error
			switch path {
			case "manual":
				_, err = s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "核对视频")
			case "restore":
				err = s.settleRecoveredBilling(&task, "provider")
			default:
				var handled bool
				handled, err = s.settleVideoProcessingBilling(task, "provider")
				if !handled && err == nil {
					err = s.SettleBilling(order.ID, "provider")
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := s.settleRecoveredBilling(&task, "provider"); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			var account model.CreditAccount
			if err := db.First(&account).Error; err != nil {
				t.Fatal(err)
			}
			cost, err := billingCreditCost(*got)
			if err != nil || cost == nil || *cost != 540 || got.CostQuantity != 4 || got.Quantity != 14 || got.ActualAmountMicrocredits != 900 || got.RefundedAmountMicrocredits != 90 || account.AvailableMicrocredits != 20_000_000-900 || account.ReservedMicrocredits != 0 {
				t.Fatalf("charged=%d quantity=%d cost quantity=%d balance=%d cost=%v err=%v", got.ActualAmountMicrocredits, got.Quantity, got.CostQuantity, account.AvailableMicrocredits, cost, err)
			}
		})
	}
}

func TestVideoUsageSettlementFromResponse(t *testing.T) {
	for _, tc := range []struct {
		name, usage           string
		wantInput, wantOutput int64
		source                string
	}{
		{"zero input", `{"input_video_tokens":0,"output_video_tokens":100,"total_tokens":100}`, 0, 100, "provider"},
		{"zero output", `{"input_video_tokens":100,"output_video_tokens":0,"total_tokens":100}`, 100, 0, "provider"},
		{"zero detail", `{"input_video_tokens":0,"output_video_tokens":0}`, 0, 0, "provider"},
		{"output only", `{"output_tokens":100,"input_tokens":900}`, 50, 100, "video_output"},
		{"video output only", `{"output_video_tokens":100}`, 50, 100, "video_output"},
		{"generic completion", `{"completion_tokens":100}`, 50, 100, "video_output"},
		{"ark completion", `{"completion_tokens":101}`, 50, 51, "video_allocated"},
		{"invalid input", `{"input_video_tokens":-1,"output_video_tokens":100,"total_tokens":200}`, 50, 50, "video_formula"},
		{"total", `{"total_tokens":101}`, 50, 51, "video_allocated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order := model.BillingOrder{ID: "order", UserID: "user", Status: model.BillingStatusRunning, Capability: "video", BillingMode: "token",
				VideoFormulaTokens: 100, VideoInputFormulaTokens: 50, ReferenceVideoBilled: true, ReferenceVideoCount: 1, MultiplierBasisPoints: 10_000,
				AmountMicrocredits: 1650, InputTokenPriceMicrocredits: 10_000_000, OutputTokenPriceMicrocredits: 20_000_000}
			s, db := videoSettlementFixture(t, order)
			log := model.ApiCallLog{ID: "log", TaskID: "task", RequestKind: "create", BillingOrderID: order.ID, Capability: "video", Status: model.ApiCallStatusSucceeded}
			if err := db.Create(&log).Error; err != nil {
				t.Fatal(err)
			}
			poll := model.ApiCallLog{TaskID: log.TaskID, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded}
			if tc.name == "ark completion" {
				poll.Path = "/api/v3/contents/generations/tasks/task"
			}
			s.EnrichAPICallLog(&poll, []byte(`{"status":"succeeded","usage":`+tc.usage+`}`))
			if merged, err := s.mergeAsyncMediaAPICallLog(poll); !merged || err != nil {
				t.Fatalf("merged=%v err=%v", merged, err)
			}
			if err := s.SettleBilling(order.ID, "provider"); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.InputTokens != tc.wantInput || got.OutputTokens != tc.wantOutput || got.UsageSource != tc.source || got.ActualAmountMicrocredits != tc.wantInput*10+tc.wantOutput*20 {
				t.Fatalf("input=%d output=%d source=%q charge=%d", got.InputTokens, got.OutputTokens, got.UsageSource, got.ActualAmountMicrocredits)
			}
		})
	}
}

func TestVideoInputCostWithUnbilledReference(t *testing.T) {
	for _, path := range []string{"normal", "restore", "free"} {
		t.Run(path, func(t *testing.T) {
			order := model.BillingOrder{ID: "order", UserID: "user", Status: model.BillingStatusRunning, Capability: "video", BillingMode: "token",
				VideoFormulaTokens: 108_000, ReferenceVideoCount: 1, MultiplierBasisPoints: 10_000, AmountMicrocredits: 1_188_000, OutputTokenPriceMicrocredits: 10_000_000}
			if path == "restore" {
				order.Status = model.BillingStatusRefunded
			}
			if path == "free" {
				order.AmountMicrocredits, order.OutputTokenPriceMicrocredits = 0, 0
			}
			order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoOutputTokenPriceMicrocredits: 12_000_000, OutputTokenPriceMicrocredits: 6_000_000}
			order.CostBillingMode, order.CostVideoFormulaTokens, order.CostVideoInputFormulaTokens = "token", 432_000, 324_000
			s, db := videoSettlementFixture(t, order)
			log := model.ApiCallLog{ID: "log", BillingOrderID: order.ID, UserID: order.UserID, Capability: "video", Billable: true, Status: model.ApiCallStatusSucceeded}
			s.EnrichAPICallLog(&log, []byte(`{"status":"succeeded","usage":{"input_video_tokens":200000,"output_video_tokens":200000}}`))
			if err := db.Create(&log).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.settleRecoveredBilling(&model.Task{BillingOrderID: order.ID}, "provider"); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantRevenue := order.VideoFormulaTokens * order.OutputTokenPriceMicrocredits / 1_000_000
			if got.InputTokens != 0 || got.ActualAmountMicrocredits != wantRevenue || got.CostVideoInputTokens != 200_000 || got.CostVideoOutputTokens != 200_000 || got.CostVideoUsageSource != "provider" {
				t.Fatalf("input=%d charge=%d", got.InputTokens, got.ActualAmountMicrocredits)
			}
			records, err := s.analyticsFinancialRecords([]model.ApiCallLog{log})
			if err != nil {
				t.Fatal(err)
			}
			var totals AnalyticsFinance
			totals.add(records[log.ID])
			if totals.CostMicrocredits != 3_600_000 || totals.ProfitMicrocredits == nil || *totals.ProfitMicrocredits != wantRevenue-3_600_000 {
				t.Fatalf("cost=%d revenue=%d profit=%v", totals.CostMicrocredits, totals.RevenueMicrocredits, totals.ProfitMicrocredits)
			}
		})
	}
}

func TestVideoSecondsSettlementRestoreLimit(t *testing.T) {
	order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", Status: model.BillingStatusRefunded,
		Capability: "video", BillingMode: "per_second", MultiplierBasisPoints: 10_000, Quantity: 15, AmountMicrocredits: 990,
		ChargeLimitMicrocredits: 990, VideoInputSeconds: 10, VideoInputUnitPriceMicrocredits: 54, UnitPriceMicrocredits: 90}
	s, db := videoSettlementFixture(t, order)
	task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded,
		ResultJSON: `{"usage":{"output_video_duration":5.1}}`}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.settleRecoveredBilling(&task, "provider"); err == nil {
		t.Fatal("restored over authorization limit")
	}
	got, err := s.repo.BillingOrder(order.ID)
	if err != nil || got.Status != model.BillingStatusRefunded {
		t.Fatalf("unexpected order %v err=%v", got, err)
	}
	var count int64
	if err := db.Model(&model.CreditLedgerEntry{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("ledger count=%d err=%v", count, err)
	}
}
