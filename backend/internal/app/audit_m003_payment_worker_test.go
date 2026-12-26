package app

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

func m003OpenTestDB(t *testing.T, models ...any) (*gorm.DB, *repository.Repository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "m003.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db, repository.New(db)
}

func m003CaptureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	previous := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(previous) })
	return buf
}

func TestM003DrainPaymentNotificationsLogsRetryWriteFailure(t *testing.T) {
	db, repo := m003OpenTestDB(t, &model.PaymentNotification{})
	notification := model.PaymentNotification{
		ID: "notif-m003", ProviderID: "prov-m003", PaymentOrderID: "ord-m003",
		Status: model.PaymentNotificationPending, NextAttemptAt: time.Now().Add(-time.Second),
		NormalizedJSON: "{not-json",
	}
	if err := db.Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER m003_block_notification_update BEFORE UPDATE ON payment_notifications BEGIN SELECT RAISE(ABORT, 'm003 notification write boom'); END;`).Error; err != nil {
		t.Fatal(err)
	}

	logs := m003CaptureLogs(t)
	s := &Service{repo: repo}
	s.drainPaymentNotifications()

	output := logs.String()
	for _, want := range []string{"payment notification retry write failed", "notification_id=notif-m003", "provider=prov-m003", "error_type="} {
		if !strings.Contains(output, want) {
			t.Fatalf("expected retry write failure log to contain %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "m003 notification write boom") {
		t.Fatalf("log must record only error type, not the raw write error:\n%s", output)
	}
	var saved model.PaymentNotification
	if err := db.First(&saved, "id = ?", notification.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Attempts != 0 || saved.NextAttemptAt.After(time.Now()) {
		t.Fatalf("failed retry write must leave notification due at attempts=0: %+v", saved)
	}
}

func TestM003ReconcileExpiredPaymentOrdersLogsRestoreWriteFailure(t *testing.T) {
	db, repo := m003OpenTestDB(t, &model.PaymentOrder{})
	order := model.PaymentOrder{
		ID: "ord-m003", UserID: "u-m003", IdempotencyKey: "idem-m003", MerchantOrderNo: "MM003",
		ProviderID: "prov-m003", ProviderConfigID: "cfg-missing",
		Status: model.PaymentOrderPending, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		ExpiresAt: time.Now().Add(-time.Minute),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER m003_block_order_restore BEFORE UPDATE ON payment_orders WHEN NEW.status = 'pending' BEGIN SELECT RAISE(ABORT, 'm003 restore write boom'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	registry, err := payment.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}

	logs := m003CaptureLogs(t)
	s := &Service{repo: repo, paymentRegistry: registry}
	s.reconcileExpiredPaymentOrders(context.Background())

	output := logs.String()
	for _, want := range []string{"payment order restore closing failed", "order_id=ord-m003", "provider=prov-m003", "error_type="} {
		if !strings.Contains(output, want) {
			t.Fatalf("expected restore failure log to contain %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "m003 restore write boom") {
		t.Fatalf("log must record only error type, not the raw write error:\n%s", output)
	}
	saved, err := repo.PaymentOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != model.PaymentOrderClosing {
		t.Fatalf("failed restore must leave order in closing: %+v", saved)
	}
}
