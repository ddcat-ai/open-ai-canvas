package app

import (
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWalletLedgerNotesPreserveBusinessTextAndHideDiagnostics(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.SystemSetting{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}, &model.PaymentOrder{}, &model.CreditExpiringGrant{}, &model.Task{}, &model.LogicalModel{}, &model.ChannelModel{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	user := &model.User{ID: "wallet-user", Username: "wallet-user", Role: model.UserRoleUser, Status: model.UserStatusActive}
	admin := &model.User{ID: "wallet-admin", Username: "wallet-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	for _, row := range []*model.User{user, admin} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		id        string
		entryType model.CreditLedgerType
		note      string
		want      string
	}{
		{"topup-500", model.CreditLedgerPaymentTopup, "500 积分充值包", "500 积分充值包"},
		{"topup-401", model.CreditLedgerPaymentTopup, "401 积分充值包", "401 积分充值包"},
		{"topup-403", model.CreditLedgerPaymentTopup, "403 积分充值包", "403 积分充值包"},
		{"topup-404", model.CreditLedgerPaymentTopup, "404 积分充值包", "404 积分充值包"},
		{"topup-429", model.CreditLedgerPaymentTopup, "429 积分充值包", "429 积分充值包"},
		{"admin-grant", model.CreditLedgerAdminGrant, "管理员补发 503 积分", "管理员补发 503 积分"},
		{"redacted", model.CreditLedgerAdminGrant, "活动奖励 https://private.test/v1?token=secret task_private123；上游：request_id=private", "活动奖励 [链接已隐藏] [任务标识已隐藏]"},
		{"refund", model.CreditLedgerRefund, "HTTP 503", taskErrorUnavailableMessage},
		{"refund-diagnostics", model.CreditLedgerRefund, "任务失败（task_private123）；上游：https://private.test", "任务失败（[任务标识已隐藏]）"},
		{"refund-difference", model.CreditLedgerRefund, "Token 预授权差额退回", "Token 预授权差额退回"},
		{"empty", model.CreditLedgerConsume, "", ""},
	}
	for _, tt := range cases {
		entry := model.CreditLedgerEntry{ID: tt.id, UserID: user.ID, Type: tt.entryType, Note: tt.note}
		if err := db.Create(&entry).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &Service{repo: repository.New(db)}
	for _, reader := range []struct {
		name string
		read func() (*WalletSummary, error)
	}{
		{"user", func() (*WalletSummary, error) {
			page, err := svc.Wallet(user, "", 1, 100)
			return (*WalletSummary)(page), err
		}},
		{"admin", func() (*WalletSummary, error) { return svc.AdminUserLedger(admin, user.ID, "", 1, 100) }},
	} {
		t.Run(reader.name, func(t *testing.T) {
			page, err := reader.read()
			if err != nil {
				t.Fatal(err)
			}
			notes := make(map[string]string, len(page.Entries))
			for _, entry := range page.Entries {
				notes[entry.ID] = entry.Note
			}
			for _, tt := range cases {
				t.Run(tt.id, func(t *testing.T) {
					if got, exists := notes[tt.id]; !exists || got != tt.want {
						t.Errorf("ledger note = %q (exists %v), want %q", got, exists, tt.want)
					}
				})
			}
		})
	}
	for _, tt := range cases {
		var stored model.CreditLedgerEntry
		if err := db.First(&stored, "id = ?", tt.id).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Note != tt.note {
			t.Errorf("stored note %s was changed to %q", tt.id, stored.Note)
		}
	}
}
