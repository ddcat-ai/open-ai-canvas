package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// TestBlockLogicalRouteForFailureCapsRetryAfter 证明上游 Retry-After 再大也只封禁渠道 5 分钟。
func TestBlockLogicalRouteForFailureCapsRetryAfter(t *testing.T) {
	svc := &Service{routeHealthBlocked: map[string]time.Time{}}
	attempt := &model.RouteAttempt{ChannelID: "channel-1", FailureCode: "upstream_429"}
	now := time.Now()
	svc.blockLogicalRouteForFailure(attempt, providerHTTPError{StatusCode: 429, RetryAfter: 24 * time.Hour})
	until, ok := svc.routeHealthBlocked["channel:channel-1"]
	if !ok {
		t.Fatal("route health block not recorded")
	}
	if latest := now.Add(maxRouteHealthBlockDuration + time.Second); until.After(latest) {
		t.Fatalf("blocked until %v, want <= %v", until, latest)
	}
	if earliest := now.Add(maxRouteHealthBlockDuration - time.Second); until.Before(earliest) {
		t.Fatalf("blocked until %v, want >= %v", until, earliest)
	}
}
