package platform

import (
	"context"
	"testing"
	"time"
)

func TestRouteBlockedUntilBatchWithoutRedis(t *testing.T) {
	c := &Coordinator{}
	blocked, err := c.RouteBlockedUntilBatch(context.Background(), []string{"channel:a", "route:b"})
	if err != nil || len(blocked) != 0 {
		t.Fatalf("blocked = %v, err = %v", blocked, err)
	}
	until, err := c.RouteBlockedUntil(context.Background(), "channel:a")
	if err != nil || !until.IsZero() {
		t.Fatalf("until = %v, err = %v", until, err)
	}
}

func TestParseRouteBlockedUntil(t *testing.T) {
	until, ok, err := parseRouteBlockedUntil(nil)
	if err != nil || ok || !until.IsZero() {
		t.Fatalf("nil value: %v %v %v", until, ok, err)
	}
	expected := time.UnixMilli(1_700_000_000_000).UTC()
	for _, raw := range []any{"1700000000000", []byte("1700000000000"), int64(1_700_000_000_000)} {
		got, ok, err := parseRouteBlockedUntil(raw)
		if err != nil || !ok || !got.Equal(expected) {
			t.Fatalf("raw %v: got %v %v %v", raw, got, ok, err)
		}
	}
	if _, _, err := parseRouteBlockedUntil("not-a-number"); err == nil {
		t.Fatal("invalid timestamp must fail")
	}
}
