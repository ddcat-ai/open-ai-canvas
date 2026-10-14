package database

import (
	"reflect"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestBusinessMigrationPreservesUpstream54DataAndLedger(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{ID: "keep-admin", Username: "keep_admin", DisplayName: "Keep admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		{ID: "keep-user", Username: "keep_user", Role: model.UserRoleUser, Status: model.UserStatusActive},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	balance := model.CreditAccount{UserID: users[0].ID, AvailableMicrocredits: 110_000_000, ReservedMicrocredits: 5_000_000}
	if err := db.Create(&balance).Error; err != nil {
		t.Fatal(err)
	}
	bill := model.BillingOrder{ID: "keep-bill", UserID: users[0].ID, IdempotencyKey: "keep-bill", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 1234}
	if err := db.Create(&bill).Error; err != nil {
		t.Fatal(err)
	}
	ledger := model.CreditLedgerEntry{
		ID: "keep-ledger", UserID: users[0].ID, Type: model.CreditLedgerConsume,
		AmountMicrocredits: -1234, AvailableDeltaMicrocredits: -1234,
		AvailableAfterMicrocredits: balance.AvailableMicrocredits, BillingOrderID: bill.ID,
		Note: "Preserve historical charge",
	}
	if err := db.Create(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&ledger, "id = ?", ledger.ID).Error; err != nil {
		t.Fatal(err)
	}
	canvas := model.CanvasProject{
		ID: "keep-canvas", UserID: users[0].ID, Title: "Keep canvas",
		PayloadJSON: `{"nodes":{},"connections":[]}`, Revision: 7,
	}
	if err := db.Create(&canvas).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&canvas, "id = ?", canvas.ID).Error; err != nil {
		t.Fatal(err)
	}
	for _, entity := range []any{&model.SubscriptionQuotaAllocation{}, &model.SubscriptionQuotaGrant{}, &model.UserSubscription{}, &model.SubscriptionPlanSpec{}, &model.SubscriptionPlan{}, &model.InviteRecord{}, &model.RewardAccount{}, &model.InviteRewardRecord{}, &model.WithdrawRequest{}, &model.WithdrawAccount{}, &model.TransferRecord{}} {
		if err := db.Migrator().DropTable(entity); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("DROP INDEX IF EXISTS idx_users_invite_code_nonempty").Error; err != nil {
		t.Fatal(err)
	}
	for _, entity := range []struct {
		model  any
		fields []string
	}{
		{&model.User{}, []string{"InviteCode"}},
		{&model.OAuthState{}, []string{"InviteCode", "AgreeToTerms"}},
		{&model.Task{}, []string{"Priority"}},
		{&model.BillingOrder{}, []string{"PlanSubscriptionID", "PlanReservedMicrocredits", "PlanConsumedMicrocredits"}},
		{&model.RedeemBatch{}, []string{"PrizeType", "PlanID", "SpecID"}},
		{&model.PaymentOrder{}, []string{"OrderKind", "PlanSpecID"}},
		{&model.LogicalModel{}, []string{"EarlyAccess"}},
	} {
		for _, field := range entity.fields {
			if err := db.Migrator().DropColumn(entity.model, field); err != nil {
				t.Fatalf("drop %T.%s: %v", entity.model, field, err)
			}
		}
	}
	if err := db.Where("version > ?", 54).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	var before []schemaMigration
	if err := db.Order("version").Find(&before).Error; err != nil {
		t.Fatal(err)
	}
	var issuedCodes []string
	for attempt := 0; attempt < 2; attempt++ {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
		if err := RequireSchemaVersion(db); err != nil {
			t.Fatal(err)
		}
		var after []schemaMigration
		if err := db.Where("version <= ?", 54).Order("version").Find(&after).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Fatal("existing upstream migration identities or timestamps changed")
		}
		var account model.CreditAccount
		if err := db.First(&account, "user_id = ?", users[0].ID).Error; err != nil {
			t.Fatal(err)
		}
		if account.AvailableMicrocredits != balance.AvailableMicrocredits || account.ReservedMicrocredits != balance.ReservedMicrocredits {
			t.Fatalf("credit account changed: %+v", account)
		}
		var migrated []model.User
		if err := db.Order("id").Find(&migrated).Error; err != nil {
			t.Fatal(err)
		}
		if len(migrated) != 2 || migrated[0].Username != users[0].Username || migrated[0].Role != model.UserRoleAdmin {
			t.Fatalf("user identity changed: %+v", migrated)
		}
		codes := []string{migrated[0].InviteCode, migrated[1].InviteCode}
		if len(codes[0]) != 8 || len(codes[1]) != 8 || codes[0] == codes[1] {
			t.Fatalf("invalid backfilled invite codes: %+v", codes)
		}
		if attempt == 0 {
			issuedCodes = codes
		} else if !reflect.DeepEqual(issuedCodes, codes) {
			t.Fatal("rerunning migrations changed invite codes")
		}
		var migratedBill model.BillingOrder
		if err := db.First(&migratedBill, "id = ?", bill.ID).Error; err != nil {
			t.Fatal(err)
		}
		if migratedBill.ActualAmountMicrocredits != bill.ActualAmountMicrocredits || migratedBill.PlanReservedMicrocredits != 0 || migratedBill.PlanConsumedMicrocredits != 0 {
			t.Fatalf("legacy billing changed: %+v", migratedBill)
		}
		var migratedLedger model.CreditLedgerEntry
		if err := db.First(&migratedLedger, "id = ?", ledger.ID).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(ledger, migratedLedger) {
			t.Fatal("historical credit ledger was rewritten")
		}
		var migratedCanvas model.CanvasProject
		if err := db.First(&migratedCanvas, "id = ?", canvas.ID).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(canvas, migratedCanvas) {
			t.Fatal("existing canvas content or revision changed")
		}
	}
	for _, entity := range []any{&model.SubscriptionPlan{}, &model.SubscriptionPlanSpec{}, &model.UserSubscription{}, &model.SubscriptionQuotaGrant{}, &model.SubscriptionQuotaAllocation{}, &model.InviteRecord{}, &model.RewardAccount{}, &model.InviteRewardRecord{}, &model.WithdrawRequest{}, &model.WithdrawAccount{}, &model.TransferRecord{}} {
		if !db.Migrator().HasTable(entity) {
			t.Fatalf("missing business table %T", entity)
		}
	}
}

func TestSubscriptionQuotaCapMigrationRebuildsUsageIdempotently(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.BillingOrder{}, &model.CreditLedgerEntry{}, &model.SubscriptionQuotaGrant{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	grants := []model.SubscriptionQuotaGrant{
		{ID: "weekly", SubscriptionID: "sub", UserID: "user", PeriodType: model.QuotaPeriodTypeWeekly, PeriodKey: "w0", PeriodStartAt: now.Add(-time.Hour), PeriodEndAt: now.Add(time.Hour), GrantedMicrocredits: 10_000_000},
		{ID: "monthly", SubscriptionID: "sub", UserID: "user", PeriodType: model.QuotaPeriodTypeMonthly, PeriodKey: "m0", PeriodStartAt: now.Add(-time.Hour), PeriodEndAt: now.Add(time.Hour), GrantedMicrocredits: 8_000_000},
	}
	if err := db.Create(&grants).Error; err != nil {
		t.Fatal(err)
	}
	orders := []model.BillingOrder{
		{ID: "settled", UserID: "user", IdempotencyKey: "settled", PlanSubscriptionID: "sub", PlanReservedMicrocredits: 5_000_000, ActualAmountMicrocredits: 5_000_000, Status: model.BillingStatusSettled, CreatedAt: now},
		{ID: "running", UserID: "user", IdempotencyKey: "running", PlanSubscriptionID: "sub", PlanReservedMicrocredits: 4_000_000, Status: model.BillingStatusRunning, CreatedAt: now},
		{ID: "refunded", UserID: "user", IdempotencyKey: "refunded", PlanSubscriptionID: "sub", PlanReservedMicrocredits: 3_000_000, Status: model.BillingStatusRefunded, CreatedAt: now},
		{ID: "restored", UserID: "user", IdempotencyKey: "restored", PlanSubscriptionID: "sub", PlanReservedMicrocredits: 2_000_000, ActualAmountMicrocredits: 2_000_000, Status: model.BillingStatusSettled, CreatedAt: now},
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CreditLedgerEntry{ID: "restored-account", UserID: "user", Type: model.CreditLedgerConsume, BillingOrderID: "restored", AmountMicrocredits: -2_000_000, AvailableDeltaMicrocredits: -2_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := db.Transaction(migrateSubscriptionQuotaCaps); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"weekly", "monthly"} {
		var grant model.SubscriptionQuotaGrant
		if err := db.First(&grant, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if grant.UsedMicrocredits != 9_000_000 {
			t.Fatalf("%s usage = %d", id, grant.UsedMicrocredits)
		}
	}
	var settled, restored model.BillingOrder
	if err := db.First(&settled, "id = ?", "settled").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&restored, "id = ?", "restored").Error; err != nil {
		t.Fatal(err)
	}
	if settled.PlanConsumedMicrocredits != 5_000_000 || restored.PlanConsumedMicrocredits != 0 {
		t.Fatalf("settled=%d restored=%d", settled.PlanConsumedMicrocredits, restored.PlanConsumedMicrocredits)
	}
	var allocationCount int64
	if err := db.Model(&model.SubscriptionQuotaAllocation{}).Count(&allocationCount).Error; err != nil {
		t.Fatal(err)
	}
	if allocationCount != 8 {
		t.Fatalf("allocations = %d", allocationCount)
	}
}
