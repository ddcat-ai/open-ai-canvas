package repository

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 订阅套餐计费拆分测试（方案 9.1 计费拆分组 + 额度引擎组）：
// 预留拆分（套餐够 / 不够 / 范围外）、结算两池多退少补、失败退款、多窗口顺序消耗与回退、
// 单生效订阅发放、购买限购窗口。SQLite 内存库覆盖条件更新语义，PostgreSQL 由迁移与冒烟路径补充验证。

func newSubscriptionBillingRepository(t *testing.T) (*Repository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newRepositoryID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}, &model.ApiCallLog{},
		&model.SubscriptionPlan{}, &model.SubscriptionPlanSpec{}, &model.UserSubscription{}, &model.SubscriptionQuotaGrant{}, &model.SubscriptionQuotaAllocation{},
		&model.PaymentOrder{}, &model.RedeemBatch{}, &model.RedeemCode{}, &model.Task{}, &model.TaskResourceReference{}, &model.LogicalModel{}, &model.ChannelModel{},
	); err != nil {
		t.Fatal(err)
	}
	return &Repository{db: db}, db
}

func seedPlanWithQuota(t *testing.T, db *gorm.DB) (*model.SubscriptionPlan, *model.UserSubscription) {
	t.Helper()
	plan := model.SubscriptionPlan{
		ID: "plan-1", Name: "Pro", Status: 0,
		QuotaJSON: `{"daily":{"enabled":true,"amountMicrocredits":10000000},"weekly":{"enabled":false,"amountMicrocredits":0},"monthly":{"enabled":true,"amountMicrocredits":50000000},"oneTime":{"enabled":false,"amountMicrocredits":0}}`,
	}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	spec := model.SubscriptionPlanSpec{ID: "spec-1", PlanID: plan.ID, Name: "月", PriceFen: 3000, OriginalPriceFen: 0, ValidityDays: 30, Status: 0, PurchaseLimitType: "none"}
	if err := db.Create(&spec).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sub := model.UserSubscription{
		ID: "sub-1", UserID: "user-1", PlanID: plan.ID, SpecID: spec.ID, Status: model.SubscriptionStatusActive,
		Source: model.SubscriptionSourcePurchase, StartAt: now.AddDate(0, 0, -1), ExpireAt: now.AddDate(0, 1, 0),
	}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	return &plan, &sub
}

func ensureGrantsForTest(t *testing.T, repo *Repository, db *gorm.DB, plan *model.SubscriptionPlan, sub *model.UserSubscription) {
	t.Helper()
	if err := repo.EnsurePeriodGrants(sub, plan, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func accountFor(t *testing.T, db *gorm.DB, userID string) model.CreditAccount {
	t.Helper()
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", userID).Error; err != nil {
		t.Fatal(err)
	}
	return account
}

func grantUsedFor(t *testing.T, db *gorm.DB, subscriptionID string, periodType model.QuotaPeriodType) int64 {
	t.Helper()
	var grant model.SubscriptionQuotaGrant
	if err := db.First(&grant, "subscription_id = ? AND period_type = ?", subscriptionID, periodType).Error; err != nil {
		t.Fatal(err)
	}
	return grant.UsedMicrocredits
}

func TestGroupFreeImagePreservesSubscriptionQuota(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	ensureGrantsForTest(t, repo, db, plan, sub)
	order := model.BillingOrder{ID: "free-order", UserID: sub.UserID, IdempotencyKey: "free-image", Capability: "image", BillingMode: "fixed_request", GroupFreeImage: true, Status: model.BillingStatusReserved}
	task := model.Task{ID: "free-task", UserID: sub.UserID, Status: model.TaskStatusQueued}
	if err := repo.CreateTaskWithCreditReservation(&task, &order, 5, DefaultAgentMaxRunsPerUser, &PlanQuotaDirective{SubscriptionID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrder(order.ID, "free-request"); err != nil {
		t.Fatal(err)
	}
	for _, period := range []model.QuotaPeriodType{model.QuotaPeriodTypeDaily, model.QuotaPeriodTypeMonthly} {
		if used := grantUsedFor(t, db, sub.ID, period); used != 0 {
			t.Fatalf("%s used %d", period, used)
		}
	}
	var allocations int64
	if err := db.Model(&model.SubscriptionQuotaAllocation{}).Count(&allocations).Error; err != nil || allocations != 0 {
		t.Fatalf("allocations=%d err=%v", allocations, err)
	}
}

// 套餐额度充足：预留全部走套餐（P = 总额），账户零变动，不写账户流水。
func TestReserveBillingOrderPrefersPlanQuota(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: "user-1"}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "order-1", UserID: "user-1", IdempotencyKey: "task:t1:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 4_000_000,
		Status: model.BillingStatusReserved,
	}
	if err := repo.CreateTaskWithCreditReservation(&model.Task{ID: "task-1", UserID: "user-1", Status: model.TaskStatusQueued, Priority: 1}, &order, 5, DefaultAgentMaxRunsPerUser, &PlanQuotaDirective{SubscriptionID: sub.ID}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.PlanReservedMicrocredits != 4_000_000 || order.PlanSubscriptionID != sub.ID {
		t.Fatalf("plan split = %d (sub %q)", order.PlanReservedMicrocredits, order.PlanSubscriptionID)
	}
	account := accountFor(t, db, "user-1")
	if account.AvailableMicrocredits != 0 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account should be untouched: %+v", account)
	}
	if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily); used != 4_000_000 {
		t.Fatalf("daily used = %d", used)
	}
	if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); used != 4_000_000 {
		t.Fatalf("monthly used = %d", used)
	}
	// 全套餐覆盖：无账户预留流水。
	var entries int64
	db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ?", order.ID).Count(&entries)
	if entries != 0 {
		t.Fatalf("expected no account ledger entries, got %d", entries)
	}
}

func TestTaskPlanReservationNotifiesCanvasAfterOuterCommit(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		name := "commit"
		if rollback {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			repo, db := newSubscriptionBillingRepository(t)
			if err := db.AutoMigrate(&model.CanvasProject{}, &model.CloudAgentExecution{}); err != nil {
				t.Fatal(err)
			}
			_, sub := seedPlanWithQuota(t, db)
			canvas := model.CanvasProject{ID: "canvas-1", UserID: sub.UserID, PayloadJSON: "{}"}
			if err := db.Create(&canvas).Error; err != nil {
				t.Fatal(err)
			}
			task := model.Task{
				ID: "task-plan-agent", UserID: sub.UserID, ProjectID: canvas.ID,
				Operation: "cloud_agent", Status: model.TaskStatusQueued,
			}
			order := model.BillingOrder{
				ID: "order-plan-agent", UserID: sub.UserID, IdempotencyKey: "task:plan-agent",
				AmountMicrocredits: 4_000_000, Status: model.BillingStatusReserved,
			}
			notified := 0
			repo = repo.WithCanvasChangeNotifier(func(userID, canvasID string) {
				notified++
				if userID != sub.UserID || canvasID != canvas.ID {
					t.Fatalf("unexpected canvas notification: %s/%s", userID, canvasID)
				}
				var savedTask model.Task
				if err := db.First(&savedTask, "id = ?", task.ID).Error; err != nil {
					t.Fatalf("notification preceded task commit: %v", err)
				}
				var savedOrder model.BillingOrder
				if err := db.First(&savedOrder, "id = ?", order.ID).Error; err != nil {
					t.Fatalf("notification preceded billing commit: %v", err)
				}
				if savedOrder.PlanSubscriptionID != sub.ID || savedOrder.PlanReservedMicrocredits != 4_000_000 {
					t.Fatalf("subscription reservation lost: %+v", savedOrder)
				}
			})
			abort := errors.New("abort outer transaction")
			err := repo.Transaction(func(tx *Repository) error {
				if err := tx.CreateTaskWithCreditReservation(&task, &order, 5, DefaultAgentMaxRunsPerUser, &PlanQuotaDirective{SubscriptionID: sub.ID}); err != nil {
					return err
				}
				if notified != 0 {
					t.Fatal("task reservation notified before outer commit")
				}
				if rollback {
					return abort
				}
				return nil
			})
			if rollback {
				if !errors.Is(err, abort) || notified != 0 {
					t.Fatalf("rollback err=%v notifications=%d", err, notified)
				}
				for _, item := range []any{&model.Task{}, &model.BillingOrder{}, &model.SubscriptionQuotaGrant{}} {
					var count int64
					if err := db.Model(item).Count(&count).Error; err != nil || count != 0 {
						t.Fatalf("rollback left %T count=%d err=%v", item, count, err)
					}
				}
				return
			}
			if err != nil || notified != 1 {
				t.Fatalf("commit err=%v notifications=%d", err, notified)
			}
			if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily); used != 4_000_000 {
				t.Fatalf("daily quota reservation=%d", used)
			}
		})
	}
}

// 套餐不足：套餐预留到余量上限，剩余部分走账户预留。
func TestReserveBillingOrderSplitsBetweenPlanAndAccount(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 10_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "order-2", UserID: "user-1", IdempotencyKey: "task:t2:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 12_000_000,
		Status: model.BillingStatusReserved,
	}
	if err := repo.CreateTaskWithCreditReservation(&model.Task{ID: "task-2", UserID: "user-1", Status: model.TaskStatusQueued}, &order, 5, DefaultAgentMaxRunsPerUser, &PlanQuotaDirective{SubscriptionID: sub.ID}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.PlanReservedMicrocredits != 10_000_000 {
		t.Fatalf("plan reserved = %d, want 10M", order.PlanReservedMicrocredits)
	}
	account := accountFor(t, db, "user-1")
	if account.AvailableMicrocredits != 8_000_000 || account.ReservedMicrocredits != 2_000_000 {
		t.Fatalf("account split = %+v", account)
	}
	if monthly := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); monthly != 10_000_000 {
		t.Fatalf("monthly used = %d", monthly)
	}
}

// 模型在范围外：全部走账户积分（方案 D-07）。
func TestReserveBillingOrderFallsBackToAccountOutsideScope(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	plan.AllowedScopeJSON = `{"channelIds":["other-channel"],"channelModelIds":[]}`
	if err := db.Model(&model.SubscriptionPlan{}).Where("id = ?", plan.ID).Update("allowed_scope_json", plan.AllowedScopeJSON).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 10_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "order-3", UserID: "user-1", IdempotencyKey: "task:t3:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 3_000_000,
		Status: model.BillingStatusReserved,
	}
	if err := repo.CreateTaskWithCreditReservation(&model.Task{ID: "task-3", UserID: "user-1", Status: model.TaskStatusQueued}, &order, 5, DefaultAgentMaxRunsPerUser, &PlanQuotaDirective{SubscriptionID: sub.ID}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.PlanReservedMicrocredits != 0 {
		t.Fatalf("out-of-scope plan reserved = %d", order.PlanReservedMicrocredits)
	}
	account := accountFor(t, db, "user-1")
	if account.AvailableMicrocredits != 7_000_000 || account.ReservedMicrocredits != 3_000_000 {
		t.Fatalf("account after account-only reserve: %+v", account)
	}
}

// 账户不足整体失败：套餐预留随事务回滚，额度行不留中间态。
func TestReserveBillingOrderRollsBackPlanQuotaOnInsufficientAccount(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	// 日 10M、月 50M 是叠加上限；总额 12M 时套餐最多 10M，账户需 2M。
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 1_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "order-4", UserID: "user-1", IdempotencyKey: "task:t4:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 12_000_000,
		Status: model.BillingStatusReserved,
	}
	err := repo.CreateTaskWithCreditReservation(&model.Task{ID: "task-4", UserID: "user-1", Status: model.TaskStatusQueued}, &order, 5, DefaultAgentMaxRunsPerUser, &PlanQuotaDirective{SubscriptionID: sub.ID})
	if !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("expect ErrInsufficientCredits, got %v", err)
	}
	// 整体失败回滚：额度发放与预留同一事务，回滚后不应留下任何 grant 行。
	var grantCount int64
	if err := db.Model(&model.SubscriptionQuotaGrant{}).Where("subscription_id = ?", sub.ID).Count(&grantCount).Error; err != nil {
		t.Fatal(err)
	}
	if grantCount != 0 {
		t.Fatalf("plan quota grants should roll back, count = %d", grantCount)
	}
}

// 固定金额结算：套餐部分按预留收定，账户部分释放冻结，可用余额不变。
func TestSettleBillingOrderFixedAmountWithPlanSplit(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 10_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "order-5", UserID: "user-1", IdempotencyKey: "task:t5:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 12_000_000,
		Status: model.BillingStatusReserved, PlanSubscriptionID: sub.ID, PlanReservedMicrocredits: 8_000_000,
	}
	// 直接构造预留后的账面：套餐 used=8M，账户 available=10M-4M=6M、reserved=4M。
	ensureGrantsForTest(t, repo, db, plan, sub)
	if err := db.Model(&model.SubscriptionQuotaGrant{}).
		Where("subscription_id = ? AND period_type = ?", sub.ID, model.QuotaPeriodTypeDaily).
		Update("used_microcredits", 8_000_000).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.SubscriptionQuotaGrant{}).
		Where("subscription_id = ? AND period_type = ?", sub.ID, model.QuotaPeriodTypeMonthly).
		Update("used_microcredits", 8_000_000).Error; err != nil {
		t.Fatal(err)
	}
	allocateTestOrder(t, db, sub.ID, order.ID, 8_000_000)
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", "user-1").Updates(map[string]any{
		"available_microcredits": 6_000_000, "reserved_microcredits": 4_000_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrder(order.ID, "provider-1"); err != nil {
		t.Fatalf("settle: %v", err)
	}
	account := accountFor(t, db, "user-1")
	if account.AvailableMicrocredits != 6_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account after settle: %+v", account)
	}
	// 套餐日额度窗口 10M 全部耗尽：used 保持 8M（P 已按预留收定，无释放）。
	if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily); used != 8_000_000 {
		t.Fatalf("daily used after settle = %d", used)
	}
	if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); used != 8_000_000 {
		t.Fatalf("monthly used after settle = %d", used)
	}
}

// 失败退款：套餐与账户各回各池。
func TestRefundBillingOrderRestoresBothPools(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 6_000_000, ReservedMicrocredits: 4_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	ensureGrantsForTest(t, repo, db, plan, sub)
	if err := db.Model(&model.SubscriptionQuotaGrant{}).
		Where("subscription_id = ? AND period_type = ?", sub.ID, model.QuotaPeriodTypeDaily).
		Update("used_microcredits", 8_000_000).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.SubscriptionQuotaGrant{}).
		Where("subscription_id = ? AND period_type = ?", sub.ID, model.QuotaPeriodTypeMonthly).
		Update("used_microcredits", 8_000_000).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "order-6", UserID: "user-1", IdempotencyKey: "task:t6:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 12_000_000,
		Status: model.BillingStatusReserved, PlanSubscriptionID: sub.ID, PlanReservedMicrocredits: 8_000_000,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	allocateTestOrder(t, db, sub.ID, order.ID, 8_000_000)
	if err := repo.RefundBillingOrder(order.ID, "任务失败"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	account := accountFor(t, db, "user-1")
	if account.AvailableMicrocredits != 10_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account after refund: %+v", account)
	}
	if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily); used != 0 {
		t.Fatalf("daily used after refund = %d, want 0", used)
	}
	if used := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); used != 0 {
		t.Fatalf("monthly used after refund = %d, want 0", used)
	}
}

// 同一笔额度同时占用日、月；回退只影响本订单占用的窗口。
func TestQuotaEngineAppliesAndReleasesEveryCap(t *testing.T) {
	_, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 0}).Error; err != nil {
		t.Fatal(err)
	}
	var plan model.SubscriptionPlan
	if err := db.First(&plan, "id = ?", "plan-1").Error; err != nil {
		t.Fatal(err)
	}
	// 总额 60M：日额度限制套餐最多预留 10M，月额度也同时计入 10M。
	order := model.BillingOrder{
		ID: "order-7", UserID: "user-1", IdempotencyKey: "task:t7:k1", ChannelID: "ch-1", ChannelModelID: "cm-1",
		Model: "m", Capability: "image", BillingMode: "fixed_request", AmountMicrocredits: 60_000_000,
		ReservedAmountMicrocredits: 60_000_000, Status: model.BillingStatusReserved,
	}
	reserved, err := reserveTaskPlanQuota(db, &order, &PlanQuotaDirective{SubscriptionID: sub.ID})
	if err != nil {
		t.Fatalf("reserve plan quota: %v", err)
	}
	if reserved != 10_000_000 {
		t.Fatalf("reserved = %d", reserved)
	}
	if daily := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily); daily != 10_000_000 {
		t.Fatalf("daily used = %d", daily)
	}
	if monthly := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); monthly != 10_000_000 {
		t.Fatalf("monthly used = %d", monthly)
	}
	if err := releaseSubscriptionQuota(db, order.ID, 5_000_000); err != nil {
		t.Fatalf("release: %v", err)
	}
	if monthly := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); monthly != 5_000_000 {
		t.Fatalf("monthly used after release = %d", monthly)
	}
	if daily := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily); daily != 5_000_000 {
		t.Fatalf("daily used after release = %d, want 5M", daily)
	}
}

func TestWeeklyAndMonthlyCapsShareEveryCharge(t *testing.T) {
	_, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	plan.QuotaJSON = `{"weekly":{"enabled":true,"amountMicrocredits":10000000},"monthly":{"enabled":true,"amountMicrocredits":25000000}}`
	if err := db.Model(plan).Update("quota_json", plan.QuotaJSON).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	sub.StartAt = now.Add(-8 * 24 * time.Hour)
	sub.ExpireAt = now.Add(31 * 24 * time.Hour)
	if err := db.Model(sub).Updates(map[string]any{"start_at": sub.StartAt, "expire_at": sub.ExpireAt}).Error; err != nil {
		t.Fatal(err)
	}
	reserve := func(id string, at time.Time) int64 {
		t.Helper()
		var amount int64
		if err := db.Transaction(func(tx *gorm.DB) error {
			var err error
			amount, err = reserveSubscriptionQuota(tx, sub, plan, id, 5_000_000, at)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return amount
	}
	if reserve("one", now) != 5_000_000 || reserve("two", now) != 5_000_000 || reserve("three", now) != 0 {
		t.Fatal("the third order must not use plan credits in the same week")
	}
	if weekly := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeWeekly); weekly != 10_000_000 {
		t.Fatalf("weekly used = %d", weekly)
	}
	if monthly := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); monthly != 10_000_000 {
		t.Fatalf("monthly used = %d", monthly)
	}
	if reserve("four", now.Add(7*24*time.Hour)) != 5_000_000 || reserve("five", now.Add(7*24*time.Hour)) != 5_000_000 {
		t.Fatal("weekly cap should reset while monthly usage persists")
	}
	if reserve("six", now.Add(14*24*time.Hour)) != 5_000_000 || reserve("seven", now.Add(14*24*time.Hour)) != 0 {
		t.Fatal("monthly cap should stop the next charge even in a fresh week")
	}
	if monthly := grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly); monthly != 25_000_000 {
		t.Fatalf("monthly used = %d", monthly)
	}
}

func TestTokenSettlementReconcilesPlanAndAccountCharges(t *testing.T) {
	for _, tc := range []struct {
		name          string
		actual        int64
		wantPlan      int64
		wantAccount   int64
		wantAvailable int64
	}{
		{name: "less than reserved", actual: 5_000_000, wantPlan: 5_000_000, wantAvailable: 4_000_000},
		// 超出预授权的差额在窗口有余量时补扣套餐，不再落账户积分。
		{name: "more than reserved", actual: 9_000_000, wantPlan: 9_000_000, wantAccount: 0, wantAvailable: 4_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, db := newSubscriptionBillingRepository(t)
			_, sub := seedPlanWithQuota(t, db)
			if err := db.Create(&model.CreditAccount{UserID: sub.UserID, AvailableMicrocredits: 4_000_000}).Error; err != nil {
				t.Fatal(err)
			}
			order := model.BillingOrder{
				ID: "token-order", UserID: sub.UserID, IdempotencyKey: "token-order", ChannelID: "ch-1",
				Capability: "video", BillingMode: "token", AmountMicrocredits: 7_000_000,
				OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000,
				Status: model.BillingStatusReserved,
			}
			if err := db.Transaction(func(tx *gorm.DB) error {
				return reserveBillingOrder(tx, &order, &PlanQuotaDirective{SubscriptionID: sub.ID})
			}); err != nil {
				t.Fatal(err)
			}
			if order.PlanReservedMicrocredits != 7_000_000 {
				t.Fatalf("plan reserved = %d", order.PlanReservedMicrocredits)
			}
			if err := db.Create(&model.ApiCallLog{
				ID: "usage", BillingOrderID: order.ID, Status: model.ApiCallStatusSucceeded,
				UsageAvailable: true, OutputTokens: tc.actual,
			}).Error; err != nil {
				t.Fatal(err)
			}
			if err := repo.SettleBillingOrder(order.ID, "provider"); err != nil {
				t.Fatal(err)
			}
			if err := db.First(&order, "id = ?", order.ID).Error; err != nil {
				t.Fatal(err)
			}
			if order.ActualAmountMicrocredits != tc.actual || order.PlanConsumedMicrocredits != tc.wantPlan {
				t.Fatalf("settled order = %+v", order)
			}
			for _, period := range []model.QuotaPeriodType{model.QuotaPeriodTypeDaily, model.QuotaPeriodTypeMonthly} {
				if used := grantUsedFor(t, db, sub.ID, period); used != tc.wantPlan {
					t.Fatalf("%s used = %d", period, used)
				}
			}
			account := accountFor(t, db, sub.UserID)
			if account.AvailableMicrocredits != tc.wantAvailable || account.ReservedMicrocredits != 0 {
				t.Fatalf("account = %+v", account)
			}
			entries, total, err := repo.WalletHistory(sub.UserID, "expenses", 10, 0)
			if err != nil || total != 1 || len(entries) != 1 ||
				entries[0].Type != "billing" || entries[0].BillingStatus != model.BillingStatusSettled ||
				entries[0].BillingOrderID != order.ID || entries[0].ReservedMicrocredits != 7_000_000 ||
				entries[0].ChargedMicrocredits != tc.actual || entries[0].PlanAmountMicrocredits != tc.wantPlan ||
				entries[0].AccountAmountMicrocredits != tc.wantAccount {
				t.Fatalf("history = %+v, total=%d, err=%v", entries, total, err)
			}
		})
	}
}

// 结算补扣：实际消耗超出预授权时，窗口余量内优先追加套餐扣减，只有套餐不足的差额才走账户。
func TestTokenSettlementExtendsPlanQuotaBeyondReservation(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: sub.UserID, AvailableMicrocredits: 4_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "token-extend", UserID: sub.UserID, IdempotencyKey: "token-extend", ChannelID: "ch-1",
		Capability: "video", BillingMode: "token", AmountMicrocredits: 7_000_000,
		OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000,
		Status: model.BillingStatusReserved,
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return reserveBillingOrder(tx, &order, &PlanQuotaDirective{SubscriptionID: sub.ID})
	}); err != nil {
		t.Fatal(err)
	}
	// 预授权后其他消耗把各窗口用到只剩 0.5M：补扣 3.5M 只能吃到 0.5M，其余走账户。
	if err := db.Model(&model.SubscriptionQuotaGrant{}).
		Where("subscription_id = ?", sub.ID).
		Update("used_microcredits", 9_500_000).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ApiCallLog{
		ID: "usage-extend", BillingOrderID: order.ID, Status: model.ApiCallStatusSucceeded,
		UsageAvailable: true, OutputTokens: 10_500_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrder(order.ID, "provider"); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&order, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	// 套餐 = 预留 7M + 追加 0.5M；账户 = 3M（可用 4M → 1M）。
	if order.PlanConsumedMicrocredits != 7_500_000 || order.ActualAmountMicrocredits != 10_500_000 {
		t.Fatalf("settled order = %+v", order)
	}
	for _, period := range []model.QuotaPeriodType{model.QuotaPeriodTypeDaily, model.QuotaPeriodTypeMonthly} {
		if used := grantUsedFor(t, db, sub.ID, period); used != 10_000_000 {
			t.Fatalf("%s used = %d", period, used)
		}
	}
	account := accountFor(t, db, sub.UserID)
	if account.AvailableMicrocredits != 1_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account = %+v", account)
	}
}

// 订阅在结算前失效：无法追加套餐扣减，超出部分按既有补扣语义全额走账户。
func TestTokenSettlementFallsBackToAccountWhenSubscriptionExpired(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: sub.UserID, AvailableMicrocredits: 0}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "token-expired", UserID: sub.UserID, IdempotencyKey: "token-expired", ChannelID: "ch-1",
		Capability: "video", BillingMode: "token", AmountMicrocredits: 7_000_000,
		OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000,
		Status: model.BillingStatusReserved,
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return reserveBillingOrder(tx, &order, &PlanQuotaDirective{SubscriptionID: sub.ID})
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.UserSubscription{}).Where("id = ?", sub.ID).
		Update("expire_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ApiCallLog{
		ID: "usage-expired", BillingOrderID: order.ID, Status: model.ApiCallStatusSucceeded,
		UsageAvailable: true, OutputTokens: 9_000_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrder(order.ID, "provider"); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&order, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if order.PlanConsumedMicrocredits != 7_000_000 || order.ActualAmountMicrocredits != 9_000_000 {
		t.Fatalf("settled order = %+v", order)
	}
	// 账户预留为 0，补扣 2M 直接扣可用，沿用允许负可用的现行补扣语义。
	account := accountFor(t, db, sub.UserID)
	if account.AvailableMicrocredits != -2_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account = %+v", account)
	}
}

func TestQuotaReleaseUsesOriginalDailyWindow(t *testing.T) {
	_, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	oldTime := sub.StartAt.Add(time.Hour)
	newTime := oldTime.Add(24 * time.Hour)
	for _, item := range []struct {
		id     string
		at     time.Time
		amount int64
	}{{"old-order", oldTime, 5_000_000}, {"new-order", newTime, 4_000_000}} {
		if err := db.Transaction(func(tx *gorm.DB) error {
			reserved, err := reserveSubscriptionQuota(tx, sub, plan, item.id, item.amount, item.at)
			if err == nil && reserved != item.amount {
				return ErrBillingStateConflict
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return releaseSubscriptionQuota(tx, "old-order", 5_000_000) }); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		period model.QuotaPeriodType
		at     time.Time
		want   int64
	}{{model.QuotaPeriodTypeDaily, oldTime, 0}, {model.QuotaPeriodTypeDaily, newTime, 4_000_000}, {model.QuotaPeriodTypeMonthly, newTime, 4_000_000}} {
		key, _, _, _ := sub.PeriodWindow(item.period, item.at)
		var grant model.SubscriptionQuotaGrant
		if err := db.Where("subscription_id = ? AND period_type = ? AND period_key = ?", sub.ID, item.period, key).First(&grant).Error; err != nil {
			t.Fatal(err)
		}
		if grant.UsedMicrocredits != item.want {
			t.Fatalf("%s %s used = %d", item.period, key, grant.UsedMicrocredits)
		}
	}
}

func TestRestoredRefundedPlanOrderChargesAccountOnly(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	_, sub := seedPlanWithQuota(t, db)
	if err := db.Create(&model.CreditAccount{UserID: sub.UserID, AvailableMicrocredits: 10_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "restored-plan-order", UserID: sub.UserID, IdempotencyKey: "restored-plan-order",
		BillingMode: "fixed_request", AmountMicrocredits: 6_000_000, Status: model.BillingStatusReserved,
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return reserveBillingOrder(tx, &order, &PlanQuotaDirective{SubscriptionID: sub.ID})
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.RefundBillingOrder(order.ID, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := repo.RestoreRefundedBillingOrder(order.ID, "provider"); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&order, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if order.PlanConsumedMicrocredits != 0 || order.ActualAmountMicrocredits != 6_000_000 ||
		accountFor(t, db, sub.UserID).AvailableMicrocredits != 4_000_000 ||
		grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeDaily) != 0 ||
		grantUsedFor(t, db, sub.ID, model.QuotaPeriodTypeMonthly) != 0 {
		t.Fatalf("restored order = %+v", order)
	}
	entries, total, err := repo.WalletHistory(sub.UserID, "consume", 10, 0)
	if err != nil || total != 1 || len(entries) != 1 || entries[0].PlanAmountMicrocredits != 0 {
		t.Fatalf("history = %+v, total=%d, err=%v", entries, total, err)
	}
}

func allocateTestOrder(t *testing.T, db *gorm.DB, subscriptionID string, orderID string, amount int64) {
	t.Helper()
	var grants []model.SubscriptionQuotaGrant
	if err := db.Where("subscription_id = ?", subscriptionID).Find(&grants).Error; err != nil {
		t.Fatal(err)
	}
	for _, grant := range grants {
		if err := db.Create(&model.SubscriptionQuotaAllocation{
			BillingOrderID: orderID, GrantID: grant.ID,
			ReservedMicrocredits: amount, AppliedMicrocredits: amount,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// 单生效订阅：同套餐顺延保留锚点；异套餐替换旧行置 replaced。
func TestGrantUserSubscriptionRenewsAndReplaces(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	plan, sub := seedPlanWithQuota(t, db)
	expireBefore := sub.ExpireAt

	// 同套餐顺延。
	result, _, err := repo.GrantUserSubscription("user-1", SubscriptionGrantRequest{PlanID: plan.ID, Source: model.SubscriptionSourcePurchase, ValidityDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	if result.Action != "renewed" || result.DeferredUntil == nil {
		t.Fatalf("renew result: %+v", result)
	}
	if !result.DeferredUntil.Equal(expireBefore.AddDate(0, 0, 30)) {
		t.Fatalf("deferred = %v, want %v", result.DeferredUntil, expireBefore.AddDate(0, 0, 30))
	}
	var activeCount int64
	db.Model(&model.UserSubscription{}).Where("user_id = ? AND status = ?", "user-1", model.SubscriptionStatusActive).Count(&activeCount)
	if activeCount != 1 {
		t.Fatalf("active subscriptions = %d", activeCount)
	}

	// 异套餐替换。
	other := model.SubscriptionPlan{ID: "plan-2", Name: "Max", Status: 0}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	result, saved, err := repo.GrantUserSubscription("user-1", SubscriptionGrantRequest{PlanID: other.ID, Source: model.SubscriptionSourcePurchase, ValidityDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	if result.Action != "replaced" || saved.PlanID != other.ID {
		t.Fatalf("replace result: %+v saved plan=%s", result, saved.PlanID)
	}
	var replaced model.UserSubscription
	if err := db.First(&replaced, "id = ?", sub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if replaced.Status != model.SubscriptionStatusReplaced {
		t.Fatalf("old subscription status = %s", replaced.Status)
	}
}

// 限购计数：credited 契餐订单按窗口计数。
func TestCountPlanPurchasesByWindow(t *testing.T) {
	repo, db := newSubscriptionBillingRepository(t)
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	rows := []model.PaymentOrder{
		{ID: "p1", UserID: "user-1", IdempotencyKey: "k1", MerchantOrderNo: "m1", OrderKind: model.PaymentOrderKindPlan, PlanSpecID: "spec-1", AmountFen: 3000, Status: model.PaymentOrderCredited, CreatedAt: now.AddDate(0, 0, -2), UpdatedAt: now},
		{ID: "p2", UserID: "user-1", IdempotencyKey: "k2", MerchantOrderNo: "m2", OrderKind: model.PaymentOrderKindPlan, PlanSpecID: "spec-1", AmountFen: 3000, Status: model.PaymentOrderCredited, CreatedAt: now.AddDate(0, 0, -40), UpdatedAt: now},
		{ID: "p3", UserID: "user-1", IdempotencyKey: "k3", MerchantOrderNo: "m3", OrderKind: model.PaymentOrderKindPlan, PlanSpecID: "spec-1", AmountFen: 3000, Status: model.PaymentOrderClosed, CreatedAt: now, UpdatedAt: now},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	total, err := repo.CountPlanPurchases("user-1", "spec-1", nil)
	if err != nil || total != 2 {
		t.Fatalf("total purchases = %d err = %v", total, err)
	}
	monthly, err := repo.CountPlanPurchases("user-1", "spec-1", &monthStart)
	if err != nil || monthly != 1 {
		t.Fatalf("monthly purchases = %d err = %v", monthly, err)
	}
}
