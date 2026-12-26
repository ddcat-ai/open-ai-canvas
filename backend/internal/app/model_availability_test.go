package app

import (
	"fmt"
	"math"
	"sort"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPublicModelAvailabilityUsesCreateAttemptsAndFixedSevenDayTrend(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db)}
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	logs := make([]model.ApiCallLog, 0, 20)
	for index := 0; index < 12; index++ {
		status := model.ApiCallStatusSucceeded
		if index >= 9 {
			status = model.ApiCallStatusFailed
		}
		logs = append(logs, model.ApiCallLog{
			ID:          "ready-" + string(rune('a'+index)),
			UserID:      "user-1",
			ChannelID:   "channel-1",
			Model:       "model-a",
			RequestKind: "create",
			Status:      status,
			CreatedAt:   now.Add(-time.Duration(index+1) * time.Hour),
		})
	}
	logs = append(logs,
		model.ApiCallLog{ID: "insufficient-1", UserID: "user-1", ChannelID: "channel-1", Model: "model-b", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: now.Add(-2 * time.Hour)},
		model.ApiCallLog{ID: "insufficient-2", UserID: "user-1", ChannelID: "channel-1", Model: "model-b", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-3 * time.Hour)},
		model.ApiCallLog{ID: "poll-only", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "poll", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-30 * time.Minute)},
		model.ApiCallLog{ID: "download-only", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "download", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-20 * time.Minute)},
	)
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}

	channels := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{
		{ModelKey: "model-a"},
		{ModelKey: "model-b"},
		{ModelKey: "model-c"},
	}}}
	availability, err := svc.publicModelAvailability(channels, now)
	if err != nil {
		t.Fatal(err)
	}

	ready := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]
	if ready == nil || ready.DataState != PublicModelAvailabilityReady || ready.SampleCount != 12 || ready.Rate24h == nil {
		t.Fatalf("ready availability = %#v", ready)
	}
	if math.Abs(*ready.Rate24h-0.75) > 0.0001 {
		t.Fatalf("ready rate = %v, want 0.75", *ready.Rate24h)
	}
	if len(ready.Trend7d) != 7 {
		t.Fatalf("trend length = %d, want 7", len(ready.Trend7d))
	}
	if len(ready.RecentResults) != 10 {
		t.Fatalf("ready recent results length = %d, want 10", len(ready.RecentResults))
	}

	insufficient := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-b"}]
	if insufficient == nil || insufficient.DataState != PublicModelAvailabilityInsufficient || insufficient.SampleCount != 2 || insufficient.Rate24h != nil {
		t.Fatalf("insufficient availability = %#v", insufficient)
	}
	if len(insufficient.RecentResults) != 2 || insufficient.RecentResults[0] != false || insufficient.RecentResults[1] != true {
		t.Fatalf("insufficient recent results = %#v, want [false, true]", insufficient.RecentResults)
	}

	noData := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-c"}]
	if noData == nil || noData.DataState != PublicModelAvailabilityNoData || noData.SampleCount != 0 || noData.Rate24h != nil {
		t.Fatalf("no-data availability = %#v", noData)
	}
	if len(noData.RecentResults) != 0 {
		t.Fatalf("no-data recent results length = %d, want 0", len(noData.RecentResults))
	}
}

func newModelAvailabilityTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}, db
}

func seedApiCallLogs(t *testing.T, db *gorm.DB, logs ...model.ApiCallLog) {
	t.Helper()
	if len(logs) == 0 {
		return
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
}

// mergedRecentRuns mirrors the client contract: dedupe the current group's
// members by sequence, sort by sequence, then keep the latest ten.
func mergedRecentRuns(items ...*PublicModelAvailability) []PublicModelAvailabilityRun {
	bySeq := make(map[int64]PublicModelAvailabilityRun)
	for _, item := range items {
		if item == nil {
			continue
		}
		for _, run := range item.RecentRuns {
			bySeq[run.Seq] = run
		}
	}
	runs := make([]PublicModelAvailabilityRun, 0, len(bySeq))
	for _, run := range bySeq {
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].Seq < runs[j].Seq })
	if len(runs) > publicModelAvailabilityRecentLimit {
		runs = runs[len(runs)-publicModelAvailabilityRecentLimit:]
	}
	return runs
}

func TestPublicModelAvailabilityMergesLatestRunsAcrossModels(t *testing.T) {
	svc, db := newModelAvailabilityTestService(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	logs := make([]model.ApiCallLog, 0, 20)
	// model-a 连续失败 10 次后，model-b 连续成功 10 次。
	for index := 0; index < 10; index++ {
		logs = append(logs, model.ApiCallLog{
			ID:          fmt.Sprintf("model-a-%02d", index),
			UserID:      "user-1",
			ChannelID:   "channel-1",
			Model:       "model-a",
			RequestKind: "create",
			Status:      model.ApiCallStatusFailed,
			CreatedAt:   now.Add(-time.Duration(20-index) * time.Hour),
		})
		logs = append(logs, model.ApiCallLog{
			ID:          fmt.Sprintf("model-b-%02d", index),
			UserID:      "user-1",
			ChannelID:   "channel-1",
			Model:       "model-b",
			RequestKind: "create",
			Status:      model.ApiCallStatusSucceeded,
			CreatedAt:   now.Add(-time.Duration(10-index) * time.Hour),
		})
	}
	seedApiCallLogs(t, db, logs...)

	channels := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{
		{ModelKey: "model-a"},
		{ModelKey: "model-b"},
	}}}
	availability, err := svc.publicModelAvailability(channels, now)
	if err != nil {
		t.Fatal(err)
	}
	modelA := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]
	modelB := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-b"}]
	for _, item := range []*PublicModelAvailability{modelA, modelB} {
		if item == nil || len(item.RecentRuns) != 10 || len(item.RecentResults) != 10 {
			t.Fatalf("recent runs = %#v, want 10 runs and 10 legacy results", item)
		}
	}
	if len(modelA.RecentRuns) != 10 || modelA.RecentResults[0] != false || modelA.RecentResults[9] != false {
		t.Fatalf("model-a recent results = %#v, want 10 failures", modelA.RecentResults)
	}
	if modelB.RecentResults[0] != true || modelB.RecentResults[9] != true {
		t.Fatalf("model-b recent results = %#v, want 10 successes", modelB.RecentResults)
	}

	merged := mergedRecentRuns(modelA, modelB)
	if len(merged) != 10 {
		t.Fatalf("merged runs length = %d, want 10", len(merged))
	}
	for _, run := range merged {
		if !run.Success {
			t.Fatalf("merged runs = %#v, want only model-b successes", merged)
		}
	}
	if merged[0].Seq >= merged[9].Seq {
		t.Fatalf("merged sequence = %d..%d, want strictly increasing", merged[0].Seq, merged[9].Seq)
	}
}

func TestPublicModelAvailabilityInterleavedRunsKeepGlobalOrder(t *testing.T) {
	svc, db := newModelAvailabilityTestService(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	logs := make([]model.ApiCallLog, 0, 24)
	for index := 0; index < 12; index++ {
		statusA := model.ApiCallStatusSucceeded
		if index%3 == 0 {
			statusA = model.ApiCallStatusFailed
		}
		logs = append(logs, model.ApiCallLog{
			ID:          fmt.Sprintf("interleaved-a-%02d", index),
			UserID:      "user-1",
			ChannelID:   "channel-1",
			Model:       "model-a",
			RequestKind: "create",
			Status:      statusA,
			CreatedAt:   now.Add(-time.Duration(2*index+2) * time.Minute),
		})
		statusB := model.ApiCallStatusFailed
		if index%4 == 0 {
			statusB = model.ApiCallStatusSucceeded
		}
		logs = append(logs, model.ApiCallLog{
			ID:          fmt.Sprintf("interleaved-b-%02d", index),
			UserID:      "user-1",
			ChannelID:   "channel-1",
			Model:       "model-b",
			RequestKind: "create",
			Status:      statusB,
			CreatedAt:   now.Add(-time.Duration(2*index+1) * time.Minute),
		})
	}
	seedApiCallLogs(t, db, logs...)

	channels := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{
		{ModelKey: "model-a"},
		{ModelKey: "model-b"},
	}}}
	availability, err := svc.publicModelAvailability(channels, now)
	if err != nil {
		t.Fatal(err)
	}
	merged := mergedRecentRuns(
		availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}],
		availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-b"}],
	)

	sorted := append([]model.ApiCallLog(nil), logs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
		}
		return sorted[i].ID < sorted[j].ID
	})
	want := make([]bool, 0, publicModelAvailabilityRecentLimit)
	for _, log := range sorted[len(sorted)-publicModelAvailabilityRecentLimit:] {
		want = append(want, log.Status == model.ApiCallStatusSucceeded)
	}
	if len(merged) != len(want) {
		t.Fatalf("merged runs length = %d, want %d", len(merged), len(want))
	}
	for index, run := range merged {
		if run.Success != want[index] {
			t.Fatalf("merged run %d = %v, want %v (all=%#v)", index, run.Success, want[index], merged)
		}
	}
	for index := 1; index < len(merged); index++ {
		if merged[index-1].Seq >= merged[index].Seq {
			t.Fatalf("merged sequence not strictly increasing at %d: %#v", index, merged)
		}
	}
}

func TestPublicModelAvailabilityKeepsCrossChannelSameModelSeparate(t *testing.T) {
	svc, db := newModelAvailabilityTestService(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	logs := make([]model.ApiCallLog, 0, 24)
	for index := 0; index < 12; index++ {
		logs = append(logs, model.ApiCallLog{
			ID:          fmt.Sprintf("channel-1-%02d", index),
			UserID:      "user-1",
			ChannelID:   "channel-1",
			Model:       "shared-model",
			RequestKind: "create",
			Status:      model.ApiCallStatusFailed,
			CreatedAt:   now.Add(-time.Duration(2*index+2) * time.Minute),
		})
		logs = append(logs, model.ApiCallLog{
			ID:          fmt.Sprintf("channel-2-%02d", index),
			UserID:      "user-1",
			ChannelID:   "channel-2",
			Model:       "shared-model",
			RequestKind: "create",
			Status:      model.ApiCallStatusSucceeded,
			CreatedAt:   now.Add(-time.Duration(2*index+1) * time.Minute),
		})
	}
	seedApiCallLogs(t, db, logs...)

	channels := []PublicChannelCatalog{
		{ID: "channel-1", Models: []PublicChannelModel{{ModelKey: "shared-model"}}},
		{ID: "channel-2", Models: []PublicChannelModel{{ModelKey: "shared-model"}}},
	}
	availability, err := svc.publicModelAvailability(channels, now)
	if err != nil {
		t.Fatal(err)
	}
	first := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "shared-model"}]
	second := availability[publicModelAvailabilityKey{channelID: "channel-2", modelKey: "shared-model"}]
	if first == nil || second == nil {
		t.Fatalf("cross-channel availability missing: channel-1=%#v channel-2=%#v", first, second)
	}
	if len(first.RecentRuns) != 10 || first.RecentResults[0] != false || first.RecentResults[9] != false {
		t.Fatalf("channel-1 runs = %#v, want its own 10 failures", first.RecentRuns)
	}
	if len(second.RecentRuns) != 10 || second.RecentResults[0] != true || second.RecentResults[9] != true {
		t.Fatalf("channel-2 runs = %#v, want its own 10 successes", second.RecentRuns)
	}
	merged := mergedRecentRuns(first, second)
	if len(merged) != 10 {
		t.Fatalf("merged runs length = %d, want 10", len(merged))
	}
	sorted := append([]model.ApiCallLog(nil), logs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
		}
		return sorted[i].ID < sorted[j].ID
	})
	for index, log := range sorted[len(sorted)-10:] {
		wantSuccess := log.Status == model.ApiCallStatusSucceeded
		if merged[index].Success != wantSuccess {
			t.Fatalf("merged run %d = %#v, want success=%v from %s", index, merged[index], wantSuccess, log.ChannelID)
		}
	}
	if merged[0].Seq >= merged[9].Seq {
		t.Fatalf("merged sequence = %d..%d, want strictly increasing", merged[0].Seq, merged[9].Seq)
	}
}

func TestPublicModelAvailabilityBreaksEqualTimestampByStableSequence(t *testing.T) {
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	logs := []model.ApiCallLog{
		{ID: "log-b", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-time.Hour)},
		{ID: "log-c", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: now.Add(-time.Hour)},
		{ID: "log-a", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: now.Add(-time.Hour)},
	}
	channels := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{{ModelKey: "model-a"}}}}

	run := func(insertOrder []model.ApiCallLog) *PublicModelAvailability {
		t.Helper()
		svc, db := newModelAvailabilityTestService(t)
		seedApiCallLogs(t, db, insertOrder...)
		availability, err := svc.publicModelAvailability(channels, now)
		if err != nil {
			t.Fatal(err)
		}
		item := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]
		if item == nil {
			t.Fatal("availability missing")
		}
		return item
	}

	first := run(logs)
	second := run([]model.ApiCallLog{logs[2], logs[0], logs[1]})
	for name, item := range map[string]*PublicModelAvailability{"first": first, "second": second} {
		if len(item.RecentRuns) != 3 {
			t.Fatalf("%s runs = %#v, want 3", name, item.RecentRuns)
		}
		wantSeq := []int64{0, 1, 2}
		wantSuccess := []bool{true, false, true}
		for index, run := range item.RecentRuns {
			if run.Seq != wantSeq[index] || run.Success != wantSuccess[index] {
				t.Fatalf("%s run %d = %#v, want seq=%d success=%v", name, index, run, wantSeq[index], wantSuccess[index])
			}
		}
	}
}

func TestPublicModelAvailabilityFiltersPublicCreateLogsAndWindow(t *testing.T) {
	svc, db := newModelAvailabilityTestService(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	trendFrom := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)
	logs := []model.ApiCallLog{
		{ID: "valid", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: now.Add(-time.Hour)},
		{ID: "window-boundary", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: trendFrom},
		{ID: "before-window", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: trendFrom.Add(-time.Second)},
		{ID: "unknown-user", UserID: "", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "empty-model", UserID: "user-1", ChannelID: "channel-1", Model: "", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "pending-status", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatus("pending"), CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "poll-only", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "poll", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-2 * time.Hour)},
	}
	seedApiCallLogs(t, db, logs...)

	channels := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{
		{ModelKey: "model-a"},
		{ModelKey: "model-b"},
	}}}
	availability, err := svc.publicModelAvailability(channels, now)
	if err != nil {
		t.Fatal(err)
	}
	modelA := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]
	if modelA == nil || len(modelA.RecentRuns) != 2 || len(modelA.RecentResults) != 2 {
		t.Fatalf("model-a availability = %#v, want only valid and window-boundary runs", modelA)
	}
	if modelA.RecentResults[0] != false || modelA.RecentResults[1] != true {
		t.Fatalf("model-a recent results = %#v, want [false, true]", modelA.RecentResults)
	}
	if modelA.Trend7d[0].SampleCount != 1 || modelA.Trend7d[6].SampleCount != 1 {
		t.Fatalf("trend bucket samples = [%d..%d], want the boundary and today runs", modelA.Trend7d[0].SampleCount, modelA.Trend7d[6].SampleCount)
	}
	modelB := availability[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-b"}]
	if modelB == nil || modelB.RecentRuns == nil || len(modelB.RecentRuns) != 0 || modelB.RecentResults == nil || len(modelB.RecentResults) != 0 {
		t.Fatalf("model-b availability = %#v, want empty non-nil runs and results", modelB)
	}
}

func TestPublicModelAvailabilityCacheScopesAndRefreshes(t *testing.T) {
	svc, db := newModelAvailabilityTestService(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	seedApiCallLogs(t, db,
		model.ApiCallLog{ID: "channel-1-old", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: now.Add(-2 * time.Hour)},
		model.ApiCallLog{ID: "channel-2-only", UserID: "user-1", ChannelID: "channel-2", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-time.Hour)},
	)
	channelOne := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{{ModelKey: "model-a"}}}}
	channelTwo := []PublicChannelCatalog{{ID: "channel-2", Models: []PublicChannelModel{{ModelKey: "model-a"}}}}

	first, err := svc.publicModelAvailability(channelOne, now)
	if err != nil {
		t.Fatal(err)
	}
	if item := first[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]; item == nil || len(item.RecentRuns) != 1 {
		t.Fatalf("initial channel-1 availability = %#v, want 1 run", item)
	}

	seedApiCallLogs(t, db,
		model.ApiCallLog{ID: "channel-1-new", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusFailed, CreatedAt: now.Add(-time.Minute)},
	)
	cached, err := svc.publicModelAvailability(channelOne, now)
	if err != nil {
		t.Fatal(err)
	}
	if item := cached[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]; item == nil || len(item.RecentRuns) != 1 || !item.RecentRuns[0].Success {
		t.Fatalf("cached availability = %#v, want the original single successful run", item)
	}

	refreshed, err := svc.publicModelAvailability(channelOne, now.Add(publicModelAvailabilityCacheTTL+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if item := refreshed[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]; item == nil || len(item.RecentRuns) != 2 {
		t.Fatalf("refreshed availability = %#v, want 2 runs", item)
	} else if !item.RecentRuns[0].Success || item.RecentRuns[1].Success {
		t.Fatalf("refreshed runs = %#v, want [success, failure]", item.RecentRuns)
	}

	otherScope, err := svc.publicModelAvailability(channelTwo, now.Add(publicModelAvailabilityCacheTTL+2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := otherScope[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]; leaked {
		t.Fatalf("channel-2 scope returned channel-1 availability: %#v", otherScope)
	}
	other := otherScope[publicModelAvailabilityKey{channelID: "channel-2", modelKey: "model-a"}]
	if other == nil || len(other.RecentRuns) != 1 || other.RecentRuns[0].Success {
		t.Fatalf("channel-2 availability = %#v, want its own failed run", other)
	}
}

func TestPublicModelAvailabilityCacheExpiresWhenUTCDayWindowMoves(t *testing.T) {
	svc, db := newModelAvailabilityTestService(t)
	firstNow := time.Date(2026, 10, 8, 23, 59, 50, 0, time.UTC)
	secondNow := firstNow.Add(20 * time.Second)
	seedApiCallLogs(t, db,
		model.ApiCallLog{ID: "before-midnight", UserID: "user-1", ChannelID: "channel-1", Model: "model-a", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: firstNow.Add(-time.Minute)},
	)
	channels := []PublicChannelCatalog{{ID: "channel-1", Models: []PublicChannelModel{{ModelKey: "model-a"}}}}

	first, err := svc.publicModelAvailability(channels, firstNow)
	if err != nil {
		t.Fatal(err)
	}
	if item := first[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]; item == nil || !item.ComputedAt.Equal(firstNow) {
		t.Fatalf("first snapshot = %#v, want computedAt %v", item, firstNow)
	}

	second, err := svc.publicModelAvailability(channels, secondNow)
	if err != nil {
		t.Fatal(err)
	}
	item := second[publicModelAvailabilityKey{channelID: "channel-1", modelKey: "model-a"}]
	if item == nil || !item.ComputedAt.Equal(secondNow) {
		t.Fatalf("second snapshot = %#v, want computedAt %v after UTC window moved", item, secondNow)
	}
	if item.Trend7d[0].Day != "2026-10-03" {
		t.Fatalf("second snapshot first trend day = %q, want 2026-10-03", item.Trend7d[0].Day)
	}
}
