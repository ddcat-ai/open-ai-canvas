package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func newUnifiedVideoFixture(t *testing.T) (*Service, *gorm.DB, model.LogicalModel, model.LogicalModelRoute) {
	t.Helper()
	svc, db, _, channelModel, profile := newVideoTokenQuoteFixture(t)
	const upstream = "doubao-seedance-2-5"
	channelModel.ProviderModelKey = upstream
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("provider_model_key", upstream).Error; err != nil {
		t.Fatal(err)
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "video")
	if err != nil {
		t.Fatal(err)
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	logical := model.LogicalModel{
		ID: "logical-aliased-video", Code: "video-alias", Capability: "video", Enabled: true,
		ActiveRevisionID: "aliased-video-revision", PricePolicy: "unified", BillingMode: "token", OutputPriceMicrocredits: 16_000_000,
	}
	revision := model.LogicalModelRevision{
		ID: logical.ActiveRevisionID, LogicalModelID: logical.ID, Version: 1, CapabilitySpecJSON: string(specJSON),
		DefaultOptionsJSON: `{"vquality":"480p","size":"16:9","videoSeconds":5,"videoGenerateAudio":true}`,
	}
	route := model.LogicalModelRoute{ID: "aliased-video-route", LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Weight: 1}
	for _, row := range []any{&logical, &revision, &route} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return svc, db, logical, route
}

func TestVideoProcessingLogicalOrderMatchesQuote(t *testing.T) {
	s, db, logical, route := newUnifiedVideoFixture(t)
	profile := DefaultModelCapabilityConfigForModel(VolcengineMediaKitVideoDepthProtocol, "depth")
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "video")
	if err != nil {
		t.Fatal(err)
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.LogicalModelRevision{}).Where("id = ?", logical.ActiveRevisionID).Updates(map[string]any{
		"capability_spec_json": string(specJSON), "default_options_json": "{}",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", route.ChannelModelID).Updates(map[string]any{
		"capability_config_json": string(profileJSON), "protocol": VolcengineMediaKitVideoDepthProtocol, "provider_model_key": "standard",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Resource{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{ID: "source", UserID: "quote-user", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 5000}).Error; err != nil {
		t.Fatal(err)
	}
	intent := ModelRequestIntent{Capability: "video", Operation: VideoProcessingOperationDepth, Inputs: map[string]int{"video": 1}, Options: map[string]any{"videoSeconds": 5}}
	quote, err := s.QuoteLogicalModel("quote-user", logical.ID, intent)
	if err != nil {
		t.Fatal(err)
	}
	raw := quoteInput(intent, "")
	raw["config"].(map[string]any)["videoSeconds"] = 1
	raw["referenceVideos"] = []any{map[string]any{"storageKey": "resource:source", "durationMs": 1000}}
	routed, input, err := s.resolveTaskModelSelection("quote-user", raw, logical.ID, "canvas_video", intent.Operation, true)
	if err != nil {
		t.Fatal(err)
	}
	task := &model.Task{
		ID: "depth", UserID: "quote-user", Type: "canvas_video", Operation: intent.Operation, LogicalModelID: logical.ID,
		LogicalModelRevisionID: logical.ActiveRevisionID, RouteID: route.ID, ChannelModelID: route.ChannelModelID,
	}
	order, err := s.taskBillingOrder(task.UserID, task, input)
	if err != nil {
		t.Fatal(err)
	}
	if quote.ReferenceVideo != nil || order.ReferenceVideoCount != 0 || order.AmountMicrocredits == 0 || order.AmountMicrocredits != quote.AmountMicrocredits || stringValue(input["prompt"]) == "" {
		t.Fatalf("quote=%+v order=%d references=%d", quote, order.AmountMicrocredits, order.ReferenceVideoCount)
	}
	if _, err := s.prepareRoutedTaskInput("another-user", input, routed); err == nil {
		t.Fatal("route change accepted a source owned by another user")
	}
	routed.LogicalModel.PricePolicy = "channel"
	routed.ChannelModel.PriceTiers = []model.ChannelModelPriceTier{
		newSelectionPriceTier("short", `{"operation":"depth","videoSeconds":"1"}`, "short", "per_second"),
		newSelectionPriceTier("actual", `{"operation":"depth","videoSeconds":"5"}`, "actual", "per_second"),
	}
	routed.PriceTier = &routed.ChannelModel.PriceTiers[0]
	if _, err := s.prepareRoutedTaskInput(task.UserID, input, routed); err != nil {
		t.Fatal(err)
	}
	if inputConfigValue(input, "priceTierId") != "actual" || inputConfigValue(input, "providerModelKey") != "actual" {
		t.Fatal("processing route kept the tier for the declared duration")
	}
	routed.ChannelModel.Protocol = model.ChannelInterfaceVolcengineArkVideo
	if _, err := s.prepareRoutedTaskInput(task.UserID, input, routed); err != nil || referenceVideoUsageFromInput(input).Count != 1 {
		t.Fatalf("regular video route still excluded the reference: %v", err)
	}
}

func TestUnifiedVideoQuoteAndTaskUseResolvedProviderGeneration(t *testing.T) {
	svc, db, logical, route := newUnifiedVideoFixture(t)
	quote, err := svc.QuoteLogicalModel(testGroupUserID(svc), logical.ID, ModelRequestIntent{Capability: "video"})
	if err != nil {
		t.Fatal(err)
	}
	routed, input, err := svc.resolveTaskModelSelection(testGroupUserID(svc), map[string]any{"mode": "video", "config": map[string]any{}}, logical.ID, "canvas_video", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if routed.PriceTier != nil || input["config"].(map[string]any)["providerModelKey"] != "doubao-seedance-2-5" {
		t.Fatalf("unified route did not preserve its provider model: %#v", input)
	}
	order, err := svc.taskBillingOrder("quote-user", &model.Task{
		ID: "aliased-video-task", Type: "canvas_video", LogicalModelID: logical.ID,
		LogicalModelRevisionID: logical.ActiveRevisionID, RouteID: route.ID, ChannelModelID: route.ChannelModelID,
	}, input)
	if err != nil {
		t.Fatal(err)
	}
	if quote.VideoTokenEstimate == nil || quote.VideoTokenEstimate.OutputWidth != 854 || quote.VideoTokenEstimate.OutputHeight != 480 || quote.VideoTokenEstimate.DimensionsEstimated {
		t.Fatalf("wrong generation-specific quote: %#v", quote.VideoTokenEstimate)
	}
	if order == nil || order.VideoFormulaTokens != 48038 || order.Quantity != 52842 || order.AmountMicrocredits != 845472 || quote.Quantity != order.Quantity || quote.AmountMicrocredits != order.AmountMicrocredits {
		t.Fatalf("quote/task mismatch: quote=%#v order=%#v", quote, order)
	}
	assertVideoQuoteHasNoFinancialWrites(t, db)
}

func TestUnifiedVideoTokenQuoteAndSettlement(t *testing.T) {
	s, db, logical, route := newUnifiedVideoFixture(t)
	probes := setupUnifiedVideoReference(t, db, "5.000")
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{5000}}
	quote, err := s.QuoteLogicalModel("quote-user", logical.ID, intent)
	if err != nil {
		t.Fatal(err)
	}
	probes(0)
	input := map[string]any{"mode": "video", "config": map[string]any{}, "referenceVideos": []any{map[string]any{"storageKey": "resource:ref", "mimeType": "video/mp4"}}}
	_, input, err = s.resolveTaskModelSelection("quote-user", input, logical.ID, "canvas_video", "", true)
	if err != nil {
		t.Fatal(err)
	}
	task := &model.Task{
		ID: "task", Type: "canvas_video", LogicalModelID: logical.ID, LogicalModelRevisionID: logical.ActiveRevisionID, RouteID: route.ID, ChannelModelID: route.ChannelModelID,
	}
	t.Run("probe required without cost", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if _, err := s.taskBillingOrder("quote-user", task, input); err == nil {
			t.Fatal("accepted unmeasurable video without cost configuration")
		}
	})
	order, err := s.taskBillingOrder("quote-user", task, input)
	if err != nil {
		t.Fatal(err)
	}
	probes(1)
	if quote.VideoTokenEstimate == nil || quote.VideoTokenEstimate.InputFormulaTokens <= 0 || quote.Quantity != order.Quantity || quote.AmountMicrocredits != order.AmountMicrocredits || order.AmountMicrocredits != order.Quantity*16 || order.ReferenceVideoMillis != 5000 {
		t.Fatalf("quote=%+v order=%+v", quote, order)
	}
	assertVideoQuoteHasNoFinancialWrites(t, db)
	for _, tc := range []struct {
		name, usage string
		wantTokens  int64
	}{
		{"total", `{"total_tokens":400000}`, 400000},
		{"detail", `{"input_video_tokens":200000,"output_video_tokens":200000}`, 400000},
		{"partial", `{"input_video_tokens":100000,"total_tokens":400000}`, 400000},
		{"zero output", `{"input_video_tokens":400000,"output_video_tokens":0}`, 400000},
		{"output only", `{"output_video_tokens":200000}`, 200000 + quote.VideoTokenEstimate.InputFormulaTokens},
		{"missing", `{}`, quote.VideoTokenEstimate.FormulaTokens},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusRefunded} {
				o := *order
				o.Status = status
				svc, db := videoSettlementFixture(t, o)
				log := model.ApiCallLog{UserID: o.UserID, ID: "log", BillingOrderID: o.ID, Capability: "video", Status: model.ApiCallStatusSucceeded}
				svc.EnrichAPICallLog(&log, []byte(`{"status":"succeeded","usage":`+tc.usage+`}`))
				if err := db.Create(&log).Error; err != nil {
					t.Fatal(err)
				}
				if err := svc.settleRecoveredBilling(&model.Task{BillingOrderID: o.ID}, "provider"); err != nil {
					t.Fatal(err)
				}
				got, err := svc.repo.BillingOrder(o.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.ActualAmountMicrocredits != tc.wantTokens*16 || got.InputTokens+got.OutputTokens != tc.wantTokens {
					t.Fatalf("status=%s charge=%d tokens=%d/%d want=%d", status, got.ActualAmountMicrocredits, got.InputTokens, got.OutputTokens, tc.wantTokens)
				}
			}
		})
	}
	if quote.ReferenceVideo == nil || !quote.ReferenceVideo.Billed || quote.ReferenceVideo.ReferenceSeconds != 5 || !order.ReferenceVideoBilled || order.InputTokenPriceMicrocredits != order.OutputTokenPriceMicrocredits || order.VideoInputFormulaTokens != quote.VideoTokenEstimate.InputFormulaTokens {
		t.Errorf("reference=%+v order input=%d price=%d", quote.ReferenceVideo, order.VideoInputFormulaTokens, order.InputTokenPriceMicrocredits)
	}
}

func setupUnifiedVideoReference(t *testing.T, db *gorm.DB, duration string) func(int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("ffprobe fixture uses a POSIX shell")
	}
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	t.Setenv("PROBE_CALLS", calls)
	script := "#!/bin/sh\necho >> \"$PROBE_CALLS\"\necho '{\"format\":{\"duration\":\"" + duration + "\"}}'\n"
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := db.AutoMigrate(&model.Resource{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{ID: "ref", UserID: "quote-user", Provider: "local", ObjectKey: "test.mp4", MimeType: "video/mp4", Status: model.ResourceStatusReady}).Error; err != nil {
		t.Fatal(err)
	}
	return func(want int) {
		t.Helper()
		data, err := os.ReadFile(calls)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if len(data) != want {
			t.Errorf("ffprobe calls=%d want=%d", len(data), want)
		}
	}
}

func TestUnifiedVideoCostMeasuresReferences(t *testing.T) {
	for _, mode := range []string{"per_second", "token"} {
		t.Run(mode, func(t *testing.T) {
			s, db, logical, route := newUnifiedVideoFixture(t)
			probes := setupUnifiedVideoReference(t, db, "10.000")
			if err := db.AutoMigrate(&model.Task{}, &model.TaskResourceReference{}, &model.RouteAttempt{}, &model.IDSequence{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", route.ChannelModelID).Updates(map[string]any{
				"billing_mode": mode, "cost_configured": true, "cost_reference_video_unit_price_microcredits": 30, "cost_unit_price_microcredits": 60,
				"cost_reference_video_output_token_price_microcredits": 12_000_000, "cost_output_token_price_microcredits": 6_000_000,
			}).Error; err != nil {
				t.Fatal(err)
			}
			ref := map[string]any{"storageKey": "resource:ref", "mimeType": "video/mp4", "durationMs": 1000}
			input := map[string]any{"mode": "video", "prompt": "test", "config": map[string]any{}, "referenceVideos": []any{ref}}
			_, input, err := s.resolveTaskModelSelection("quote-user", input, logical.ID, "canvas_video", "", true)
			if err != nil {
				t.Fatal(err)
			}
			task := model.Task{ID: "task", UserID: "quote-user", Type: "canvas_video", Status: model.TaskStatusRunning, LogicalModelID: logical.ID, LogicalModelRevisionID: logical.ActiveRevisionID, RouteID: route.ID, ChannelModelID: route.ChannelModelID}
			order, err := s.taskBillingOrder(task.UserID, &task, input)
			if err != nil {
				t.Fatal(err)
			}
			check := func(stage string, got *model.BillingOrder) {
				t.Helper()
				if got.ReferenceVideoMillis != 10000 || got.VideoInputFormulaTokens != 96_075 || got.VideoFormulaTokens != 144_113 || got.Quantity != 158_525 || got.ReservedAmountMicrocredits != 2_536_400 {
					t.Errorf("%s: sale used %dms input=%d total=%d quantity=%d reserved=%d", stage, got.ReferenceVideoMillis, got.VideoInputFormulaTokens, got.VideoFormulaTokens, got.Quantity, got.ReservedAmountMicrocredits)
				}
				if got.CostBillingMode != mode || !got.CostPricing.Configured {
					t.Fatalf("%s: missing cost tier", stage)
				}
				if mode == "per_second" && got.CostVideoInputSeconds != 10 {
					t.Errorf("%s: cost seconds = %d, want 10", stage, got.CostVideoInputSeconds)
				}
				// 854 × 480，24 帧。先分别向上取整总量和输出，再相减得到输入。
				if mode == "token" && (got.CostVideoInputFormulaTokens != 96_075 || got.CostVideoFormulaTokens != 144_113) {
					t.Errorf("%s: cost tokens=%d/%d, want 10s input and 5s output", stage, got.CostVideoInputFormulaTokens, got.CostVideoFormulaTokens)
				}
			}
			check("initial", order)
			probes(1)
			task.BillingOrderID, task.RouteID = order.ID, "previous"
			order.Status = model.BillingStatusRunning
			order.CostVideoInputSeconds, order.CostVideoInputFormulaTokens = 0, 0
			delete(input["referenceVideos"].([]any)[0].(map[string]any), "durationMs")
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			task.InputJSON = string(raw)
			if err := db.Create(order).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			t.Run("probe failure", func(t *testing.T) {
				t.Setenv("PATH", t.TempDir())
				if _, err := s.taskBillingOrder(task.UserID, &model.Task{
					ID: "unmeasurable", Type: task.Type, LogicalModelID: logical.ID, LogicalModelRevisionID: logical.ActiveRevisionID,
					RouteID: route.ID, ChannelModelID: route.ChannelModelID,
				}, input); err == nil {
					t.Fatal("accepted an unmeasurable reference")
				}
				if _, err := s.switchTaskToNextRoute(&task, []model.RouteAttempt{{RouteID: "previous"}}); err == nil {
					t.Fatal("switched despite failed measurement")
				}
				var saved model.Task
				if err := db.First(&saved, "id = ?", task.ID).Error; err != nil {
					t.Fatal(err)
				}
				unchanged, err := s.repo.BillingOrder(order.ID)
				if err != nil {
					t.Fatal(err)
				}
				if task.RouteID != "previous" || saved.RouteID != "previous" || unchanged.CostVideoInputSeconds != 0 || unchanged.CostVideoInputFormulaTokens != 0 || unchanged.AmountMicrocredits != order.AmountMicrocredits {
					t.Fatal("failed measurement changed the route or billing snapshot")
				}
			})
			if _, err := s.switchTaskToNextRoute(&task, []model.RouteAttempt{{RouteID: "previous"}}); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			check("switch", got)
			probes(2)
			if got.AmountMicrocredits != order.AmountMicrocredits || got.VideoFormulaTokens != order.VideoFormulaTokens || got.VideoInputFormulaTokens != order.VideoInputFormulaTokens {
				t.Fatal("route switch repriced the unified sale")
			}
		})
	}
}

func TestRoutedProviderSelectionFallsBackWithoutTierOverride(t *testing.T) {
	for _, test := range []struct {
		name     string
		provider string
		tier     *model.ChannelModelPriceTier
		want     string
	}{
		{name: "unified without tier", provider: "provider-default", want: "provider-default"},
		{name: "empty tier override", provider: "provider-default", tier: &model.ChannelModelPriceTier{ID: "tier"}, want: "provider-default"},
		{name: "tier override", provider: "provider-default", tier: &model.ChannelModelPriceTier{ID: "tier", ProviderModelKey: "provider-tier"}, want: "provider-tier"},
		{name: "model key fallback", tier: &model.ChannelModelPriceTier{ID: "tier"}, want: "model-alias"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := applyRoutedProviderSelection(map[string]any{"config": map[string]any{"providerModelKey": "untrusted-client-model"}}, &RoutedModel{
				ChannelModel: model.ChannelModel{ChannelID: "channel", ModelKey: "model-alias", ProviderModelKey: test.provider}, PriceTier: test.tier,
			})
			if got := input["config"].(map[string]any)["providerModelKey"]; got != test.want {
				t.Fatalf("providerModelKey = %v, want %s", got, test.want)
			}
		})
	}
}

func TestUnifiedVideoModelSaveRejectsInvalidTokenPricesBeforePersistence(t *testing.T) {
	for _, test := range []struct {
		name          string
		input, output int64
		cached        int64
	}{
		{name: "hidden input", input: 1, output: 16_000_000},
		{name: "hidden cache", output: 16_000_000, cached: 1},
		{name: "too expensive", output: maxChannelModelTokenPriceMicrocredits + 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			// A nil repository proves invalid price fields fail before IDs or revisions are written.
			_, _, _, _, err := (&Service{}).logicalModelBundle(&model.User{ID: "admin"}, "", LogicalModelRequest{
				Code: "video-test", Name: "Video", Capability: "video", PricePolicy: "unified", BillingMode: "token",
				CapabilitySpec:         CapabilitySpec{Version: 1, Capability: "video"},
				InputPriceMicrocredits: test.input, OutputPriceMicrocredits: test.output, CachedPriceMicrocredits: test.cached,
			})
			if err == nil {
				t.Fatal("invalid unified video pricing accepted")
			}
		})
	}
}

func TestUnifiedVideoModelSaveAllowsFreeAndMaximumTokenPrices(t *testing.T) {
	for _, outputPrice := range []int64{0, 16_000_000, maxChannelModelTokenPriceMicrocredits} {
		svc, _, _, channelModel, profile := newVideoTokenQuoteFixture(t)
		spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "video")
		if err != nil {
			t.Fatal(err)
		}
		item, _, _, _, err := svc.logicalModelBundle(&model.User{ID: "admin"}, "", LogicalModelRequest{
			Code: "video-test", Name: "Video", Capability: "video", PricePolicy: "unified", BillingMode: "token", Enabled: true,
			CapabilitySpec: spec, OutputPriceMicrocredits: outputPrice,
			Routes: []LogicalRouteRequest{{ChannelModelID: channelModel.ID, Enabled: true, Weight: 1}},
		})
		if err != nil || item == nil || item.OutputPriceMicrocredits != outputPrice {
			t.Fatalf("output price %d: model=%#v error=%v", outputPrice, item, err)
		}
	}
}
