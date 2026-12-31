package app

import (
	"testing"

	"yingce/backend/internal/model"
)

// 人工结算在资金事务提交后若审计写入失败，核对依据必须与审计一起回滚；
// 对已终态订单再次提交同一核对动作必须补写依据与审计，且不能重复扣款。
func TestResolveBillingOrderSettleBackfillsResolutionAfterAuditFailure(t *testing.T) {
	db, repo := wp03OpenTestDB(t,
		&model.BillingOrder{}, &model.CreditAccount{}, &model.CreditLedgerEntry{},
		&model.AdminAuditEvent{}, &model.User{},
	)
	account := model.CreditAccount{ID: model.PersonalCreditAccountID("u-bill-settle"), UserID: "u-bill-settle", Kind: model.CreditAccountPersonal, AvailableMicrocredits: 1000, ReservedMicrocredits: 500}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	order := model.BillingOrder{
		ID: "bill-manual-settle-1", UserID: "u-bill-settle", BillingAccountID: account.ID, TaskID: "task-bill-settle-1", IdempotencyKey: "idem-bill-settle-1",
		Status: model.BillingStatusUncertain, BillingMode: "fixed", AmountMicrocredits: 100, ReservedAmountMicrocredits: 100,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repo, dataDir: t.TempDir()}
	admin := &model.User{ID: "admin-settle-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}

	// 注入审计写失败：资金已结算提交，但核对依据和审计必须一起回滚。
	if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolveBillingOrder(admin, order.ID, "settle", "人工核对结算"); err == nil {
		t.Fatal("expected error when post-settle audit write fails")
	}
	afterFirst, err := repo.BillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterFirst.Status != model.BillingStatusSettled {
		t.Fatalf("settle should have committed: %+v", afterFirst)
	}
	if afterFirst.ResolutionNote != "" {
		t.Fatalf("resolution note must roll back atomically with failed audit, got %q", afterFirst.ResolutionNote)
	}

	// 恢复审计表后再次提交同一人工结算：必须补写核对依据与审计，且不再重复扣款。
	if err := db.AutoMigrate(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	recovered, err := s.resolveBillingOrder(admin, order.ID, "settle", "人工核对结算")
	if err != nil {
		t.Fatalf("retry after post-settle audit failure must succeed instead of state rejection: %v", err)
	}
	if recovered.ResolutionNote != "人工核对结算" || recovered.ResolvedBy != admin.ID {
		t.Fatalf("resolution not recorded on retry: %+v", recovered)
	}
	var auditCount int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ? AND target_id = ? AND metadata_json LIKE ?", "billing.resolve", order.UserID, "%"+order.ID+"%").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("expected exactly 1 resolution audit event, got %d (%v)", auditCount, err)
	}
	var consumeCount int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerConsume).Count(&consumeCount).Error; err != nil || consumeCount != 1 {
		t.Fatalf("settle must not run twice on retry: consume ledger=%d err=%v", consumeCount, err)
	}

	// 同一动作与依据重复提交必须幂等：不追加审计，也不再动账。
	if _, err := s.resolveBillingOrder(admin, order.ID, "settle", "人工核对结算"); err != nil {
		t.Fatalf("idempotent retry of a recorded resolution must succeed: %v", err)
	}
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ? AND target_id = ? AND metadata_json LIKE ?", "billing.resolve", order.UserID, "%"+order.ID+"%").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("idempotent retry must not append another audit event, got %d (%v)", auditCount, err)
	}
	if err := db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerConsume).Count(&consumeCount).Error; err != nil || consumeCount != 1 {
		t.Fatalf("idempotent retry must not charge again: consume ledger=%d err=%v", consumeCount, err)
	}

	// 已记录核对依据后，另一条依据不能覆盖既有核对记录。
	if _, err := s.resolveBillingOrder(admin, order.ID, "settle", "另一条依据"); err == nil {
		t.Fatal("a different resolution note must not overwrite the recorded one")
	}
	saved, err := repo.BillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ResolutionNote != "人工核对结算" || saved.ResolvedBy != admin.ID {
		t.Fatalf("recorded resolution was overwritten: %+v", saved)
	}
}
