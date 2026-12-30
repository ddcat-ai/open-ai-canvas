package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestWorkflowIntegerBoundAcceptsJSONNumbers(t *testing.T) {
	for _, tc := range []struct {
		value interface{}
		want  int64
	}{
		{float64(1_000_000), 1_000_000},
		{float64(4_294_967_295), 4_294_967_295},
		{float64(2_147_483_647), 2_147_483_647},
		{json.Number("1000000"), 1_000_000},
		{" 4294967295 ", 4_294_967_295},
		{int64(7), 7},
	} {
		got, err := workflowIntegerBound(tc.value, 0)
		if err != nil || got != tc.want {
			t.Fatalf("workflowIntegerBound(%#v) = %d, %v; want %d, nil", tc.value, got, err, tc.want)
		}
	}
	for _, value := range []interface{}{float64(1.5), float64(1e20), "1e3", "not-a-number", true, map[string]any{"x": 1}} {
		if _, err := workflowIntegerBound(value, 0); err == nil {
			t.Fatalf("workflowIntegerBound(%#v) error = nil, want error", value)
		}
	}
	if got, err := workflowIntegerBound("", 9); err != nil || got != 9 {
		t.Fatalf("empty bound fallback = %d, %v", got, err)
	}
}

func TestRunningHubSeedBoundFromJSONNumberMax(t *testing.T) {
	var field WorkflowField
	if err := json.Unmarshal([]byte(`{"nodeId":"n1","fieldName":"seed","source":"seed","min":1,"max":4294967295}`), &field); err != nil {
		t.Fatal(err)
	}
	value, err := randomWorkflowInteger(field.Min, field.Max)
	if err != nil {
		t.Fatalf("randomWorkflowInteger() error = %v", err)
	}
	if value < 1 || value > 4_294_967_295 {
		t.Fatalf("seed value %d outside declared range", value)
	}
}

func TestRunningHubStatusCodeMapsTextStates(t *testing.T) {
	for _, tc := range []struct {
		value interface{}
		want  int
		valid bool
	}{
		{"running", 804, true},
		{"queued", 813, true},
		{"failed", 805, true},
		{"success", 0, true},
		{"succeeded", 0, true},
		{"processing", 804, true},
		{804.0, 804, true},
		{float64(813), 813, true},
		{"unknown-state", 0, false},
		{"", 0, false},
		{nil, 0, false},
		{true, 0, false},
	} {
		got, valid := runningHubStatusCode(tc.value)
		if got != tc.want || valid != tc.valid {
			t.Fatalf("runningHubStatusCode(%#v) = %d, %v; want %d, %v", tc.value, got, valid, tc.want, tc.valid)
		}
	}
}

func TestRunningHubCodeRejectsNonNumericString(t *testing.T) {
	for _, value := range []interface{}{"FAILED", "running", "queued", "", "12x"} {
		if code, valid := runningHubCode(value); valid {
			t.Fatalf("runningHubCode(%#v) = %d, true; want invalid", value, code)
		}
	}
	for _, value := range []interface{}{"0", "804", json.Number("813"), float64(0), 805} {
		if _, valid := runningHubCode(value); !valid {
			t.Fatalf("runningHubCode(%#v) should be valid numeric code", value)
		}
	}
}

func TestRunningHubPayloadCodeDoesNotTreatTextStatusAsSuccess(t *testing.T) {
	if code, valid := runningHubPayloadCode(map[string]any{"status": "running"}); !valid || code != 804 {
		t.Fatalf("status=running -> %d, %v; want 804, true", code, valid)
	}
	if code, valid := runningHubPayloadCode(map[string]any{"status": "failed"}); !valid || code != 805 {
		t.Fatalf("status=failed -> %d, %v; want 805, true", code, valid)
	}
}

func TestAdminBatchQueryFailedVideoTasksRejectsOversizedBatch(t *testing.T) {
	svc := &Service{}
	ids := make([]string, 51)
	for index := range ids {
		ids[index] = fmt.Sprintf("log-%d", index)
	}
	_, err := svc.AdminBatchQueryFailedVideoTasks(context.Background(), &model.User{ID: "admin", Role: model.UserRoleAdmin}, ids)
	if err == nil || !strings.Contains(err.Error(), "最多 50 条") {
		t.Fatalf("oversized batch error = %v, want BadAuthRequest", err)
	}
}
