package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestAdminCreateUniversalRedeemBatch(t *testing.T) {
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.User{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.CreditExpiringGrant{}, &model.BillingOrder{}, &model.PaymentOrder{}, &model.Task{}, &model.LogicalModel{}, &model.ChannelModel{}, &model.RedeemBatch{}, &model.RedeemCode{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db), dataDir: t.TempDir()}
	admin := &model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "user-1", Username: "user", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}

	var request CreateRedeemBatchRequest
	if err := json.Unmarshal([]byte(`{"amountMicrocredits":300000000,"count":2,"note":"图片体验券","onePerUser":true,"allowedCapability":"image"}`), &request); err != nil {
		t.Fatal(err)
	}
	created, err := svc.AdminCreateRedeemBatch(admin, request)
	if err != nil {
		t.Fatalf("AdminCreateRedeemBatch() error = %v", err)
	}

	page, err := svc.AdminRedeemBatchPage(admin, AdminListQuery{Page: 1, Limit: 10})
	if err != nil || len(page.Batches) != 1 {
		t.Fatalf("AdminRedeemBatchPage() got batches=%+v err=%v", page, err)
	}

	account, err := svc.RedeemCredits(user, created.Codes[0], "127.0.0.1")
	if err != nil {
		t.Fatalf("RedeemCredits() error = %v", err)
	}
	if account.Account == nil || account.Account.AvailableMicrocredits != 300_000_000 {
		t.Fatalf("redeemed image account = %+v, want available=300000000", account)
	}

	wallet, err := svc.Wallet(user, "income", 1, 10)
	if err != nil || len(wallet.Entries) == 0 {
		t.Fatalf("Wallet() entries=%+v err=%v", wallet, err)
	}
	note := wallet.Entries[0].Note
	if note != "兑换码充值" {
		t.Fatalf("wallet income note = %q, want 兑换码充值", note)
	}
}
