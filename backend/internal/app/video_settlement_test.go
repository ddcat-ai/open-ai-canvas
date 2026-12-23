package app

import (
	"strings"
	"testing"
	"time"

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
	seedVideoSettlement(t, db, order)
	return &Service{repo: repository.New(db)}, db
}

func seedVideoSettlement(t *testing.T, db *gorm.DB, order model.BillingOrder) {
	t.Helper()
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
}

func TestVideoTokenLegacyCombinedPrice(t *testing.T) {
	order := model.BillingOrder{ID: "old", UserID: "user", TaskID: "task", Capability: "video", BillingMode: "token",
		ReferenceVideoCount: 1, ReferenceVideoBilled: true, VideoFormulaTokens: 400000, OutputTokenPriceMicrocredits: 10000000,
		AmountMicrocredits: 4400000, Quantity: 440000, MultiplierBasisPoints: 10000}
	order.CostBillingMode, order.CostVideoFormulaTokens = "token", 400000
	order.CostPricing = model.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 6000000, ReferenceVideoOutputTokenPriceMicrocredits: 6000000}
	task := model.Task{ID: "task", UserID: "user", Type: "canvas_video"}
	for _, tc := range []struct {
		name, usage string
		total       int64
	}{
		{"detail", `{"input_video_tokens":200000,"output_video_tokens":100000,"total_tokens":300000}`, 300000},
		{"partial", `{"input_video_tokens":200000,"total_tokens":300000}`, 300000},
		{"only-input", `{"input_video_tokens":200000,"output_video_tokens":0}`, 200000},
		{"zero", `{"input_video_tokens":0,"output_video_tokens":0}`, 0},
		{"total", `{"total_tokens":300000}`, 300000},
		{"formula", "", 400000},
	} {
		t.Run(tc.name+"/channel", func(t *testing.T) { checkVideoSettlementPaths(t, order, task, tc.usage, 10*tc.total, 6*tc.total) })
		t.Run(tc.name+"/unified", func(t *testing.T) {
			// 旧统一价只有合计快照，参考视频信息仅保存在原任务中。
			unified, original := order, task
			unified.ReferenceVideoCount, unified.ReferenceVideoBilled = 0, false
			original.LogicalModelID = "logical"
			original.InputJSON = `{"mode":"video","referenceVideos":[{"storageKey":"resource:ref"}]}`
			checkVideoSettlementPaths(t, unified, original, tc.usage, 10*tc.total, 6*tc.total)
		})
	}
	order.ReferenceVideoCount, order.ReferenceVideoBilled = 0, false
	task.LogicalModelID = "logical"
	for name, input := range map[string]string{
		"no-reference": `{"mode":"video"}`,
		"processing":   `{"metadata":{"videoProcessing":true},"referenceVideos":[{"storageKey":"resource:source"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			task.InputJSON = input
			checkVideoSettlementPaths(t, order, task, `{"input_video_tokens":200000,"output_video_tokens":100000}`, 1000000, 600000)
		})
	}
}

func TestVideoLegacyCombinedTokenCost(t *testing.T) {
	for _, sale := range []string{"fixed_request", "per_second", "unbilled-reference"} {
		t.Run(sale, func(t *testing.T) {
			order := model.BillingOrder{ID: "old", UserID: "user", TaskID: "task", Capability: "video", BillingMode: sale,
				UnitPriceMicrocredits: 5_000_000, AmountMicrocredits: 5_000_000, Quantity: 1, MultiplierBasisPoints: 10_000}
			order.CostBillingMode, order.CostVideoFormulaTokens = "token", 400_000
			order.CostPricing = model.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 6_000_000}
			task := model.Task{ID: "task", UserID: "user", Type: "canvas_video", LogicalModelID: "logical",
				InputJSON: `{"mode":"video","referenceVideos":[{"storageKey":"resource:ref"}]}`}
			charge := int64(5_000_000)
			if sale == "unbilled-reference" {
				task.LogicalModelID = ""
				order.BillingMode, order.PriceTierID, order.ReferenceVideoCount = "token", "channel-tier", 1
				order.UnitPriceMicrocredits, order.OutputTokenPriceMicrocredits = 0, 10_000_000
				order.VideoFormulaTokens, order.Quantity, order.AmountMicrocredits = 100_000, 110_000, 1_100_000
				charge = 1_000_000
			}
			for _, tc := range []struct {
				name, usage string
				cost        int64
			}{
				{"detail", `{"input_video_tokens":200000,"output_video_tokens":100000}`, 1_800_000},
				{"total", `{"total_tokens":300000}`, 1_800_000},
				{"input-only", `{"input_video_tokens":200000,"output_video_tokens":0}`, 1_200_000},
				{"zero", `{"input_video_tokens":0,"output_video_tokens":0}`, 0},
				{"missing", "", 2_400_000},
			} {
				t.Run(tc.name, func(t *testing.T) {
					checkVideoSettlementPaths(t, order, task, tc.usage, charge, tc.cost)
				})
			}
		})
	}
}

func TestVideoLegacyAndSplitTokenSnapshotsAreIndependent(t *testing.T) {
	task := model.Task{ID: "task", UserID: "user", Type: "canvas_video"}
	const usage = `{"input_video_tokens":10,"output_video_tokens":30}`
	t.Run("old-sale-new-cost", func(t *testing.T) {
		order := videoPollOrder()
		order.TaskID, order.VideoInputFormulaTokens, order.InputTokenPriceMicrocredits = task.ID, 0, 0
		checkVideoSettlementPaths(t, order, task, usage, 800, 310)
	})
	t.Run("new-sale-old-cost", func(t *testing.T) {
		order := videoPollOrder()
		order.TaskID, order.CostVideoInputFormulaTokens = task.ID, 0
		checkVideoSettlementPaths(t, order, task, usage, 700, 360)
	})
}

func TestVideoManualUsageRequiresFinalReceipt(t *testing.T) {
	for _, status := range []string{"queued", "PROCESSING", "running", "task_status_processing", "cancelled", "failed", "succeeded", "done", ""} {
		t.Run(status, func(t *testing.T) {
			s, order, root := videoUsagePollFixture(t)
			root.ProviderStatus, root.UsageAvailable, root.OutputTokens = status, true, 12
			if err := s.repo.Save(&root); err != nil {
				t.Fatal(err)
			}
			// 旧日志没有分项类型。旧订单的上游合计由原来的输出价结算。
			order.VideoInputFormulaTokens, order.CostVideoInputFormulaTokens, order.InputTokenPriceMicrocredits = 0, 0, 0
			order.Status = model.BillingStatusUncertain
			if err := s.repo.Save(&order); err != nil {
				t.Fatal(err)
			}
			got, err := s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "核对成功回执")
			if err != nil {
				t.Fatal(err)
			}
			want := int64(100)
			if status == "succeeded" || status == "done" || status == "" {
				want = 12
			}
			if got.ActualAmountMicrocredits != want*20 || got.CostVideoOutputTokens != want {
				t.Fatalf("charge=%d cost tokens=%d want tokens=%d", got.ActualAmountMicrocredits, got.CostVideoOutputTokens, want)
			}
		})
	}
}

func TestVideoFinalUsageSkipsNewerProcessingReceipt(t *testing.T) {
	s, order, root := videoUsagePollFixture(t)
	root.UsageAvailable, root.OutputTokens, root.ProviderStatus = true, 30, "succeeded"
	root.VideoTokenKind, root.InputTokens = model.VideoTokensDetail, 10
	if err := s.repo.Save(&root); err != nil {
		t.Fatal(err)
	}
	root.ID, root.ProviderStatus, root.OutputTokens = "later", "processing", 999
	root.CreatedAt = root.CreatedAt.Add(time.Second)
	if err := s.repo.Save(&root); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"create", "poll"} {
		root.ID, root.RequestKind, root.ProviderStatus = "no-status-"+kind, kind, ""
		root.CreatedAt = root.CreatedAt.Add(time.Second)
		if err := s.repo.Save(&root); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SettleBilling(order.ID, "upstream"); err != nil {
		t.Fatal(err)
	}
	got, err := s.repo.BillingOrder(order.ID)
	if err != nil || got.ActualAmountMicrocredits != 700 || got.CostVideoInputTokens != 10 || got.CostVideoOutputTokens != 30 {
		t.Fatalf("settled from wrong receipt: %+v err=%v", got, err)
	}
}

func TestVideoSecondsLegacySnapshotSettlement(t *testing.T) {
	// 迁移前的按秒订单已把 10 秒参考和 5 秒生成合并到售价与成本数量。
	order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", Capability: "video",
		BillingMode: "per_second", MultiplierBasisPoints: 10_000, Quantity: 15, AmountMicrocredits: 810,
		ReferenceVideoCount: 1, ReferenceVideoMillis: 10000, ReferenceVideoBilled: true, UnitPriceMicrocredits: 54}
	order.CostBillingMode, order.CostQuantity = "per_second", 15
	order.CostPricing = model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 30, ReferenceVideoUnitPriceMicrocredits: 30}
	task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", ResultJSON: `{"usage":{"output_video_duration":5}}`}
	checkVideoSettlementPaths(t, order, task, "", 810, 450)
}

func TestVideoSecondsSettlementPaths(t *testing.T) {
	for _, path := range []string{"normal", "restore", "manual", "unbilled-normal", "unbilled-restore", "unbilled-manual", "unbilled-missing"} {
		t.Run(path, func(t *testing.T) {
			order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", Status: model.BillingStatusRunning,
				Capability: "video", BillingMode: "per_second", MultiplierBasisPoints: 10_000, Quantity: 15, AmountMicrocredits: 990,
				VideoInputSeconds: 10, VideoInputUnitPriceMicrocredits: 54, UnitPriceMicrocredits: 90, ReferenceVideoCount: 1, ReferenceVideoBilled: true}
			order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoUnitPriceMicrocredits: 30, UnitPriceMicrocredits: 60}
			order.CostBillingMode, order.CostQuantity, order.CostVideoInputSeconds = "per_second", 5, 10
			wantQuantity, wantCharge, wantRefund, wantCostSeconds := int64(14), int64(900), int64(90), int64(4)
			if strings.HasPrefix(path, "unbilled-") {
				order.ReferenceVideoBilled, order.VideoInputSeconds, order.VideoInputUnitPriceMicrocredits = false, 0, 0
				order.Quantity, order.AmountMicrocredits = 5, 450
				wantQuantity, wantCharge, wantRefund = 5, 450, 0
			}
			mode := strings.TrimPrefix(path, "unbilled-")
			if mode == "restore" {
				order.Status = model.BillingStatusRefunded
			} else if mode == "manual" {
				order.Status = model.BillingStatusUncertain
			}
			s, db := videoSettlementFixture(t, order)
			task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded,
				ResultJSON: `{"usage":{"output_video_duration":3.6,"duration":13.6}}`}
			if mode == "missing" {
				task.ResultJSON = `{"usage":{"duration":13.6}}`
				wantCostSeconds = 5
			}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			var err error
			switch mode {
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
			if err != nil || cost == nil {
				t.Fatalf("cost unavailable: %v", err)
			}
			wantCost := 300 + wantCostSeconds*60
			var totals AnalyticsFinance
			totals.add(analyticsFinancialRecord{Revenue: got.ActualAmountMicrocredits, Cost: cost})
			if *cost != wantCost || got.CostQuantity != wantCostSeconds || totals.ProfitMicrocredits == nil || *totals.ProfitMicrocredits != wantCharge-wantCost {
				t.Fatalf("cost=%d quantity=%d, want cost=%d quantity=%d", *cost, got.CostQuantity, wantCost, wantCostSeconds)
			}
			if got.Quantity != wantQuantity || got.ActualAmountMicrocredits != wantCharge || got.RefundedAmountMicrocredits != wantRefund || account.AvailableMicrocredits != 20_000_000-wantCharge || account.ReservedMicrocredits != 0 {
				t.Fatalf("charged=%d quantity=%d balance=%d", got.ActualAmountMicrocredits, got.Quantity, account.AvailableMicrocredits)
			}
		})
	}
}

func TestVideoProcessingRecoveredSeconds(t *testing.T) {
	for _, path := range []string{"refund", "review", "normal"} {
		t.Run(path, func(t *testing.T) {
			order := model.BillingOrder{ID: "order", TaskID: "task", UserID: "user", Status: model.BillingStatusRunning, Capability: "video", BillingMode: "per_second",
				Quantity: 5, UnitPriceMicrocredits: 90, MultiplierBasisPoints: 10_000, AmountMicrocredits: 450,
				BillingCostSnapshot: model.BillingCostSnapshot{CostBillingMode: "per_second", CostQuantity: 5, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 60}}}
			if path == "refund" {
				order.Status = model.BillingStatusRefunded
			}
			if path == "review" {
				order.Status = model.BillingStatusUncertain
			}
			s, db := videoSettlementFixture(t, order)
			task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded,
				InputJSON: `{"mode":"video","metadata":{"videoProcessing":true}}`, ResultJSON: `{"usage":{"outputDurationSeconds":3.2}}`}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			if path == "refund" {
				stale := task
				stale.ResultJSON = `{"usage":{"outputDurationSeconds":1}}`
				if err := s.settleRecoveredBilling(&stale, "provider"); err == nil {
					t.Fatal("restored order using a stale processing result")
				}
			}
			if path == "review" {
				if err := db.Model(&task).Update("user_id", "another-user").Error; err != nil {
					t.Fatal(err)
				}
				if _, err := s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "归属不匹配"); err == nil {
					t.Fatal("settled a task from another user")
				}
				if err := db.Model(&task).Update("user_id", order.UserID).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Model(&task).Update("status", model.TaskStatusFailed).Error; err != nil {
					t.Fatal(err)
				}
				if _, err := s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "处理未完成"); err == nil {
					t.Fatal("settled a failed processing task")
				}
				if err := db.Model(&task).Update("status", model.TaskStatusSucceeded).Error; err != nil {
					t.Fatal(err)
				}
				if _, err := s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "核对处理时长"); err != nil {
					t.Fatal(err)
				}
			} else if err := s.settleRecoveredBilling(&task, "provider"); err != nil {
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
			if got.ActualAmountMicrocredits != 360 || got.Quantity != 4 || got.CostQuantity != 4 || account.AvailableMicrocredits != 20_000_000-360 || account.ReservedMicrocredits != 0 {
				t.Fatalf("charge=%d seconds=%d cost seconds=%d available=%d", got.ActualAmountMicrocredits, got.Quantity, got.CostQuantity, account.AvailableMicrocredits)
			}
		})
	}
}

func videoPollOrder() model.BillingOrder {
	order := model.BillingOrder{ID: "order", UserID: "user", Status: model.BillingStatusRunning, Capability: "video", BillingMode: "token",
		VideoFormulaTokens: 100, VideoInputFormulaTokens: 50, ReferenceVideoBilled: true, ReferenceVideoCount: 1, MultiplierBasisPoints: 10_000,
		AmountMicrocredits: 1650, InputTokenPriceMicrocredits: 10_000_000, OutputTokenPriceMicrocredits: 20_000_000}
	order.CostBillingMode, order.CostVideoFormulaTokens, order.CostVideoInputFormulaTokens = "token", 100, 50
	order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoOutputTokenPriceMicrocredits: 4_000_000, OutputTokenPriceMicrocredits: 9_000_000}
	return order
}

func videoUsagePollFixture(t *testing.T) (*Service, model.BillingOrder, model.ApiCallLog) {
	t.Helper()
	order := videoPollOrder()
	s, db := videoSettlementFixture(t, order)
	root := model.ApiCallLog{UserID: order.UserID, ID: "log", TaskID: "task", RequestKind: "create", BillingOrderID: order.ID, Capability: "video", Status: model.ApiCallStatusSucceeded}
	if err := db.Create(&root).Error; err != nil {
		t.Fatal(err)
	}
	return s, order, root
}

func assertVideoReceiptCharge(t *testing.T, s *Service, orderID string, charge, cost int64) {
	t.Helper()
	got, err := s.repo.BillingOrder(orderID)
	if err != nil {
		t.Fatal(err)
	}
	expense, err := billingCreditCost(*got)
	if err != nil || expense == nil || *expense != cost || got.Status != model.BillingStatusSettled || got.ActualAmountMicrocredits != charge {
		t.Fatalf("status=%v charge=%d cost tokens=%d/%d want charge/cost=%d/%d err=%v", got.Status, got.ActualAmountMicrocredits, got.CostVideoInputTokens, got.CostVideoOutputTokens, charge, cost, err)
	}
}

func TestVideoLatePollPreservesSuccessfulUsage(t *testing.T) {
	for _, late := range []string{"processing", "queued", "failed", "transport-error"} {
		t.Run(late, func(t *testing.T) {
			s, order, root := videoUsagePollFixture(t)
			for i, status := range []string{"succeeded", late, "succeeded"} {
				poll := model.ApiCallLog{UserID: order.UserID, TaskID: root.TaskID, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: status, CreatedAt: time.Now()}
				if i == 0 {
					poll.UsageAvailable, poll.VideoTokenKind, poll.InputTokens, poll.OutputTokens = true, model.VideoTokensDetail, 10, 30
				}
				if status == "failed" || status == "transport-error" {
					poll.Status = model.ApiCallStatusFailed
				}
				if merged, err := s.mergeAsyncMediaAPICallLog(poll); !merged || err != nil {
					t.Fatalf("merged=%v err=%v", merged, err)
				}
				got, err := s.repo.AsyncMediaAPICallRoot(poll)
				if err != nil || got.PollCount != i+1 || got.Status != model.ApiCallStatusSucceeded || got.ProviderStatus != "succeeded" || !got.UsageAvailable {
					t.Fatalf("after %s: root=%+v err=%v", status, got, err)
				}
			}
			if err := s.markAPICallRootTerminalFailure(root, providerTaskTerminalError{Message: "late failure"}); err != nil {
				t.Fatal(err)
			}
			if err := s.SettleBilling(order.ID, "provider"); err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, order.ID, 700, 310)
		})
	}
}

func TestVideoReceiptBelongsToAttempt(t *testing.T) {
	for _, mismatch := range []string{"task", "order", "channel", "provider"} {
		t.Run(mismatch, func(t *testing.T) {
			order := videoPollOrder()
			order.TaskID, order.ChannelID, order.ProviderRequestID = "task", "channel", "provider"
			s, db := videoSettlementFixture(t, order)
			root := model.ApiCallLog{UserID: order.UserID, ID: "root", TaskID: order.TaskID, ChannelID: order.ChannelID, ProviderRequestID: order.ProviderRequestID, BillingOrderID: order.ID, Capability: "video", RequestKind: "create", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded", UsageAvailable: true, InputTokens: 10, OutputTokens: 30, VideoTokenKind: model.VideoTokensDetail}
			switch mismatch {
			case "task":
				root.TaskID = "another"
			case "order":
				root.BillingOrderID = "another"
			case "channel":
				root.ChannelID = "another"
			case "provider":
				root.ProviderRequestID = "another"
			}
			if err := db.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			poll := model.ApiCallLog{UserID: order.UserID, TaskID: order.TaskID, ChannelID: order.ChannelID, ProviderRequestID: order.ProviderRequestID, BillingOrderID: order.ID, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded"}
			if merged, err := s.mergeAsyncMediaAPICallLog(poll); merged || err != nil {
				t.Fatalf("merged=%v err=%v", merged, err)
			}
			if err := s.SettleBilling(order.ID, ""); err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, order.ID, 1500, 650)
		})
	}
}

func TestVideoSettlementIgnoresNonGenerationReceipts(t *testing.T) {
	s, db := newMediaRecoveryTestService(t)
	o := videoPollOrder()
	o.TaskID, o.ProviderRequestID = "task", "T1"
	seedVideoSettlement(t, db, o)
	root := model.ApiCallLog{ID: "root", TaskID: o.TaskID, BillingOrderID: o.ID, UserID: o.UserID, RequestKind: "create",
		ProviderRequestID: o.ProviderRequestID, Capability: "video", Status: model.ApiCallStatusSucceeded, CreatedAt: time.Now().Add(-time.Minute)}
	if err := db.Create(&root).Error; err != nil {
		t.Fatal(err)
	}
	// 历史取消回查可能在未确认终态时就记录用量，不能覆盖生成任务的最终用量。
	provisional := root
	provisional.ID, provisional.RequestKind, provisional.CreatedAt = "provisional", "cancel-query", time.Now()
	provisional.UsageAvailable, provisional.VideoTokenKind, provisional.OutputTokens = true, model.VideoTokensDetail, 99
	if err := db.Create(&provisional).Error; err != nil {
		t.Fatal(err)
	}
	provisional.ID, provisional.RequestKind, provisional.ProviderStatus = "admission", "receipt", "succeeded"
	if err := db.Create(&provisional).Error; err != nil {
		t.Fatal(err)
	}
	// 取消请求单独留日志，最终查询会合并到创建记录，创建时间早于取消请求。
	for _, kind := range []string{"upload", "cancel", "poll", "download"} {
		log := model.ApiCallLog{UserID: o.UserID, TaskID: o.TaskID, BillingOrderID: o.ID, RequestKind: kind,
			ProviderRequestID: o.ProviderRequestID, Capability: "video", Status: model.ApiCallStatusSucceeded}
		body := `{"status":"success","usage":{"total_tokens":200}}`
		if kind == "poll" {
			body = `{"status":"succeeded","usage":{"input_video_tokens":10,"output_video_tokens":30}}`
		}
		s.EnrichAPICallLog(&log, []byte(body))
		if err := s.LogAPICall(log); err != nil {
			t.Fatal(err)
		}
	}
	usage, err := s.repo.BillingUsage(o.ID)
	if err != nil || usage.InputTokens != 10 || usage.OutputTokens != 30 {
		t.Fatalf("non-generation receipt counted: usage=%+v err=%v", usage, err)
	}
	if err := s.SettleBilling(o.ID, o.ProviderRequestID); err != nil {
		t.Fatal(err)
	}
	assertVideoReceiptCharge(t, s, o.ID, 700, 310)
}

func TestVideoCorrectedRequestSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, request, channel string
		usage                  bool
		charge, cost           int64
	}{
		{"same", "old", "channel", false, 700, 310},
		{"unidentified", "new", "channel", false, 1500, 650},
		{"missing-both", "new", "channel", false, 1500, 650},
		{"missing-both-detail", "new", "channel", true, 1100, 485},
		{"corrected", "new", "channel", false, 1500, 650},
		{"corrected-detail", "new", "channel", true, 1100, 485},
		{"different-channel", "old", "other", false, 1500, 650},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := videoPollOrder()
			o.Status, o.ProviderRequestID, o.TaskID, o.ChannelID = model.BillingStatusRefunded, "old", "task", "channel"
			if strings.HasPrefix(tc.name, "missing-both") {
				o.ProviderRequestID = ""
			}
			s, db := newMediaRecoveryTestService(t)
			seedVideoSettlement(t, db, o)
			root := model.ApiCallLog{ID: "log", UserID: o.UserID, ChannelID: tc.channel, TaskID: o.TaskID, BillingOrderID: o.ID, RequestKind: "create", ProviderRequestID: o.ProviderRequestID, Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded", CreatedAt: time.Now(), Billable: true, UsageAvailable: true, InputTokens: 10, OutputTokens: 30, VideoTokenKind: model.VideoTokensDetail}
			if tc.name == "unidentified" {
				root.ProviderRequestID = ""
			}
			if err := db.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			task := model.Task{ID: o.TaskID, UserID: o.UserID, Type: "canvas_video", Status: model.TaskStatusSucceeded, BillingOrderID: o.ID, ProviderRequestID: tc.request}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			poll := model.ApiCallLog{UserID: o.UserID, ChannelID: o.ChannelID, TaskID: root.TaskID, BillingOrderID: o.ID, ProviderRequestID: tc.request, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded"}
			if tc.usage {
				poll.UsageAvailable, poll.VideoTokenKind, poll.InputTokens, poll.OutputTokens = true, model.VideoTokensDetail, 20, 45
			}
			if err := s.LogAPICall(poll); err != nil {
				t.Fatal(err)
			}
			if err := s.settleRecoveredBilling(&task, tc.request); err != nil {
				t.Fatal(err)
			}
			assertVideoReceiptCharge(t, s, o.ID, tc.charge, tc.cost)
			var original model.ApiCallLog
			if err := db.First(&original, "id = ?", root.ID).Error; err != nil {
				t.Fatal(err)
			}
			if original.InputTokens != 10 || original.OutputTokens != 30 || (original.PollCount == 1) != (tc.name == "same") {
				t.Fatalf("unexpected original receipt %d/%d polls=%d", original.InputTokens, original.OutputTokens, original.PollCount)
			}
		})
	}
}

func TestVideoUsagePollingExistingRoot(t *testing.T) {
	for _, tc := range []struct {
		previous, source string
		input, output    int64
	}{
		{"processing", "video_formula", 50, 50},
		{"queued", "video_formula", 50, 50},
		{"", "video_formula", 50, 50},
		{"succeeded", "provider", 10, 30},
	} {
		t.Run(tc.previous, func(t *testing.T) {
			s, order, root := videoUsagePollFixture(t)
			root.ProviderStatus, root.UsageAvailable, root.VideoTokenKind = tc.previous, true, model.VideoTokensDetail
			root.InputTokens, root.OutputTokens = 10, 30
			if err := s.repo.Save(&root); err != nil {
				t.Fatal(err)
			}
			poll := model.ApiCallLog{UserID: order.UserID, TaskID: root.TaskID, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded, ProviderStatus: "succeeded"}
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
			if got.UsageSource != tc.source || got.CostVideoUsageSource != tc.source || got.InputTokens != tc.input || got.OutputTokens != tc.output || got.CostVideoInputTokens != tc.input || got.CostVideoOutputTokens != tc.output {
				t.Fatalf("sale %s %d/%d cost %s %d/%d", got.UsageSource, got.InputTokens, got.OutputTokens, got.CostVideoUsageSource, got.CostVideoInputTokens, got.CostVideoOutputTokens)
			}
		})
	}
}

func TestVideoUsagePollingSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, final, source string
		charge, cost        int64
	}{
		{"no final usage", `{"output":{"task_status":"SUCCEEDED"}}`, "video_formula", 1500, 650},
		{"final detail", `{"state":"done","usage":{"input_video_tokens":10,"output_video_tokens":30}}`, "provider", 700, 310},
		{"zero detail", `{"task_status":"SUCCEEDED","usage":{"input_video_tokens":0,"output_video_tokens":0}}`, "provider", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, order, root := videoUsagePollFixture(t)
			for _, body := range []string{
				`{"usage":{"input_video_tokens":10,"output_video_tokens":30}}`,
				`{"status":"processing","usage":{"total_tokens":999}}`,
				`{"state":"pending","usage":{"total_tokens":999}}`,
				`{"task_status":"processing","usage":{"completion_tokens":100}}`,
				`{"output":{"task_status":"RUNNING"},"usage":{"input_video_tokens":99,"output_video_tokens":99}}`,
				tc.final,
			} {
				poll := model.ApiCallLog{UserID: order.UserID, TaskID: root.TaskID, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded}
				s.EnrichAPICallLog(&poll, []byte(body))
				if merged, err := s.mergeAsyncMediaAPICallLog(poll); !merged || err != nil {
					t.Fatalf("merged=%v err=%v", merged, err)
				}
			}
			if err := s.SettleBilling(order.ID, "provider"); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			cost, err := billingCreditCost(*got)
			if err != nil || cost == nil || *cost != tc.cost || got.ActualAmountMicrocredits != tc.charge || got.UsageSource != tc.source || got.CostVideoUsageSource != tc.source {
				t.Fatalf("charge=%d sale source=%q cost source=%q err=%v", got.ActualAmountMicrocredits, got.UsageSource, got.CostVideoUsageSource, err)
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
		{"zero input with total", `{"input_video_tokens":0,"total_tokens":100}`, 0, 100, "provider"},
		{"zero output with total", `{"output_video_tokens":0,"total_tokens":100}`, 100, 0, "provider"},
		{"all input with total", `{"input_video_tokens":100,"total_tokens":100}`, 100, 0, "provider"},
		{"all output with total", `{"output_video_tokens":100,"total_tokens":100}`, 0, 100, "provider"},
		{"input with total", `{"input_video_tokens":35,"total_tokens":100}`, 35, 65, "provider"},
		{"output with total", `{"output_video_tokens":35,"total_tokens":100}`, 65, 35, "provider"},
		{"ark input with completion", `{"input_video_tokens":35,"completion_tokens":100,"total_tokens":110}`, 35, 65, "provider"},
		{"ark output with completion", `{"output_video_tokens":35,"completion_tokens":100}`, 65, 35, "provider"},
		{"explicit input with generic output", `{"input_video_tokens":35,"output_tokens":100}`, 35, 100, "provider"},
		{"input exceeds total", `{"input_video_tokens":110,"total_tokens":100}`, 50, 50, "video_formula"},
		{"output exceeds total", `{"output_video_tokens":110,"total_tokens":100}`, 50, 50, "video_formula"},
		{"invalid partial", `{"input_video_tokens":-1,"total_tokens":100}`, 50, 50, "video_formula"},
		{"invalid total", `{"input_video_tokens":0,"total_tokens":100.1}`, 50, 50, "video_formula"},
		{"ark invalid completion", `{"input_video_tokens":0,"completion_tokens":-1,"total_tokens":100}`, 50, 50, "video_formula"},
		{"generic output with text", `{"input_tokens":900,"output_tokens":100,"total_tokens":1000}`, 50, 100, "video_output"},
		{"video output with text", `{"input_tokens":900,"output_video_tokens":100,"total_tokens":1000}`, 50, 100, "video_output"},
		{"video output with cache", `{"cache_read_input_tokens":900,"output_video_tokens":100,"total_tokens":1000}`, 50, 100, "video_output"},
		{"unrelated usage metadata", `{"duration":5,"output_video_tokens":35,"total_tokens":100}`, 65, 35, "provider"},
		{"video output with prompt", `{"prompt_tokens":900,"completion_tokens":100,"output_video_tokens":100,"total_tokens":1000}`, 50, 100, "video_output"},
		{"video input with text", `{"input_video_tokens":35,"input_tokens":900,"total_tokens":1000}`, 50, 50, "video_formula"},
		{"mixed total alone", `{"prompt_tokens_details":{"cached_tokens":125},"total_tokens":1000}`, 50, 50, "video_formula"},
		{"mixed total with zero output", `{"input_tokens":900,"output_video_tokens":0,"total_tokens":900}`, 50, 50, "video_formula"},
		{"video detail with text", `{"input_video_tokens":35,"output_video_tokens":100,"input_tokens":900,"total_tokens":1000}`, 35, 100, "provider"},
		{"ark explicit completion with text", `{"output_video_tokens":35,"completion_tokens":100,"input_tokens":900,"total_tokens":1000}`, 65, 35, "provider"},
		{"output only", `{"output_tokens":100,"input_tokens":900}`, 50, 100, "video_output"},
		{"video output only", `{"output_video_tokens":100}`, 50, 100, "video_output"},
		{"generic completion", `{"completion_tokens":100}`, 50, 100, "video_output"},
		{"ark completion", `{"completion_tokens":101}`, 50, 51, "video_allocated"},
		{"invalid input", `{"input_video_tokens":-1,"output_video_tokens":100,"total_tokens":200}`, 50, 50, "video_formula"},
		{"total", `{"total_tokens":101}`, 50, 51, "video_allocated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, order, log := videoUsagePollFixture(t)
			poll := model.ApiCallLog{UserID: order.UserID, TaskID: log.TaskID, RequestKind: "poll", Capability: "video", Status: model.ApiCallStatusSucceeded}
			if strings.HasPrefix(tc.name, "ark ") {
				poll.Path = "/api/v3/contents/generations/tasks/provider"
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
			cost, err := billingCreditCost(*got)
			if err != nil || cost == nil || *cost != tc.wantInput*4+tc.wantOutput*9 || got.CostVideoUsageSource != tc.source {
				t.Fatalf("cost input=%d output=%d source=%q err=%v", got.CostVideoInputTokens, got.CostVideoOutputTokens, got.CostVideoUsageSource, err)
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

func TestVideoSecondsSaleWithTokenCost(t *testing.T) {
	for _, tc := range []struct {
		name, usage, source         string
		formulaInput, input, output int64
	}{
		{"detail", `{"input_video_tokens":200000,"output_video_tokens":200000}`, "provider", 216_000, 200_000, 200_000},
		{"total", `{"total_tokens":300000}`, "video_allocated", 216_000, 200_000, 100_000},
		{"output", `{"output_video_tokens":200000}`, "video_output", 216_000, 216_000, 200_000},
		{"zero", `{"input_video_tokens":0,"output_video_tokens":0}`, "provider", 216_000, 0, 0},
		{"missing", `{}`, "video_formula", 216_000, 216_000, 108_000},
		{"no reference", `{"output_video_tokens":200000}`, "provider", 0, 0, 200_000},
	} {
		for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded, model.BillingStatusUncertain} {
			t.Run(tc.name+"/"+string(status), func(t *testing.T) {
				order := model.BillingOrder{ID: "bill", UserID: "user", TaskID: "task", Status: status,
					Capability: "video", BillingMode: "per_second", MultiplierBasisPoints: 10_000, Quantity: 5,
					UnitPriceMicrocredits: 1_000_000, AmountMicrocredits: 5_000_000}
				order.CostPricing = model.CreditCostPricing{Configured: true, ReferenceVideoOutputTokenPriceMicrocredits: 12_000_000, OutputTokenPriceMicrocredits: 6_000_000}
				order.CostBillingMode, order.CostVideoInputFormulaTokens, order.CostVideoFormulaTokens = "token", tc.formulaInput, tc.formulaInput+108_000
				s, db := videoSettlementFixture(t, order)
				log := model.ApiCallLog{ID: "log", BillingOrderID: order.ID, UserID: order.UserID, Capability: "video", Billable: true, Status: model.ApiCallStatusSucceeded}
				s.EnrichAPICallLog(&log, []byte(`{"status":"succeeded","usage":`+tc.usage+`}`))
				if err := db.Create(&log).Error; err != nil {
					t.Fatal(err)
				}
				if status == model.BillingStatusUncertain {
					if _, err := s.resolveBillingOrder(&model.User{ID: "admin"}, order.ID, "settle", "核对视频"); err != nil {
						t.Fatal(err)
					}
				} else if err := s.settleRecoveredBilling(&model.Task{BillingOrderID: order.ID}, "provider"); err != nil {
					t.Fatal(err)
				}
				if err := s.SettleBilling(order.ID, "provider"); err != nil {
					t.Fatal(err)
				}
				var account model.CreditAccount
				if err := db.First(&account).Error; err != nil {
					t.Fatal(err)
				}
				if account.AvailableMicrocredits != 20_000_000-order.AmountMicrocredits || account.ReservedMicrocredits != 0 {
					t.Fatalf("repeat settlement: balance=%d reserved=%d", account.AvailableMicrocredits, account.ReservedMicrocredits)
				}
				got, err := s.repo.BillingOrder(order.ID)
				if err != nil {
					t.Fatal(err)
				}
				records, err := s.analyticsFinancialRecords([]model.ApiCallLog{log})
				if err != nil {
					t.Fatal(err)
				}
				var totals AnalyticsFinance
				totals.add(records[log.ID])
				wantCost := tc.input*12 + tc.output*6
				if got.ActualAmountMicrocredits != order.AmountMicrocredits || got.Quantity != 5 || got.InputTokens != 0 || got.OutputTokens != 0 || got.UsageSource != "" {
					t.Fatalf("sale changed: amount=%d quantity=%d usage=%d/%d %q", got.ActualAmountMicrocredits, got.Quantity, got.InputTokens, got.OutputTokens, got.UsageSource)
				}
				if got.CostVideoInputTokens != tc.input || got.CostVideoOutputTokens != tc.output || got.CostVideoUsageSource != tc.source || totals.CostMicrocredits != wantCost || totals.ProfitMicrocredits == nil || *totals.ProfitMicrocredits != order.AmountMicrocredits-wantCost {
					t.Fatalf("supplier=%d/%d source=%q cost=%d want=%d", got.CostVideoInputTokens, got.CostVideoOutputTokens, got.CostVideoUsageSource, totals.CostMicrocredits, wantCost)
				}
			})
		}
	}
}

func TestVideoTokenZeroDetailWithoutReference(t *testing.T) {
	for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
		t.Run(string(status), func(t *testing.T) {
			order := model.BillingOrder{ID: "bill", UserID: "user", Status: status, Capability: "video", BillingMode: "token",
				VideoFormulaTokens: 108_000, AmountMicrocredits: 1_900_800, OutputTokenPriceMicrocredits: 16_000_000, MultiplierBasisPoints: 10_000}
			order.CostBillingMode, order.CostVideoFormulaTokens = "token", 108_000
			order.CostPricing = model.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 6_000_000}
			s, db := videoSettlementFixture(t, order)
			log := model.ApiCallLog{UserID: order.UserID, ID: "log", BillingOrderID: order.ID, Capability: "video", Status: model.ApiCallStatusSucceeded}
			s.EnrichAPICallLog(&log, []byte(`{"status":"succeeded","usage":{"input_video_tokens":0,"output_video_tokens":0}}`))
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
			var account model.CreditAccount
			if err := db.First(&account).Error; err != nil {
				t.Fatal(err)
			}
			cost, err := billingCreditCost(*got)
			if err != nil || cost == nil || *cost != 0 || got.ActualAmountMicrocredits != 0 || got.RefundedAmountMicrocredits != order.AmountMicrocredits || !got.UsageAvailable || got.UsageSource != "provider" || account.AvailableMicrocredits != 20_000_000 || account.ReservedMicrocredits != 0 {
				t.Fatalf("charge=%d refunded=%d source=%q balance=%d err=%v", got.ActualAmountMicrocredits, got.RefundedAmountMicrocredits, got.UsageSource, account.AvailableMicrocredits, err)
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

func TestUnifiedVideoTokenRouteSwitchKeepsSalesAndUsesDeliveredCost(t *testing.T) {
	order := model.BillingOrder{ID: "order", UserID: "user", TaskID: "task", Status: model.BillingStatusRunning,
		Capability: "video", BillingMode: "token", AmountMicrocredits: 1100, MultiplierBasisPoints: 10_000,
		VideoFormulaTokens: 100, VideoInputFormulaTokens: 50, ReferenceVideoCount: 1, ReferenceVideoBilled: true,
		InputTokenPriceMicrocredits: 10_000_000, OutputTokenPriceMicrocredits: 10_000_000}
	s, db := videoSettlementFixture(t, order)
	if err := db.AutoMigrate(&model.TaskResourceReference{}); err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video", Status: model.TaskStatusRunning, RouteID: "old"}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	cost := model.BillingCostSnapshot{CostBillingMode: "per_second", CostQuantity: 5, CostVideoInputSeconds: 10, CostPricing: model.CreditCostPricing{Configured: true, ReferenceVideoUnitPriceMicrocredits: 30, UnitPriceMicrocredits: 60}}
	if err := s.repo.SwitchTaskLogicalRoute(task.ID, task.RouteID, "new", "{}", order.ID, "channel", "model", nil, cost, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&task).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": `{"usage":{"output_video_duration":4}}`}).Error; err != nil {
		t.Fatal(err)
	}
	log := model.ApiCallLog{UserID: order.UserID, ID: "log", ChannelID: "channel", BillingOrderID: order.ID, Capability: "video", Status: model.ApiCallStatusSucceeded}
	s.EnrichAPICallLog(&log, []byte(`{"status":"succeeded","usage":{"total_tokens":100,"input_video_tokens":25}}`))
	if err := db.Create(&log).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.SettleBilling(order.ID, "provider"); err != nil {
		t.Fatal(err)
	}
	got, err := s.repo.BillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	amount, err := billingCreditCost(*got)
	if err != nil || amount == nil || *amount != 540 || got.CostQuantity != 4 || got.ActualAmountMicrocredits != 1000 || got.InputTokens != 25 || got.OutputTokens != 75 || got.RefundedAmountMicrocredits != 100 {
		t.Fatalf("cost=%v err=%v cost seconds=%d charge=%d tokens=%d/%d", amount, err, got.CostQuantity, got.ActualAmountMicrocredits, got.InputTokens, got.OutputTokens)
	}
}
