package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func requireUnauthorizedError(t *testing.T, name string, err error) {
	t.Helper()
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusUnauthorized {
		t.Fatalf("%s error = %#v, want 401 Unauthorized", name, err)
	}
}

func TestPlatformHostNilServiceDeniesAdminOperations(t *testing.T) {
	host := platformHost{}
	requireUnauthorizedError(t, "RequireAdmin", host.RequireAdmin(&model.User{ID: "admin"}))
	requireUnauthorizedError(t, "AppendAudit", host.AppendAudit(&model.User{ID: "admin"}, "test.action", "system_setting", "key", "summary", nil))
}

func TestNilServicePlatformWrappersDoNotPanic(t *testing.T) {
	var svc *Service
	if svc.platformDomain() != nil {
		t.Fatal("nil Service must not construct a platform domain")
	}
	ctx := context.Background()
	actor := &model.User{ID: "admin"}
	checks := map[string]func() error{
		"RuntimePolicy": func() error {
			_, err := svc.RuntimePolicy()
			return err
		},
		"runtimeConcurrencySetting": func() error {
			_, err := svc.runtimeConcurrencySetting()
			return err
		},
		"PublicRuntimeLimits": func() error {
			_, err := svc.PublicRuntimeLimits()
			return err
		},
		"AdminRuntimePolicySetting": func() error {
			_, err := svc.AdminRuntimePolicySetting(actor)
			return err
		},
		"AdminSelfUseRuntimePolicy": func() error {
			_, err := svc.AdminSelfUseRuntimePolicy(actor)
			return err
		},
		"UpdateRuntimePolicySetting": func() error {
			_, err := svc.UpdateRuntimePolicySetting(actor, defaultRuntimePolicy())
			return err
		},
		"ResetRuntimePolicySetting": func() error {
			_, err := svc.ResetRuntimePolicySetting(actor)
			return err
		},
		"FeatureAvailability": func() error {
			_, err := svc.FeatureAvailability()
			return err
		},
		"AdminFeatureAvailability": func() error {
			_, err := svc.AdminFeatureAvailability(actor)
			return err
		},
		"UpdateFeatureAvailability": func() error {
			_, err := svc.UpdateFeatureAvailability(actor, defaultFeatureAvailability())
			return err
		},
		"FeatureEnabled": func() error {
			_, err := svc.FeatureEnabled(FeatureShortDrama)
			return err
		},
		"RequireFeature": func() error {
			return svc.RequireFeature(FeatureShortDrama)
		},
		"AcquireChannelSlot": func() error {
			_, _, err := svc.AcquireChannelSlot(ctx, "channel-1", "", time.Second)
			return err
		},
		"AllowRequest": func() error {
			_, err := svc.AllowRequest(ctx, "key", 1, time.Second)
			return err
		},
		"AcquireCustomRelaySlot": func() error {
			_, _, err := svc.AcquireCustomRelaySlot(ctx, "user-1", 1, time.Second)
			return err
		},
		"RecordChannelResult": func() error {
			return svc.RecordChannelResult(ctx, "channel-1", false)
		},
	}
	for name, check := range checks {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("%s panicked for nil Service: %v", name, recovered)
				}
			}()
			requireUnauthorizedError(t, name, check())
		}()
	}
	if got := svc.RequestRetryAfter(ctx, "key", 7*time.Second); got != 7*time.Second {
		t.Fatalf("RequestRetryAfter = %s, want window 7s", got)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("Close error = %v", err)
	}
	if err := svc.ValidateRuntime(); err != nil {
		t.Fatalf("ValidateRuntime error = %v", err)
	}
}
