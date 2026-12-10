package app

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound/outboundtest"
	"yingce/backend/internal/workbench"
)

func TestViralGenerationDurationsCoverTargetWithMinimumCalls(t *testing.T) {
	for _, test := range []struct {
		target        int
		allowed, want []int
	}{
		{50, []int{15}, []int{15, 15, 15, 15}},
		{60, []int{15}, []int{15, 15, 15, 15}},
		{50, []int{5, 10, 15}, []int{15, 15, 15, 5}},
		{50, []int{5, 10, 15, 20, 25, 30}, []int{30, 20}},
		{16, []int{6, 15}, []int{6, 6, 6}},
		{4, []int{15}, []int{15}},
		{50, []int{0, 61}, nil},
	} {
		if got := viralGenerationSegments(test.target, test.allowed); !slices.Equal(got, test.want) {
			t.Fatalf("target=%d allowed=%v got=%v want=%v", test.target, test.allowed, got, test.want)
		}
	}
	if got := viralScriptSegmentCuts([]int{15, 15, 15, 15}, 50); !slices.Equal(got, []int{15, 30, 45, 50}) {
		t.Fatalf("retained script cuts = %v", got)
	}
}

func newViralBillingFixture(t *testing.T, mode string, durations []int) (*Service, *gorm.DB, VideoReplicationParameters, []model.VideoReplicationAsset) {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	outboundtest.PublicDNS(t, "models.example.com")
	if err := db.Model(&model.ModelChannel{}).Where("id = ?", "channel").Update("base_url", "https://models.example.com").Error; err != nil {
		t.Fatal(err)
	}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceMiniMaxVideo), "MiniMax-H3")
	profile.Video.Operations = []string{"text_to_video", "image_to_video", "reference_to_video"}
	profile.Video.Duration = VideoDurationConfig{Selection: "enum", Values: durations, Default: durations[0]}
	profile.Video.References.MaxImages = 3
	profile.Video.Resolutions = []string{"480P"}
	profile.Video.DefaultResolution = "480P"
	for _, row := range []any{
		&model.ChannelModel{ID: "viral-billing-model", ChannelID: "channel", ModelKey: "MiniMax-H3", DisplayName: "MiniMax H3", Capability: "video", Protocol: model.ChannelInterfaceMiniMaxVideo, Enabled: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)},
		&model.ChannelModelPriceTier{ID: "viral-billing-price", ChannelModelID: "viral-billing-model", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: mode, UnitPriceMicrocredits: 5 * CreditScale, PriceConfigured: true, Enabled: true},
		&model.Resource{ID: "viral-billing-product", UserID: "user", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", "user").Update("available_microcredits", 1000*CreditScale).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true,"creditsEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	params := VideoReplicationParameters{Model: "MiniMax-H3", ChannelID: "channel", Ratio: "16:9", Resolution: "480P", MaxReferenceImages: 3}
	images := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetProductImage, ResourceID: "viral-billing-product"}}
	return s, db, params, images
}

func TestViralQuoteMatchesActualTaskBillingPerRequestAndSecond(t *testing.T) {
	for _, test := range []struct {
		mode    string
		target  int
		allowed []int
		want    int64
	}{
		{"fixed_request", 15, []int{15}, 5},
		{"fixed_request", 50, []int{15}, 20},
		{"fixed_request", 60, []int{15}, 20},
		{"per_second", 50, []int{5, 10, 15}, 250},
		{"per_second", 50, []int{15}, 300},
	} {
		t.Run(fmt.Sprintf("%s/%d/%v", test.mode, test.target, test.allowed), func(t *testing.T) {
			s, db, params, images := newViralBillingFixture(t, test.mode, test.allowed)
			shots := []VideoReplicationShot{}
			for _, seconds := range viralGenerationSegments(test.target, test.allowed) {
				shots = append(shots, VideoReplicationShot{DurationSec: seconds, Prompt: "展示商品"})
			}
			quote, err := s.quoteViralVideo("user", params, shots, images, nil)
			if err != nil || quote != float64(test.want) {
				t.Fatalf("quote=%v want=%d err=%v", quote, test.want, err)
			}
			var charged int64
			for index, shot := range shots {
				refs := []workbench.TaskReference{{ResourceID: images[0].ResourceID, Kind: "image", Role: "reference"}}
				task, err := s.CreateWorkbenchTask("user", viralVideoTask(params, shot.Prompt, shot.DurationSec, refs), "", fmt.Sprintf("billing-%d", index))
				if err != nil {
					t.Fatal(err)
				}
				var order model.BillingOrder
				if err := db.Where("task_id = ?", task.ID).First(&order).Error; err != nil {
					t.Fatal(err)
				}
				wantQuantity := int64(1)
				if test.mode == "per_second" {
					wantQuantity = int64(shot.DurationSec)
				}
				if order.Quantity != wantQuantity || order.BillingMode != test.mode {
					t.Fatalf("wrong billing snapshot: %+v", order)
				}
				if err := s.repo.SettleBillingOrder(order.ID, ""); err != nil {
					t.Fatal(err)
				}
				if err := db.First(&order, "id = ?", order.ID).Error; err != nil {
					t.Fatal(err)
				}
				if order.Status != model.BillingStatusSettled {
					t.Fatalf("bill was not settled: %+v", order)
				}
				charged += order.ActualAmountMicrocredits
			}
			if charged != test.want*CreditScale {
				t.Fatalf("actual charge=%d want=%d", charged, test.want*CreditScale)
			}
		})
	}
}

func TestViralRecognitionModelCannotBeRewrittenByDraftUpdate(t *testing.T) {
	s, _, params, _ := newViralBillingFixture(t, "fixed_request", []int{15})
	params.Viral = &ViralPlanOptions{Stage: "recognize"}
	p, err := s.CreateVideoReplicationProject("user", VideoReplicationProjectInput{Parameters: &params})
	if err != nil {
		t.Fatal(err)
	}
	analysis, _ := json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{EcommerceAgentModelRef: EcommerceAgentModelRef{ModelKey: "seedance", ChannelID: "old"}, ModelFamily: "seedance"}})
	if err := s.repo.UpdateVideoReplicationProject("user", p.ID, map[string]any{"analysis_json": string(analysis)}); err != nil {
		t.Fatal(err)
	}
	params.ModelLabel = "Seedance"
	params.Viral.Stage = "script"
	if _, err := s.UpdateVideoReplicationProject("user", p.ID, VideoReplicationProjectInput{Parameters: &params}); err != nil {
		t.Fatal(err)
	}
	stored, err := s.repo.VideoReplicationProject("user", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var saved VideoReplicationAnalysis
	if err := json.Unmarshal([]byte(stored.AnalysisJSON), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Viral.ModelFamily != "seedance" || saved.Viral.ModelKey != "seedance" {
		t.Fatalf("recognition anchor changed: %+v", saved.Viral)
	}
	if err := s.validateViralPlanSubmission(stored, nil); err == nil {
		t.Fatal("draft parameter rewrite bypassed cross-family recognition guard")
	}
}

func TestViralGenerateDirectlyWithoutPlanningModelAndRejectsForgedDurations(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	s, db, params, images := newViralBillingFixture(t, "fixed_request", []int{15})
	params.TargetSeconds = 40
	// An already confirmed creative brief must not require the script model at submission.
	brief := creativeFixture()
	params.Viral = &ViralPlanOptions{Stage: "script", Confirmed: true, CreativeBrief: brief}
	draft, err := s.CreateVideoReplicationProject("user", VideoReplicationProjectInput{Parameters: &params})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddVideoReplicationAsset("user", draft.ID, VideoReplicationAssetInput{Category: images[0].Category, ResourceID: images[0].ResourceID}); err != nil {
		t.Fatal(err)
	}
	assets, err := s.repo.VideoReplicationAssets("user", draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	script := ViralScript{ID: "billing-script", Title: "商品演示", ExtendedSeconds: 50, SegmentSeconds: []int{15, 15, 15, 15}, Shots: []ViralScriptShot{
		{Start: 0, End: 15, Visual: "商品细节"}, {Start: 15, End: 30, Visual: "展示用法"},
		{Start: 30, End: 45, Visual: "展示使用效果"}, {Start: 45, End: 50, Visual: "完整商品"},
	}}
	inputs := &ViralScriptInputs{CreativeBrief: brief, ModelFamily: "minimax", SegmentMaxSeconds: 15, SegmentSeconds: []int{15, 15, 15}, MediaDigest: viralMediaDigest(assets, params)}
	analysis, _ := json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{ModelFamily: "minimax", Batches: []ViralScriptBatch{{ID: "batch", Seconds: 40, Scripts: []ViralScript{script}, Inputs: inputs}}}})
	if err := s.repo.UpdateVideoReplicationProject("user", draft.ID, map[string]any{"analysis_json": string(analysis)}); err != nil {
		t.Fatal(err)
	}
	edit := script
	edit.ExtendedSeconds, edit.SegmentSeconds = 0, nil
	if _, err := s.SaveViralScript("user", draft.ID, script.ID, edit); err != nil {
		t.Fatalf("could not save the extended timeline: %v", err)
	}
	input := ViralGenerateInput{IdempotencyKey: "duration-forgery", ScriptID: script.ID, Model: params.Model, ChannelID: params.ChannelID, Ratio: params.Ratio, Resolution: params.Resolution, MaxReferenceImages: 3, EstimatedCredits: -999}
	for i := 0; i < 5; i++ {
		input.Segments = append(input.Segments, ViralGenerateSegment{Seconds: 10, Prompt: "展示商品"})
	}
	if _, err := s.GenerateViralVideo("user", draft.ID, input, ""); err == nil {
		t.Fatal("client's invented ten-second capability was accepted")
	}
	var projects, orders int64
	db.Model(&model.VideoReplicationProject{}).Count(&projects)
	db.Model(&model.BillingOrder{}).Count(&orders)
	if projects != 1 || orders != 0 {
		t.Fatalf("rejected submission created projects=%d orders=%d", projects, orders)
	}
	input.Segments = []ViralGenerateSegment{}
	for i := 0; i < 4; i++ {
		input.Segments = append(input.Segments, ViralGenerateSegment{Seconds: 15, Prompt: "展示商品"})
	}
	type outcome struct {
		project *VideoReplicationProjectView
		err     error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() { p, e := s.GenerateViralVideo("user", draft.ID, input, ""); results <- outcome{p, e} }()
	}
	first, second := <-results, <-results
	created, err := first.project, first.err
	if err != nil || created.Status == model.VideoReplicationStatusFailed {
		t.Fatalf("extended timeline submission rejected: %+v %v", created, err)
	}
	if second.err != nil || second.project.ID != created.ID {
		t.Fatalf("concurrent submission created another project: %+v %v", second.project, second.err)
	}
	if created.Plan == nil || created.Plan.TargetSeconds != 50 || created.Plan.TaskCount != 4 || created.Plan.EstimatedCredits != 20 || !created.Plan.UsesFFmpegCompose {
		t.Fatalf("wrong authoritative plan: %+v", created.Plan)
	}
	var order model.BillingOrder
	if err := db.Where("capability = ?", "video").First(&order).Error; err != nil {
		t.Fatal(err)
	}
	if order.Quantity != 1 || order.ReservedAmountMicrocredits != 5*CreditScale {
		t.Fatalf("wrong first-segment bill: %+v", order)
	}
	// A response can be lost after billing. Replaying the same request must
	// restore the original project without creating projects, runs, or bills.
	before := map[string]int64{}
	for _, table := range []string{"video_replication_projects", "video_replication_shot_runs", "tasks", "billing_orders"} {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		before[table] = count
	}
	for i := 0; i < 2; i++ {
		restored, err := s.GenerateViralVideo("user", draft.ID, input, "retry")
		if err != nil || restored.ID != created.ID {
			t.Fatalf("lost response created another project: %+v %v", restored, err)
		}
	}
	for table, want := range before {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count != want {
			t.Fatalf("replay changed %s: %d -> %d (%v)", table, want, count, err)
		}
	}
	if _, err := s.GenerateViralVideo("another-user", draft.ID, input, ""); err == nil {
		t.Fatal("receipt leaked across accounts")
	}
	// A completed retry receipt must still be recognized after its task ends.
	retryRun := &model.VideoReplicationShotRun{ID: newID(), UserID: "user", ProjectID: created.ID, ShotID: "retry-fixture", IdempotencyKey: "viral-retry-lost-retry-response:retry-fixture", Status: model.VideoReplicationRunFailed}
	if err := db.Create(retryRun).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpdateVideoReplicationProject("user", created.ID, map[string]any{"status": model.VideoReplicationStatusFailed}); err != nil {
		t.Fatal(err)
	}
	var runsBefore int64
	db.Model(&model.VideoReplicationShotRun{}).Count(&runsBefore)
	recovered, err := s.StartVideoReplication("user", created.ID, VideoReplicationStartInput{SubmissionID: "lost-retry-response"})
	if err != nil || recovered.ID != created.ID {
		t.Fatalf("retry receipt was not restored: %+v %v", recovered, err)
	}
	var runsAfter int64
	db.Model(&model.VideoReplicationShotRun{}).Count(&runsAfter)
	if runsAfter != runsBefore {
		t.Fatal("retry response loss created another run")
	}
}

func TestViralTimelineTrimsGeneratedFootageToTarget(t *testing.T) {
	for _, strategy := range []string{VideoReplicationStrategyNative, VideoReplicationStrategySegmented} {
		board := VideoReplicationStoryboard{Shots: []VideoReplicationShot{}}
		runs := []model.VideoReplicationShotRun{}
		count, target := 4, 50
		if strategy == VideoReplicationStrategyNative {
			count, target = 1, 5
		}
		for i := 0; i < count; i++ {
			id := fmt.Sprintf("seg-%d", i+1)
			board.Shots = append(board.Shots, VideoReplicationShot{ID: id, DurationSec: 15})
			if strategy == VideoReplicationStrategyNative {
				id = videoReplicationNativeShotID
			}
			runs = append(runs, model.VideoReplicationShotRun{ID: id, ShotID: id, Kind: "video", Selected: true, Status: model.VideoReplicationRunSucceeded, OutputResourceID: id})
		}
		plan := &VideoReplicationPlan{Strategy: strategy, TargetSeconds: target, UsesFFmpegCompose: true}
		timeline, _, missing := buildVideoReplicationTimeline(board, VideoReplicationParameters{ViralSource: "draft"}, plan, runs, func(string) int64 { return 15000 })
		if len(missing) > 0 || timeline.DurationMs != int64(target)*1000 {
			t.Fatalf("strategy=%s duration=%d missing=%v", strategy, timeline.DurationMs, missing)
		}
		if got := timeline.Clips[len(timeline.Clips)-1].DurationMs; got != 5000 {
			t.Fatalf("final clip retains %dms", got)
		}
	}
}
