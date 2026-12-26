package repository

import (
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestAggregateAnalyticsCreateLogs(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:analytics-aggregate?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	logs := []model.ApiCallLog{
		{ID: "a1", Model: "m1", Capability: "text", RequestKind: "create", TaskID: "task-1", UserID: "u1", Status: model.ApiCallStatusSucceeded, DurationMs: 100, InputTokens: 10, OutputTokens: 20, UsageAvailable: true, Billable: true, BillingOrderID: "order-1", CreatedAt: now.Add(-time.Hour)},
		{ID: "a2", Model: "m1", Capability: "text", RequestKind: "create", TaskID: "task-2", UserID: "u2", Status: model.ApiCallStatusFailed, StatusCode: 504, Error: "upstream timeout", DurationMs: 300, CreatedAt: now.Add(-30 * time.Minute)},
		{ID: "a3", Model: "m1", Capability: "text", RequestKind: "create", UserID: "u1", Status: model.ApiCallStatusSucceeded, DurationMs: 500, CreatedAt: now.Add(-26 * time.Hour)},
		{ID: "poll", Model: "m1", Capability: "text", RequestKind: "poll", TaskID: "task-1", UserID: "u3", Status: model.ApiCallStatusSucceeded, DurationMs: 999, Billable: true, BillingOrderID: "order-2", CreatedAt: now.Add(-10 * time.Minute)},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	filter := AnalyticsFilter{From: now.Add(-2 * time.Hour), To: now.Add(time.Hour)}
	aggregate, err := repo.AggregateAnalyticsCreateLogs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if aggregate.Totals.Requests != 2 || aggregate.Totals.Succeeded != 1 || aggregate.Totals.Failed != 1 {
		t.Fatalf("totals = %+v", aggregate.Totals)
	}
	if aggregate.Totals.AvgDurationMs != 200 {
		t.Fatalf("avg duration = %v", aggregate.Totals.AvgDurationMs)
	}
	var dailyRequests int64
	for _, day := range aggregate.Daily {
		dailyRequests += day.Requests
	}
	if dailyRequests != 2 {
		t.Fatalf("daily requests = %d", dailyRequests)
	}
	if len(aggregate.Models) != 1 || aggregate.Models[0].Model != "m1" || aggregate.Models[0].Requests != 2 ||
		aggregate.Models[0].UsageAvailableCount != 1 || aggregate.Models[0].InputTokens != 10 || aggregate.Models[0].OutputTokens != 20 {
		t.Fatalf("models = %+v", aggregate.Models)
	}
	if len(aggregate.UserDays) != 2 {
		t.Fatalf("user days = %+v", aggregate.UserDays)
	}
	if len(aggregate.Durations) != 2 {
		t.Fatalf("durations = %+v", aggregate.Durations)
	}
	if len(aggregate.Failures) != 1 || aggregate.Failures[0].StatusCode != 504 || aggregate.Failures[0].Count != 1 {
		t.Fatalf("failures = %+v", aggregate.Failures)
	}

	taskIDs, err := repo.AnalyticsAPICallLogTaskIDs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(taskIDs) != 2 {
		t.Fatalf("task ids = %v", taskIDs)
	}
	billable, err := repo.AnalyticsBillableAPICallLogs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(billable) != 1 || billable[0].ID != "a1" {
		t.Fatalf("billable logs = %+v", billable)
	}
	exported, err := repo.AnalyticsAPICallLogsForExport(filter, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported) != 2 {
		t.Fatalf("exported logs = %d", len(exported))
	}
}
