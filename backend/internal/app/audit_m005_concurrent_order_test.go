package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
	paymentplugins "yingce/backend/payment-plugins"
)

// 未付款订单上限必须对并发下单成立：计数在事务外读取时，同一用户的并发请求
// 会同时通过检查，从而建出超过 maxActivePaymentOrdersPerUser 的单。
func TestCreatePaymentOrderEnforcesActiveOrderLimitUnderConcurrency(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	user, err := s.repo.User("user")
	if err != nil {
		t.Fatal(err)
	}
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("out_trade_no")
		if r.URL.Path != "/api.php" || id == "" {
			http.Error(w, "unknown order", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "status": 1, "trade_no": "trade-" + id, "out_trade_no": id, "money": "1.00"})
	}))
	defer gateway.Close()
	provider := paymentplugins.NewEpayProvider(gateway.Client())
	desc := provider.Descriptor()
	if s.paymentRegistry, err = payment.NewRegistry(provider); err != nil {
		t.Fatal(err)
	}
	s.pluginRuntime = &pluginRuntime{plugins: map[string]pluginRecord{desc.PluginID: {Metadata: protocol.Metadata{ID: desc.PluginID, Version: desc.PluginVersion}, Status: "enabled", Source: PluginOriginOfficial}}}
	s.coordinator = platform.NewCoordinatorWithRedis(nil, "payment-order-limit-test")
	encoded, err := json.Marshal(payment.Config{"pid": "local", "key": "test", "gateway": gateway.URL, "publicBaseUrl": "https://example.invalid", "submitMode": "submit", "payTypes": "alipay"})
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := s.encryptSettingSecret(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.CreatePaymentProviderConfig(&model.PaymentProviderConfig{ID: "cfg-concurrency", ProviderID: desc.ID, PluginID: desc.PluginID, PluginVersion: desc.PluginVersion, ConfigCipher: cipher, Enabled: true, CloseAfterMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.PluginPlatformState{PluginID: desc.PluginID, Available: true}).Error; err != nil {
		t.Fatal(err)
	}
	product := model.TopupProduct{ID: "prod-concurrency", Name: "并发积分包", Kind: model.TopupProductKindCredits, Enabled: true, AmountFen: 100, Currency: "CNY", CreditsMicrocredits: 10 * CreditScale}
	if err := db.Create(&product).Error; err != nil {
		t.Fatal(err)
	}

	const attempts = 10
	var created, rejected, failed atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for index := 0; index < attempts; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			view, err := s.CreatePaymentOrder(context.Background(), user, CreatePaymentOrderRequest{ProductID: product.ID, ProviderID: desc.ID, IdempotencyKey: fmt.Sprintf("idem-concurrency-%d", index)})
			switch {
			case err == nil && view != nil:
				created.Add(1)
			case err != nil && isConflictAppError(err):
				rejected.Add(1)
			default:
				failed.Add(1)
				t.Logf("attempt %d: %v", index, err)
			}
		}(index)
	}
	close(start)
	wg.Wait()

	active, err := s.repo.ActivePaymentOrderCount(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if created.Load() > maxActivePaymentOrdersPerUser || active > maxActivePaymentOrdersPerUser {
		t.Fatalf("active unpaid orders exceeded the limit of %d: created=%d active=%d rejected=%d failed=%d",
			maxActivePaymentOrdersPerUser, created.Load(), active, rejected.Load(), failed.Load())
	}
	if created.Load() == 0 {
		t.Fatalf("no order was created: rejected=%d failed=%d", rejected.Load(), failed.Load())
	}
}

func isConflictAppError(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Status == http.StatusConflict
}

// 下单租约必须按用户串行：同一用户的第二笔下单在租约内等待，其他用户不受影响。
func TestPaymentOrderCreateLockSerializesSameUser(t *testing.T) {
	s := &Service{coordinator: platform.NewCoordinatorWithRedis(nil, "payment-order-lock-test")}
	unlock := s.lockPaymentOrderCreation(context.Background(), "user-a")
	acquired := make(chan func(), 1)
	go func() {
		acquired <- s.lockPaymentOrderCreation(context.Background(), "user-a")
	}()
	select {
	case <-acquired:
		t.Fatal("同一用户的第二笔下单未在租约内等待")
	case <-time.After(200 * time.Millisecond):
	}
	other := s.lockPaymentOrderCreation(context.Background(), "user-b")
	other()
	unlock()
	select {
	case release := <-acquired:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("租约释放后第二笔下单仍未取得租约")
	}
}

// 没有协调器时退化为无锁，不能因为拿不到租约而阻断下单。
func TestPaymentOrderCreateLockDegradesWithoutCoordinator(t *testing.T) {
	s := &Service{}
	release := s.lockPaymentOrderCreation(context.Background(), "user-c")
	release()
}
