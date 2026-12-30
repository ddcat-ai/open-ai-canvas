package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaNextActionChoosesSingleProjectEntryPoint(t *testing.T) {
	cases := []struct {
		name       string
		production DramaProductionView
		episodes   []DramaEpisodeRow
		jobs       map[string]int64
		inbox      []DramaInboxItem
		failures   int
		want       string
		wantID     string
	}{
		{name: "draft", production: DramaProductionView{Status: model.DramaStatusDraft}, want: DramaNextActionStart},
		{name: "paused", production: DramaProductionView{Status: model.DramaStatusPaused}, want: DramaNextActionResume},
		{name: "blocked", production: DramaProductionView{Status: model.DramaStatusPaused, PauseReason: dramaBudgetPauseReason}, failures: 2, want: DramaNextActionBlocked},
		{
			name:       "review before media release",
			production: DramaProductionView{Status: model.DramaStatusRunning},
			episodes:   []DramaEpisodeRow{{ID: "ep-1", Number: 1, Stage: model.DramaEpisodeReview, AwaitingMedia: true}},
			inbox:      []DramaInboxItem{{Kind: "review", Detail: "确认后继续", EpisodeID: "ep-1"}},
			want:       DramaNextActionReview,
			wantID:     "ep-1",
		},
		{
			name:       "release media",
			production: DramaProductionView{Status: model.DramaStatusRunning},
			episodes:   []DramaEpisodeRow{{ID: "ep-2", Number: 2, AwaitingMedia: true}},
			want:       DramaNextActionReleaseMedia,
			wantID:     "ep-2",
		},
		{
			name:       "retry failed",
			production: DramaProductionView{Status: model.DramaStatusRunning},
			failures:   2,
			want:       DramaNextActionRetryFailed,
		},
		{
			name:       "retry paused failure",
			production: DramaProductionView{Status: model.DramaStatusPaused, PauseReason: "作品改编失败：上游返回错误"},
			failures:   1,
			want:       DramaNextActionRetryFailed,
		},
		{
			name:       "wait for jobs",
			production: DramaProductionView{Status: model.DramaStatusRunning},
			jobs:       map[string]int64{model.DramaJobQueued: 1},
			want:       DramaNextActionWait,
		},
		{name: "complete", production: DramaProductionView{Status: model.DramaStatusCompleted}, want: DramaNextActionComplete},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := dramaNextAction(DramaSummary{
				Production:        tc.production,
				Episodes:          tc.episodes,
				JobCounts:         tc.jobs,
				Inbox:             tc.inbox,
				InboxFailureCount: tc.failures,
			})
			if got.Action != tc.want || got.NextEpisodeID != tc.wantID {
				t.Fatalf("next action = %+v, want action=%q episode=%q", got, tc.want, tc.wantID)
			}
		})
	}
}

func TestDramaSummaryPublishesNextActionForManualMedia(t *testing.T) {
	svc, _ := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual).Project.ID
	runDramaTicks(t, svc, project, 20)

	summary, err := svc.DramaSummary("usr-drama", project)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Production.NextAction.Action != DramaNextActionReleaseMedia {
		t.Fatalf("next action = %+v, want release media", summary.Production.NextAction)
	}
	if summary.Production.NextAction.NextEpisodeID == "" || summary.Production.NextAction.AwaitingMediaCount == 0 {
		t.Fatalf("next action must point to the first waiting episode: %+v", summary.Production.NextAction)
	}
	first, second := summary.Episodes[0], summary.Episodes[1]
	if _, err := svc.GenerateDramaSegments("usr-drama", project, first.ID, GenerateDramaSegmentsRequest{Segments: []int{0, 1}, OnlySelected: true}); err != nil {
		t.Fatal(err)
	}
	summary, err = svc.DramaSummary("usr-drama", project)
	if err != nil {
		t.Fatal(err)
	}
	action := summary.Production.NextAction
	if summary.Episodes[0].AwaitingMedia || action.Action != DramaNextActionReleaseMedia || action.NextEpisodeID != second.ID || action.AwaitingMediaCount != 1 {
		t.Fatalf("queued videos must not intercept release of the next episode: %+v", action)
	}
}

func TestDramaWorkflowSnapshotAggregatesProjectState(t *testing.T) {
	summary := DramaSummary{
		Production: DramaProductionView{Status: model.DramaStatusRunning, NextAction: DramaNextAction{AwaitingMediaCount: 1}},
		Episodes: []DramaEpisodeRow{
			{Stage: model.DramaEpisodeDone, Stats: DramaEpisodeStats{Segments: 2, PromptReady: 2, VideoReady: 2}},
			{Stage: model.DramaEpisodeReview, AwaitingMedia: true, Stats: DramaEpisodeStats{Segments: 2, PromptReady: 2}},
		},
		JobCounts: map[string]int64{model.DramaJobRunning: 1},
		Inbox:     []DramaInboxItem{{Kind: "review"}},
	}

	summary.Production.NextAction = dramaNextAction(summary)
	got := dramaWorkflowSnapshot(summary)
	if got.Phase != dramaWorkflowReview || got.TotalEpisodes != 2 || got.CompletedEpisodes != 1 || got.Progress != 75 {
		t.Fatalf("workflow snapshot = %+v", got)
	}
	if len(got.Steps) != 4 || got.Steps[0].State != "done" || got.Steps[3].Done != 1 {
		t.Fatalf("workflow steps = %+v", got.Steps)
	}
}

func TestDramaWorkflowSnapshotExposesWarningsAndPartialOutcome(t *testing.T) {
	summary := DramaSummary{
		Production:        DramaProductionView{Status: model.DramaStatusRunning, NextAction: DramaNextAction{}},
		Episodes:          []DramaEpisodeRow{{Stage: model.DramaEpisodeDone, Warning: "待复核"}, {Stage: model.DramaEpisodePrompts}},
		InboxFailureCount: 1,
		Inbox:             []DramaInboxItem{{Kind: "episode_warning", Severity: "warning"}},
	}
	summary.Production.NextAction = dramaNextAction(summary)
	got := dramaWorkflowSnapshot(summary)
	if got.Outcome != "partial" || got.WarningItems != 1 {
		t.Fatalf("workflow outcome = %+v", got)
	}
}

func TestDramaWorkflowSnapshotTreatsReadyIntermediateWorkAsPartial(t *testing.T) {
	summary := DramaSummary{
		Production:        DramaProductionView{Status: model.DramaStatusRunning, NextAction: DramaNextAction{}},
		Episodes:          []DramaEpisodeRow{{Stage: model.DramaEpisodePrompts, Stats: DramaEpisodeStats{Segments: 2, PromptReady: 2}}, {Stage: model.DramaEpisodeQueued}},
		InboxFailureCount: 1,
		Inbox:             []DramaInboxItem{{Kind: "segment_failed", Severity: "error", Media: "video"}},
	}
	summary.Production.NextAction = dramaNextAction(summary)
	if got := dramaWorkflowSnapshot(summary); got.Outcome != "partial" {
		t.Fatalf("workflow outcome = %+v, want partial while intermediate work is ready", got)
	}
}

func TestDramaWorkflowSnapshotUsesActualCompletionAndFullCounts(t *testing.T) {
	summary := DramaSummary{Production: DramaProductionView{Status: model.DramaStatusPaused, PauseReason: "分集失败"}}
	summary.Production.NextAction = dramaNextAction(summary)
	if got := dramaWorkflowSnapshot(summary); got.Outcome != "failed" {
		t.Fatalf("plan failure without segment errors = %+v", got)
	}
	summary.Episodes = make([]DramaEpisodeRow, 26)
	summary.Episodes[0].Stage = model.DramaEpisodePrompts
	if got := dramaWorkflowSnapshot(summary); got.Progress != 0 || got.Outcome != "partial" {
		t.Fatalf("rounding must not hide saved work: %+v", got)
	}
	summary.Episodes = []DramaEpisodeRow{{Stage: model.DramaEpisodeDone, Warning: "核对出处"}}
	summary.Production.Status = model.DramaStatusCompleted
	summary.Production.NextAction.Action = DramaNextActionReview
	if got := dramaWorkflowSnapshot(summary); got.Outcome != "in_progress" || got.WarningItems != 1 {
		t.Fatalf("sample awaits confirmation: %+v", got)
	}
	summary.Production.NextAction.Action = DramaNextActionComplete
	if got := dramaWorkflowSnapshot(summary); got.Outcome != "success_with_warning" {
		t.Fatalf("completed project with warnings: %+v", got)
	}
}
