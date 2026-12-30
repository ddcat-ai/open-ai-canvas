package app

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	paymentplugins "yingce/backend/payment-plugins"
)

type paymentBackoffTransport func(*http.Request) (*http.Response, error)

func (f paymentBackoffTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func signXunHuPayFixture(fields map[string]string, secret string) string {
	keys := make([]string, 0, len(fields))
	for k, v := range fields {
		if k == "hash" || strings.TrimSpace(v) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+fields[k])
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + secret))
	return hex.EncodeToString(sum[:])
}

func TestXunHuPayWAF403BackoffAndStatusPreservation(t *testing.T) {
	db, repo := wp03OpenTestDB(t, &model.User{}, &model.PaymentOrder{}, &model.PaymentProviderConfig{})
	ctx := context.Background()
	buyer := &model.User{ID: "xh-waf-buyer", Username: "xh-waf-buyer"}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatal(err)
	}
	cfg := &model.PaymentProviderConfig{
		ID: "xh-waf", ProviderID: PaymentProviderXunHuPay, PluginID: PaymentPluginXunHuPay, Version: 1, Enabled: true,
		CloseAfterMinutes: 30,
		ConfigCipher:      `{"appId":"fixture","appSecret":"fixture","publicBaseUrl":"https://shop.invalid"}`,
	}
	if err := db.Create(cfg).Error; err != nil {
		t.Fatal(err)
	}

	statusCode := http.StatusForbidden
	calls := 0
	client := &http.Client{Transport: paymentBackoffTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if statusCode != http.StatusOK {
			return &http.Response{
				StatusCode: statusCode,
				Body:       io.NopCloser(strings.NewReader("<html>403 Forbidden</html>")),
				Request:    r,
			}, nil
		}
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		signFields := map[string]string{
			"errcode": "0", "errmsg": "success!", "status": "WP",
			"out_trade_order": req["out_trade_order"], "open_order_id": "gw-1", "total_fee": "10.00",
		}
		payload, _ := json.Marshal(map[string]any{
			"errcode": 0, "errmsg": "success!", "hash": signXunHuPayFixture(signFields, "fixture"),
			"data": map[string]string{"open_order_id": "gw-1", "total_fee": "10.00", "status": "WP", "out_trade_order": req["out_trade_order"]},
		})
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(payload))), Request: r}, nil
	})}
	registry, err := payment.NewRegistry(paymentplugins.NewXunHuPayProvider(client))
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repo, paymentRegistry: registry, dataDir: t.TempDir()}

	seed := func(id string, status model.PaymentOrderStatus, createdAt, expiresAt time.Time) {
		t.Helper()
		o := &model.PaymentOrder{
			ID: id, UserID: buyer.ID, MerchantOrderNo: id, IdempotencyKey: id,
			ProviderID: cfg.ProviderID, ProviderConfigID: cfg.ID, ProviderConfigVersion: cfg.Version, PluginID: cfg.PluginID,
			ProductID: "prod-1", ProductName: "prod-1", ProductKind: model.TopupProductKindCredits,
			AmountFen: 1000, Currency: "CNY", ChargeAmountFen: 1000, ChargeCurrency: "CNY",
			CreditsMicrocredits: 100_000, Status: status, CheckoutMode: "qr_code",
			CreatedAt: createdAt, UpdatedAt: createdAt, ExpiresAt: expiresAt,
		}
		if err := db.Create(o).Error; err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	past := time.Now().Add(-15 * time.Minute)
	seed("exp-create-failed", model.PaymentOrderCreateFailed, past, time.Now().Add(-5*time.Minute))
	seed("exp-pending-1", model.PaymentOrderPending, past.Add(time.Second), time.Now().Add(-4*time.Minute))
	seed("exp-pending-2", model.PaymentOrderPending, past.Add(2*time.Second), time.Now().Add(-3*time.Minute))
	seed("active-pending", model.PaymentOrderPending, time.Now().Add(-2*time.Minute), time.Now().Add(8*time.Minute))

	// First expired reconcile hits 403 on the first order and immediately trips
	// the provider circuit breaker without hammering the remaining orders.
	s.reconcileExpiredPaymentOrders(ctx)
	if calls != 1 {
		t.Fatalf("calls after first 403 reconcile = %d, want 1", calls)
	}
	failedOrder, err := s.repo.PaymentOrder("exp-create-failed")
	if err != nil {
		t.Fatal(err)
	}
	if failedOrder.Status != model.PaymentOrderCreateFailed {
		t.Fatalf("create_failed order status mutated to %q", failedOrder.Status)
	}
	if failedOrder.LastError != "xunhupay_http_403" || failedOrder.LastQueriedAt == nil {
		t.Fatalf("expected last_error=xunhupay_http_403 and last_queried_at set, got err=%q queried=%v", failedOrder.LastError, failedOrder.LastQueriedAt)
	}

	// Subsequent compensation query and expired reconcile ticks must make 0 calls during cooldown.
	s.queryPendingPaymentOrders(ctx)
	s.reconcileExpiredPaymentOrders(ctx)
	if calls != 1 {
		t.Fatalf("calls during provider WAF cooldown = %d, want 1", calls)
	}

	// Simulating a restart (cleared in-memory backoff): exp-create-failed still respects DB retry cooldown,
	// so reconcile only probes one next unqueried expired order instead of re-hammering exp-create-failed.
	s.paymentBackoffMu.Lock()
	s.paymentBackoffs = nil
	s.paymentBackoffMu.Unlock()
	s.reconcileExpiredPaymentOrders(ctx)
	if calls != 2 {
		t.Fatalf("calls after simulated restart = %d, want 2", calls)
	}

	// Once the upstream recovers, a direct query clears provider backoff and enforces 5s per-order throttle.
	statusCode = http.StatusOK
	if _, err := s.QueryPaymentOrder(ctx, buyer, "active-pending"); err != nil {
		t.Fatalf("QueryPaymentOrder after recovery failed: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls after recovery query = %d, want 3", calls)
	}
	if s.paymentProviderCoolingDown(PaymentProviderXunHuPay, time.Now()) {
		t.Fatal("expected provider cooldown to clear after successful query")
	}
	if _, err := s.QueryPaymentOrder(ctx, buyer, "active-pending"); err != nil {
		t.Fatalf("throttled QueryPaymentOrder failed: %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 5s user query throttle to suppress immediate repeat call, got calls=%d", calls)
	}
}

func TestPaymentWorkersRespectCoordinatorLocks(t *testing.T) {
	db, repo := wp03OpenTestDB(t, &model.PaymentOrder{}, &model.PaymentProviderConfig{})
	coord, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	releaseExpire, acquired, err := coord.Acquire(ctx, "payment-worker:expire-orders", 1, 60*time.Second)
	if err != nil || !acquired {
		t.Fatalf("acquire expire lock = (%v, %v)", acquired, err)
	}
	defer releaseExpire()
	releasePending, acquired, err := coord.Acquire(ctx, "payment-worker:pending-orders", 1, 60*time.Second)
	if err != nil || !acquired {
		t.Fatalf("acquire pending lock = (%v, %v)", acquired, err)
	}
	defer releasePending()

	provider := &wp03QueryFailProvider{}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.PaymentProviderConfig{ID: "cfg-lock", ProviderID: provider.Descriptor().ID, PluginID: provider.Descriptor().PluginID, Version: 1, ConfigCipher: `{"k":"v"}`}
	if err := db.Create(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	orders := []model.PaymentOrder{
		{
			ID: "lock-exp", UserID: "u-lock", IdempotencyKey: "lock-exp", MerchantOrderNo: "MLOCK1",
			ProviderID: cfg.ProviderID, PluginID: cfg.PluginID, ProviderConfigID: cfg.ID, ProviderConfigVersion: 1,
			Status: model.PaymentOrderPending, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(-time.Minute),
		},
		{
			ID: "lock-act", UserID: "u-lock", IdempotencyKey: "lock-act", MerchantOrderNo: "MLOCK2",
			ProviderID: cfg.ProviderID, PluginID: cfg.PluginID, ProviderConfigID: cfg.ID, ProviderConfigVersion: 1,
			Status: model.PaymentOrderPending, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour),
		},
	}
	for _, o := range orders {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}

	s := &Service{repo: repo, coordinator: coord, paymentRegistry: registry}
	s.reconcileExpiredPaymentOrders(ctx)
	s.queryPendingPaymentOrders(ctx)

	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.queried) != 0 {
		t.Fatalf("expected locked workers to make 0 provider calls, got %#v", provider.queried)
	}
}
