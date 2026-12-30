package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestResolveBillingOrderRecoversWhenAuditOrResolutionFails(t *testing.T) {
	db, repo := wp03OpenTestDB(t,
		&model.BillingOrder{}, &model.CreditAccount{}, &model.CreditLedgerEntry{},
		&model.AdminAuditEvent{}, &model.User{},
	)
	account := model.CreditAccount{ID: model.PersonalCreditAccountID("u-bill"), UserID: "u-bill", Kind: model.CreditAccountPersonal, AvailableMicrocredits: 1000, ReservedMicrocredits: 500}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "bill-manual-1", UserID: "u-bill", BillingAccountID: account.ID, TaskID: "task-bill-1", IdempotencyKey: "idem-bill-1",
		Status: model.BillingStatusUncertain, BillingMode: "fixed", AmountMicrocredits: 100, ReservedAmountMicrocredits: 100,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repo, dataDir: t.TempDir()}
	admin := &model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}

	// Inject audit write failure after refund transaction has committed.
	if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	_, err := s.resolveBillingOrder(admin, order.ID, "refund", "人工核对退款")
	if err == nil {
		t.Fatal("expected error when post-refund audit write fails")
	}
	afterFirst, err := repo.BillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterFirst.Status != model.BillingStatusRefunded {
		t.Fatalf("refund should have committed: %+v", afterFirst)
	}
	if afterFirst.ResolutionNote != "" {
		t.Fatalf("resolution note must roll back atomically with failed audit, got %q", afterFirst.ResolutionNote)
	}

	// Restore audit table and retry the same manual resolution.
	if err := db.AutoMigrate(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	recovered, err := s.resolveBillingOrder(admin, order.ID, "refund", "人工核对退款")
	if err != nil {
		t.Fatalf("retry after post-refund audit failure must succeed instead of state rejection: %v", err)
	}
	if recovered.ResolutionNote != "人工核对退款" || recovered.ResolvedBy != admin.ID {
		t.Fatalf("resolution not recorded on retry: %+v", recovered)
	}
	var auditCount int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ? AND target_id = ? AND metadata_json LIKE ?", "billing.resolve", order.UserID, "%"+order.ID+"%").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("expected exactly 1 resolution audit event, got %d (%v)", auditCount, err)
	}
	var refundLedgerCount int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerRefund).Count(&refundLedgerCount).Error; err != nil || refundLedgerCount != 1 {
		t.Fatalf("refund must not run twice on retry: ledger=%d err=%v", refundLedgerCount, err)
	}
}

func TestAdminCreditEndpointsRejectExcessiveAmounts(t *testing.T) {
	db, repo := wp03OpenTestDB(t, &model.User{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.RedeemBatch{}, &model.RedeemCode{}, &model.AdminAuditEvent{})
	s := &Service{repo: repo, dataDir: t.TempDir()}
	admin := &model.User{ID: "admin-2", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	const maxBalance = int64(9_007_199_254_740_991)

	if _, err := s.AdminCreateRedeemBatch(admin, CreateRedeemBatchRequest{AmountMicrocredits: maxBalance, Count: 1}); err == nil {
		t.Fatal("AdminCreateRedeemBatch must reject amounts at or beyond Number.MAX_SAFE_INTEGER")
	}

	if err := db.Create(&model.User{ID: "target-u", Username: "target", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	acc := model.CreditAccount{UserID: "target-u", AvailableMicrocredits: maxBalance - 10}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdminAdjustCredits(admin, "target-u", AdminCreditAdjustmentRequest{AmountMicrocredits: 50, Note: "too much"}); err == nil {
		t.Fatal("AdminAdjustCredits must fail when balance would exceed max safe integer")
	} else if errors.Is(err, repository.ErrInsufficientCredits) {
		t.Fatalf("overflow must not be reported as insufficient credits: %v", err)
	}
}
