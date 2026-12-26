package platform

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func TestWorkerGoTaskRecoversPanic(t *testing.T) {
	worker := &Worker{}
	worker.Start()
	if !worker.GoTask(func() { panic("task boom") }) {
		t.Fatal("GoTask rejected task on started worker")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := worker.Stop(ctx); err != nil {
		t.Fatalf("Stop after task panic = %v", err)
	}
	if got := worker.ActiveTaskCount(); got != 0 {
		t.Fatalf("ActiveTaskCount after task panic = %d, want 0", got)
	}
}

func TestWorkerGoLoopRecoversPanic(t *testing.T) {
	worker := &Worker{}
	worker.Start()
	if !worker.GoLoop(func(context.Context) { panic("loop boom") }) {
		t.Fatal("GoLoop rejected loop on started worker")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := worker.Stop(ctx); err != nil {
		t.Fatalf("Stop after loop panic = %v", err)
	}
	if got := worker.ActiveTaskCount(); got != 0 {
		t.Fatalf("ActiveTaskCount after loop panic = %d, want 0", got)
	}
}

func TestLocalRateSweepsExpiredKeys(t *testing.T) {
	coordinator := &Coordinator{localRate: map[string]localRateEntry{}}
	const window = 150 * time.Millisecond
	for i := 0; i < 100000; i++ {
		if _, err := coordinator.Allow(context.Background(), fmt.Sprintf("user-%d", i), 5, window); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(250 * time.Millisecond)
	if ok, err := coordinator.Allow(context.Background(), "after-expiry", 5, window); err != nil || !ok {
		t.Fatalf("Allow after expiry = (%v, %v)", ok, err)
	}
	if count := coordinator.LocalRateCount(); count >= 10000 {
		t.Fatalf("LocalRateCount after sweep = %d, want < 10000", count)
	}
}

func TestLocalRateBoundsUnexpiredKeys(t *testing.T) {
	coordinator := &Coordinator{localRate: map[string]localRateEntry{}}
	const limit = 3
	for i := 0; i < 20000; i++ {
		ok, err := coordinator.Allow(context.Background(), fmt.Sprintf("live-%d", i), limit, time.Minute)
		if err != nil || !ok {
			t.Fatalf("Allow new key %d = (%v, %v), want allowed", i, ok, err)
		}
		if count := coordinator.LocalRateCount(); count > 10000 {
			t.Fatalf("LocalRateCount for live keys = %d, want <= 10000", count)
		}
	}
	for attempt := 1; attempt <= limit; attempt++ {
		if ok, err := coordinator.Allow(context.Background(), "overflow-user", limit, time.Minute); err != nil || !ok {
			t.Fatalf("overflow-user attempt %d = (%v, %v), want allowed", attempt, ok, err)
		}
	}
	if ok, err := coordinator.Allow(context.Background(), "overflow-user", limit, time.Minute); err != nil || ok {
		t.Fatalf("overflow-user above limit = (%v, %v), want limited", ok, err)
	}
	if count := coordinator.LocalRateCount(); count != 10000 {
		t.Fatalf("LocalRateCount after overflow attempts = %d, want 10000", count)
	}
}

func TestNilHostDeniesAdminOperations(t *testing.T) {
	svc := New(nil, nil, nil)
	actor := &model.User{ID: "user-1"}
	assertUnauthorized := func(label string, err error) {
		t.Helper()
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 401 {
			t.Fatalf("%s error = %v, want 401 Unauthorized", label, err)
		}
	}
	assertUnauthorized("requireAdmin", svc.requireAdmin(actor))
	_, err := svc.AdminRuntimePolicySetting(actor)
	assertUnauthorized("AdminRuntimePolicySetting", err)
	assertUnauthorized("appendAdminAudit", svc.appendAdminAudit(actor, "test", "test", "1", "test", nil))
}

type readCacheDoneObserver struct {
	context.Context
	once     sync.Once
	observed chan struct{}
}

func (c *readCacheDoneObserver) Done() <-chan struct{} {
	c.once.Do(func() { close(c.observed) })
	return c.Context.Done()
}

func TestBoundedReadCacheWaiterRetriesAfterLoaderCancelled(t *testing.T) {
	cache := NewBoundedReadCache[string, int](4, 1024, 1, time.Minute)
	loaderCtx, cancelLoader := context.WithCancel(context.Background())
	defer cancelLoader()
	loaderStarted := make(chan struct{})
	loaderDone := make(chan error, 1)
	go func() {
		_, err := cache.Get(loaderCtx, "key", func(ctx context.Context) (int, int, error) {
			close(loaderStarted)
			<-ctx.Done()
			return 0, 0, ctx.Err()
		})
		loaderDone <- err
	}()
	<-loaderStarted

	waiterBase, cancelWaiter := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelWaiter()
	waiterObserving := make(chan struct{})
	waiterCtx := &readCacheDoneObserver{Context: waiterBase, observed: waiterObserving}
	var retryLoads atomic.Int32
	type result struct {
		value int
		err   error
	}
	waiterDone := make(chan result, 1)
	go func() {
		value, err := cache.Get(waiterCtx, "key", func(context.Context) (int, int, error) {
			retryLoads.Add(1)
			return 42, 256, nil
		})
		waiterDone <- result{value: value, err: err}
	}()

	<-waiterObserving
	cancelLoader()
	if err := <-loaderDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("loader error = %v, want context.Canceled", err)
	}
	got := <-waiterDone
	if got.err != nil || got.value != 42 {
		t.Fatalf("waiter result = (%d, %v), want (42, nil)", got.value, got.err)
	}
	if retryLoads.Load() != 1 {
		t.Fatalf("waiter reload calls = %d, want 1", retryLoads.Load())
	}
}
