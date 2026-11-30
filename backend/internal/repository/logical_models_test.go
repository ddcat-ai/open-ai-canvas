package repository

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSwitchTaskLogicalRouteUpdatesCostWithoutChangingUnifiedSales(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "task", UserID: "user", Status: model.TaskStatusRunning, RouteID: "old-route"}
	order := model.BillingOrder{ID: "order", TaskID: task.ID, UserID: task.UserID, Status: model.BillingStatusRunning, ChannelID: "old-channel", AmountMicrocredits: 900_000, ReservedAmountMicrocredits: 900_000, UnitPriceMicrocredits: 900_000,
		BillingCostSnapshot: model.BillingCostSnapshot{CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500_000}, CostBillingMode: "fixed_request", CostQuantity: 1}}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	cost := model.BillingCostSnapshot{CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 123_456}, CostBillingMode: "per_second", CostQuantity: 15}
	if err := repo.SwitchTaskLogicalRoute(task.ID, "old-route", "new-route", "{}", order.ID, "new-channel", "new-model", nil, cost, ""); err != nil {
		t.Fatal(err)
	}
	var saved model.BillingOrder
	if err := db.First(&saved, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.BillingCostSnapshot != cost || saved.ChannelID != "new-channel" || saved.AmountMicrocredits != 900_000 || saved.ReservedAmountMicrocredits != 900_000 || saved.UnitPriceMicrocredits != 900_000 {
		t.Fatalf("wrong route snapshot: %#v", saved)
	}
	// A route without configured costs must clear the previous route's snapshot.
	if err := repo.SwitchTaskLogicalRoute(task.ID, "new-route", "unknown-cost-route", "{}", order.ID, "third-channel", "third-model", nil, model.BillingCostSnapshot{}, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&saved, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.BillingCostSnapshot != (model.BillingCostSnapshot{}) || saved.AmountMicrocredits != 900_000 {
		t.Fatalf("stale cost after route switch: %#v", saved)
	}
}

func TestSwitchTaskLogicalRouteWithPlanAndDedicatedPool(t *testing.T) {
	const million = int64(1_000_000)
	tests := []struct {
		name           string
		channelModelID string
		nextPrice      int64 // Zero keeps the original fixed sales price.
		plan           int64
		general        int64
		video          int64
		insufficient   bool
		unchangedPlan  bool
		planOnly       bool
	}{
		{name: "cheaper eligible route releases only its own wallet holds", channelModelID: "new-model", nextPrice: 3, plan: 3},
		{name: "higher eligible price reserves only new wallet remainder", channelModelID: "new-model", nextPrice: 14, plan: 4, general: 5, video: 5},
		{name: "fixed price leaves plan scope", channelModelID: "outside", general: 7, video: 5},
		{name: "entirely plan funded order enters the wallet", channelModelID: "outside", video: 4, planOnly: true},
		{name: "plan release without wallet change", channelModelID: "outside", nextPrice: 8, general: 3, video: 5},
		{name: "cheaper out of scope price increases wallet reservation", channelModelID: "outside", nextPrice: 10, general: 5, video: 5},
		{name: "fixed price remains plan eligible", channelModelID: "new-model", plan: 4, general: 3, video: 5, unchangedPlan: true},
		{name: "unchanged price and scope", channelModelID: "old-model", nextPrice: 12, plan: 4, general: 3, video: 5, unchangedPlan: true},
		{name: "insufficient eligible wallet rolls back route and quota", channelModelID: "outside", plan: 4, general: 3, video: 5, insufficient: true, unchangedPlan: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, db := newSubscriptionBillingRepository(t)
			plan, sub := seedPlanWithQuota(t, db)
			if err := db.Model(plan).Update("allowed_scope_json", `{"channelModelIds":["old-model","new-model"]}`).Error; err != nil {
				t.Fatal(err)
			}
			wallet := model.CreditAccount{UserID: sub.UserID, AvailableMicrocredits: 9 * million,
				VideoAvailableMicrocredits: 8 * million, ImageAvailableMicrocredits: 20 * million}
			if tc.insufficient {
				wallet.AvailableMicrocredits = 5 * million
			}
			task := model.Task{ID: "route-task", UserID: sub.UserID, Status: model.TaskStatusRunning,
				RouteID: "old-route", ChannelModelID: "old-model", BillingOrderID: "target"}
			for _, item := range []any{&wallet, &task} {
				if err := db.Create(item).Error; err != nil {
					t.Fatal(err)
				}
			}
			otherPlan := model.BillingOrder{ID: "other-plan", IdempotencyKey: "other-plan", UserID: sub.UserID, ChannelModelID: "old-model", AmountMicrocredits: 6 * million, Status: model.BillingStatusReserved}
			otherVideo := model.BillingOrder{ID: "other-video", IdempotencyKey: "other-video", UserID: sub.UserID, Capability: "video", AmountMicrocredits: 3 * million, Status: model.BillingStatusReserved}
			otherGeneral := model.BillingOrder{ID: "other-general", IdempotencyKey: "other-general", UserID: sub.UserID, AmountMicrocredits: 2 * million, Status: model.BillingStatusReserved}
			order := model.BillingOrder{ID: task.BillingOrderID, IdempotencyKey: task.ID, TaskID: task.ID, UserID: sub.UserID, Capability: "video", Status: model.BillingStatusRunning,
				ChannelID: "channel", ChannelModelID: task.ChannelModelID}
			oldGeneral, oldVideo, initialPrice := 3*million, 5*million, 12*million
			if tc.planOnly {
				oldGeneral, oldVideo, initialPrice = 0, 0, 4*million
			}
			order.AmountMicrocredits, order.UnitPriceMicrocredits = initialPrice, initialPrice
			directive := &PlanQuotaDirective{SubscriptionID: sub.ID}
			if err := db.Transaction(func(tx *gorm.DB) error {
				for _, other := range []*model.BillingOrder{&otherVideo, &otherGeneral} {
					if err := reserveBillingOrder(tx, other); err != nil {
						return err
					}
				}
				if err := reserveBillingOrder(tx, &otherPlan, directive); err != nil {
					return err
				}
				return reserveBillingOrder(tx, &order, directive)
			}); err != nil {
				t.Fatal(err)
			}
			before := accountFor(t, db, sub.UserID)
			if order.PlanReservedMicrocredits != 4*million || order.VideoReservedMicrocredits != oldVideo ||
				before.ReservedMicrocredits != 2*million+oldGeneral || before.VideoReservedMicrocredits != 3*million+oldVideo {
				t.Fatalf("unexpected initial split: order=%+v wallet=%+v", order, before)
			}
			var originalGrants []model.SubscriptionQuotaGrant
			if err := db.Order("id").Find(&originalGrants).Error; err != nil {
				t.Fatal(err)
			}
			var replacement *model.BillingOrder
			if tc.nextPrice != 0 {
				next := order
				next.AmountMicrocredits, next.UnitPriceMicrocredits = tc.nextPrice*million, tc.nextPrice*million
				replacement = &next
			}
			cost := model.BillingCostSnapshot{CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: million}}
			err := repo.SwitchTaskLogicalRoute(task.ID, task.RouteID, "new-route", `{"next":true}`, order.ID, "channel", tc.channelModelID, replacement, cost, "new-binding")
			if tc.insufficient && !errors.Is(err, ErrInsufficientCredits) || !tc.insufficient && err != nil {
				t.Fatalf("switch error = %v, insufficient = %v", err, tc.insufficient)
			}
			wantRoute, wantModel, wantAmount, wantCost := "new-route", tc.channelModelID, order.AmountMicrocredits, cost
			if tc.insufficient {
				wantRoute, wantModel, wantCost = task.RouteID, task.ChannelModelID, order.BillingCostSnapshot
			} else if replacement != nil {
				wantAmount = replacement.AmountMicrocredits
			}
			savedTask, err := repo.Task(task.ID)
			if err != nil || savedTask.RouteID != wantRoute || savedTask.ChannelModelID != wantModel {
				t.Fatalf("task route = %+v, err = %v", savedTask, err)
			}
			saved, err := repo.BillingOrder(order.ID)
			wantSubscriptionID := sub.ID
			if tc.plan == 0 {
				wantSubscriptionID = ""
			}
			if err != nil || saved.ChannelModelID != wantModel || saved.BillingCostSnapshot != wantCost ||
				saved.AmountMicrocredits != wantAmount || saved.ReservedAmountMicrocredits != wantAmount || saved.UnitPriceMicrocredits != wantAmount ||
				saved.PlanReservedMicrocredits != tc.plan*million || saved.PlanSubscriptionID != wantSubscriptionID ||
				saved.VideoReservedMicrocredits != tc.video*million || saved.ImageReservedMicrocredits != 0 {
				t.Fatalf("saved billing order = %+v, err = %v", saved, err)
			}
			generalDelta, videoDelta := tc.general*million-oldGeneral, tc.video*million-oldVideo
			after := accountFor(t, db, sub.UserID)
			if after.ReservedMicrocredits != before.ReservedMicrocredits+generalDelta || after.AvailableMicrocredits != before.AvailableMicrocredits-generalDelta ||
				after.VideoReservedMicrocredits != before.VideoReservedMicrocredits+videoDelta || after.VideoAvailableMicrocredits != before.VideoAvailableMicrocredits-videoDelta ||
				after.ImageReservedMicrocredits != 0 || after.ImageAvailableMicrocredits != before.ImageAvailableMicrocredits {
				t.Fatalf("wallet split = %+v, was %+v", after, before)
			}
			var ledger []model.CreditLedgerEntry
			if err := db.Where("billing_order_id = ?", order.ID).Order("created_at").Find(&ledger).Error; err != nil {
				t.Fatal(err)
			}
			initialLedgerCount := 1
			if tc.planOnly {
				initialLedgerCount = 0
			}
			if generalDelta == 0 && videoDelta == 0 {
				if len(ledger) != initialLedgerCount || after.Version != before.Version {
					t.Fatalf("unchanged wallet moved: ledger=%+v versions=%d → %d", ledger, before.Version, after.Version)
				}
			} else {
				wantType := model.CreditLedgerReserve
				if generalDelta+videoDelta < 0 {
					wantType = model.CreditLedgerRefund
				}
				if len(ledger) != initialLedgerCount+1 {
					t.Fatalf("wallet adjustment ledger = %+v", ledger)
				}
				adjustment := ledger[initialLedgerCount]
				if adjustment.Type != wantType || adjustment.ReservedDeltaMicrocredits != generalDelta || adjustment.AvailableDeltaMicrocredits != -generalDelta {
					t.Fatalf("wallet adjustment = %+v", adjustment)
				}
			}
			for _, original := range originalGrants {
				var grant model.SubscriptionQuotaGrant
				if err := db.First(&grant, "id = ?", original.ID).Error; err != nil {
					t.Fatal(err)
				}
				if grant.UsedMicrocredits != (6+tc.plan)*million || tc.unchangedPlan && !grant.UpdatedAt.Equal(original.UpdatedAt) {
					t.Fatalf("%s grant = %+v, was %+v", grant.PeriodType, grant, original)
				}
				for orderID, expected := range map[string]int64{otherPlan.ID: 6 * million, order.ID: tc.plan * million} {
					var allocation model.SubscriptionQuotaAllocation
					if err := db.First(&allocation, "billing_order_id = ? AND grant_id = ?", orderID, grant.ID).Error; err != nil {
						t.Fatal(err)
					}
					if allocation.AppliedMicrocredits != expected {
						t.Fatalf("applied quota = %d, want %d for %s", allocation.AppliedMicrocredits, expected, orderID)
					}
				}
			}
		})
	}
}

func TestSaveLogicalModelBundleAllocatesMonotonicRevisionSequence(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:logical-model-revision-sequence?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.LogicalModel{}, &model.LogicalModelRevision{}, &model.LogicalModelRoute{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)

	item := &model.LogicalModel{ID: "LMODEL_1", Code: "demo", Name: "Demo", Capability: "text", Enabled: true, PricePolicy: "unified", BillingMode: "fixed_request", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	first := &model.LogicalModelRevision{ID: "REVISION_1", LogicalModelID: item.ID, CapabilitySpecJSON: `{"version":1,"capability":"text"}`, DefaultOptionsJSON: `{}`, CreatedAt: time.Now()}
	if err := repo.SaveLogicalModelBundle(item, first, nil, true); err != nil {
		t.Fatal(err)
	}

	var updated model.LogicalModel
	if err := db.First(&updated, "id = ?", item.ID).Error; err != nil {
		t.Fatal(err)
	}
	updated.Name = "Demo 2"
	updated.UpdatedAt = time.Now()
	second := &model.LogicalModelRevision{ID: "REVISION_2", LogicalModelID: item.ID, CapabilitySpecJSON: `{"version":1,"capability":"text"}`, DefaultOptionsJSON: `{}`, CreatedAt: time.Now()}
	if err := repo.SaveLogicalModelBundle(&updated, second, nil, false); err != nil {
		t.Fatal(err)
	}

	var revisions []model.LogicalModelRevision
	if err := db.Order("version asc").Find(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 2 || revisions[0].Version != 1 || revisions[1].Version != 2 {
		t.Fatalf("revision versions = %#v, want [1 2]", revisions)
	}
	if updated.RevisionSequence != 2 || updated.ActiveRevisionID != "REVISION_2" {
		t.Fatalf("updated model state = %#v", updated)
	}
}

func TestArchiveLogicalModelPreservesPublishedHistory(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:logical-model-delete-history?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.LogicalModel{}, &model.LogicalModelRevision{}, &model.LogicalModelRoute{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)

	item := &model.LogicalModel{ID: "LMODEL_DELETE", Code: "delete-demo", Name: "Delete Demo", Capability: "text", Enabled: true, PricePolicy: "unified", BillingMode: "fixed_request", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	revision := &model.LogicalModelRevision{ID: "REVISION_DELETE", LogicalModelID: item.ID, CapabilitySpecJSON: `{"version":1,"capability":"text"}`, DefaultOptionsJSON: `{}`, CreatedAt: time.Now()}
	routes := []model.LogicalModelRoute{{ID: "ROUTE_DELETE", ChannelModelID: "CMODEL_DELETE", Enabled: true, Weight: 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}}
	if err := repo.SaveLogicalModelBundle(item, revision, routes, true); err != nil {
		t.Fatal(err)
	}

	if err := repo.ArchiveLogicalModel(item.ID, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	var archived model.LogicalModel
	if err := db.First(&archived, "id = ?", item.ID).Error; err != nil {
		t.Fatalf("logical model lookup error = %v", err)
	}
	if archived.ArchivedAt == nil || archived.Enabled {
		t.Fatalf("archived logical model = %#v", archived)
	}
	items, err := repo.LogicalModels(true)
	if err != nil {
		t.Fatalf("LogicalModels() error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("LogicalModels() = %#v, want archived model hidden", items)
	}
	for label, target := range map[string]any{"revision": &model.LogicalModelRevision{}, "route": &model.LogicalModelRoute{}} {
		if err := db.First(target).Error; err != nil {
			t.Fatalf("%s history was not preserved: %v", label, err)
		}
	}

	replacement := &model.LogicalModel{ID: "LMODEL_REPLACEMENT", Code: item.Code, Name: "Replacement", Capability: "text", Enabled: true, PricePolicy: "unified", BillingMode: "fixed_request", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	replacementRevision := &model.LogicalModelRevision{ID: "REVISION_REPLACEMENT", LogicalModelID: replacement.ID, CapabilitySpecJSON: `{"version":1,"capability":"text"}`, DefaultOptionsJSON: `{}`, CreatedAt: time.Now()}
	if err := repo.SaveLogicalModelBundle(replacement, replacementRevision, nil, true); err != nil {
		t.Fatalf("reusing archived logical model code: %v", err)
	}
}

func TestArchiveLogicalModelRejectsActiveTask(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:logical-model-delete-active-task?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.LogicalModel{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	item := model.LogicalModel{ID: "LMODEL_ACTIVE", Code: "active-demo", Name: "Active Demo", Enabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "TASK_ACTIVE", LogicalModelID: item.ID, Status: model.TaskStatusRunning, CreatedAt: time.Now(), UpdatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}

	if err := repo.ArchiveLogicalModel(item.ID, nil, time.Now()); !errors.Is(err, ErrLogicalModelInUse) {
		t.Fatalf("ArchiveLogicalModel() error = %v, want ErrLogicalModelInUse", err)
	}
	var preserved model.LogicalModel
	if err := db.First(&preserved, "id = ?", item.ID).Error; err != nil {
		t.Fatalf("active logical model was removed: %v", err)
	}
	if !preserved.Enabled {
		t.Fatal("active logical model disable was not rolled back")
	}
}

func TestCreateTaskRejectsArchivedLogicalModel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:logical-model-archived-task?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.LogicalModel{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	item := model.LogicalModel{ID: "LMODEL_ARCHIVED_TASK", Code: "archived-task", Name: "Archived Task", Enabled: true, ActiveRevisionID: "REVISION_ARCHIVED_TASK", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.ArchiveLogicalModel(item.ID, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ID: "TASK_ARCHIVED_MODEL", UserID: "USER_1", LogicalModelID: item.ID, LogicalModelRevisionID: item.ActiveRevisionID, Status: model.TaskStatusQueued, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := repo.CreateTaskWithActiveLimit(task, 5); !errors.Is(err, ErrLogicalModelUnavailable) {
		t.Fatalf("CreateTaskWithActiveLimit() error = %v, want ErrLogicalModelUnavailable", err)
	}
}

// 换线路后结算按新订单快照判断参考视频：数量、毫秒数、是否计费与公式用量必须随新单价一起写入。
func TestSwitchTaskLogicalRouteCarriesReferenceVideoSnapshot(t *testing.T) {
	repo, db := newRefundedBillingRecoveryRepository(t)
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "reference-task", UserID: "user", Status: model.TaskStatusRunning, RouteID: "off-route", BillingOrderID: "reference-order"}
	order := model.BillingOrder{ID: "reference-order", TaskID: task.ID, UserID: task.UserID, Capability: "video", Status: model.BillingStatusRunning, BillingMode: "per_second",
		UnitPriceMicrocredits: 1_000_000, Quantity: 5, AmountMicrocredits: 5_000_000, ReservedAmountMicrocredits: 5_000_000, ReferenceVideoCount: 1, ReferenceVideoMillis: 7_200}
	for _, item := range []any{&task, &order, &model.CreditAccount{UserID: "user", AvailableMicrocredits: 100_000_000, ReservedMicrocredits: 5_000_000}} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	replacement := order
	replacement.UnitPriceMicrocredits, replacement.Quantity, replacement.AmountMicrocredits = 2_000_000, 13, 26_000_000
	replacement.ReferenceVideoBilled, replacement.VideoFormulaTokens = true, 432_000
	if err := repo.SwitchTaskLogicalRoute(task.ID, "off-route", "on-route", "{}", order.ID, "channel", "model", &replacement, model.BillingCostSnapshot{}, ""); err != nil {
		t.Fatal(err)
	}
	var saved model.BillingOrder
	if err := db.First(&saved, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !saved.ReferenceVideoBilled || saved.ReferenceVideoCount != 1 || saved.ReferenceVideoMillis != 7_200 || saved.VideoFormulaTokens != 432_000 || saved.Quantity != 13 || saved.UnitPriceMicrocredits != 2_000_000 {
		t.Fatalf("route switch dropped the reference video snapshot: %#v", saved)
	}
}
