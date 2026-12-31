package app

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
)

type wp03LockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *wp03LockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *wp03LockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type wp03BillFailProvider struct {
	payment.Provider
	id string
}

func (p *wp03BillFailProvider) Descriptor() payment.Descriptor {
	return payment.Descriptor{ID: p.id, PluginID: "plugin-bill-fail"}
}

func (p *wp03BillFailProvider) ValidateConfig(payment.Config) error { return nil }

func (p *wp03BillFailProvider) DownloadTradeBill(context.Context, payment.Config, time.Time) ([]payment.BillRecord, error) {
	return nil, &payment.ProviderError{Code: "bill_download_failed", Message: "上游账单下载失败 503", Temporary: true}
}

func TestDailyPaymentReconciliationLogsReasonAndAlertsOnce(t *testing.T) {
	db, repo := wp03OpenTestDB(t,
		&model.PaymentProviderConfig{}, &model.PaymentReconciliationRun{}, &model.PaymentReconciliationItem{},
		&model.PaymentOrder{}, &model.AdminAuditEvent{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.ReferralBinding{},
	)
	const providerID = "test-bill-fail-provider"
	if err := db.Create(&model.PaymentProviderConfig{ID: "cfg-bf", ProviderID: providerID, PluginID: "plugin-bill-fail", Version: 1, Enabled: true, ConfigCipher: `{"k":"v"}`}).Error; err != nil {
		t.Fatal(err)
	}
	registry, err := payment.NewRegistry(&wp03BillFailProvider{id: providerID})
	if err != nil {
		t.Fatal(err)
	}
	fixedNow := time.Date(2026, 12, 10, 11, 0, 0, 0, paymentBillLocation)
	prevNow := paymentReconciliationNow
	paymentReconciliationNow = func() time.Time { return fixedNow }
	t.Cleanup(func() { paymentReconciliationNow = prevNow })

	buf := &wp03LockedBuffer{}
	prevWriter := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(prevWriter) })

	s := &Service{repo: repo, paymentRegistry: registry, dataDir: t.TempDir()}
	s.maybeRunDailyPaymentReconciliation(context.Background())
	s.maybeRunDailyPaymentReconciliation(context.Background())

	logs := buf.String()
	yesterday := fixedNow.AddDate(0, 0, -1).Format(time.DateOnly)
	for _, want := range []string{"bill_download_failed", "上游账单下载失败 503", providerID, yesterday} {
		if !strings.Contains(logs, want) {
			t.Fatalf("expected reconciliation logs to contain %q:\n%s", want, logs)
		}
	}
	var alerts int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", "payment_reconciliation_alert", providerID+":"+yesterday).Count(&alerts).Error; err != nil {
		t.Fatal(err)
	}
	if alerts != 1 {
		t.Fatalf("expected exactly 1 persisted alert per provider+date, got %d", alerts)
	}
}

func TestPaymentSafeDiagnosticDoesNotLeakKeys(t *testing.T) {
	err := &payment.ProviderError{Code: "epay_transport_error", Message: "网络请求失败", Cause: errors.New("Get https://gw.example/api.php?key=super-secret")}
	diagnostic := paymentSafeDiagnostic(err)
	if !strings.Contains(diagnostic, "epay_transport_error") || strings.Contains(diagnostic, "super-secret") {
		t.Fatalf("unsafe provider diagnostic: %s", diagnostic)
	}
	plain := paymentSafeDiagnostic(errors.New("dial failed url=https://gw.example/q?key=super-secret\nnext line"))
	if strings.Contains(plain, "super-secret") || strings.Contains(plain, "\n") {
		t.Fatalf("unsafe plain diagnostic: %s", plain)
	}
}

func TestPaymentReconciliationDatesStopsAutoRetryAfterWindow(t *testing.T) {
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, paymentBillLocation)
	yesterday := now.AddDate(0, 0, -1)
	staleDate := yesterday.AddDate(0, 0, -1).Format(time.DateOnly)
	dates := paymentReconciliationDates(yesterday.AddDate(0, 0, -5), yesterday, now.Add(-30*time.Minute), []model.PaymentReconciliationRun{
		{BillDate: staleDate, Status: model.PaymentReconciliationFailed, CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now.Add(-time.Hour)},
	})
	for _, date := range dates {
		if date == staleDate {
			t.Fatalf("failed run older than retry window must not auto-retry: %v", dates)
		}
	}
}
