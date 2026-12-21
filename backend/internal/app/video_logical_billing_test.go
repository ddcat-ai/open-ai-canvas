package app

import (
	"encoding/json"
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
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{5000}}
	quote, err := s.QuoteLogicalModel("quote-user", logical.ID, intent)
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"mode": "video", "config": map[string]any{}, "referenceVideos": []any{map[string]any{"durationMs": 5000}}}
	_, input, err = s.resolveTaskModelSelection("quote-user", input, logical.ID, "canvas_video", "", true)
	if err != nil {
		t.Fatal(err)
	}
	order, err := s.taskBillingOrder("quote-user", &model.Task{
		ID: "task", Type: "canvas_video", LogicalModelID: logical.ID, LogicalModelRevisionID: logical.ActiveRevisionID, RouteID: route.ID, ChannelModelID: route.ChannelModelID,
	}, input)
	if err != nil {
		t.Fatal(err)
	}
	if quote.VideoTokenEstimate == nil || quote.VideoTokenEstimate.InputFormulaTokens <= 0 || quote.Quantity != order.Quantity || quote.AmountMicrocredits != order.AmountMicrocredits || order.AmountMicrocredits != order.Quantity*16 {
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
				log := model.ApiCallLog{ID: "log", BillingOrderID: o.ID, Capability: "video", Status: model.ApiCallStatusSucceeded}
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
