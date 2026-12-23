package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func videoReferenceQuote(t *testing.T, svc *Service, channelID string, modelKey string, references int) *LogicalModelQuote {
	t.Helper()
	intent := ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
	if references > 0 {
		intent.Inputs = map[string]int{"video": references}
	}
	quote, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{ChannelID: channelID, ModelKey: modelKey, Intent: intent})
	if err != nil {
		t.Fatalf("QuoteChannelModel() error = %v", err)
	}
	return quote
}

func TestVideoTokenReferenceBillingDisabledIgnoresReferenceVideos(t *testing.T) {
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	quote := videoReferenceQuote(t, svc, channel.ID, channelModel.ModelKey, 1)
	// 开关关闭：挂参考视频的报价与不挂完全一致，只按 5 秒生成时长计 Token。
	assertVideoTokenQuote(t, quote, 1_900_800)
	assertVideoQuoteHasNoFinancialWrites(t, db)
}

func TestVideoTokenReferenceBillingEnabledUsesReferencePrice(t *testing.T) {
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-audio").Update("reference_video_output_token_price_microcredits", 32_000_000).Error; err != nil {
		t.Fatal(err)
	}
	// 不挂参考视频仍用原价。
	assertVideoTokenQuote(t, videoReferenceQuote(t, svc, channel.ID, channelModel.ModelKey, 0), 1_900_800)

	// 参考 15 秒 × 32，输出 5 秒 × 16，各部分包含 10% 预留。
	quote := videoReferenceQuote(t, svc, channel.ID, channelModel.ModelKey, 1)
	if quote.VideoTokenEstimate == nil || quote.VideoTokenEstimate.ReferenceSeconds != 15 || quote.VideoTokenEstimate.FormulaTokens != 432_000 {
		t.Fatalf("reference estimate = %#v", quote.VideoTokenEstimate)
	}
	if quote.Quantity != 475_200 || quote.VideoTokenEstimate.InputFormulaTokens != 324_000 || quote.AmountMicrocredits != 13_305_600 {
		t.Fatalf("reference quote = %#v, want 475200 tokens and 13305600 microcredits", quote)
	}
	assertVideoQuoteHasNoFinancialWrites(t, db)
}

func TestVideoTokenReferenceBillingAllowsFreeInput(t *testing.T) {
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	q := videoReferenceQuote(t, svc, channel.ID, channelModel.ModelKey, 1)
	if q.AmountMicrocredits != 1_900_800 {
		t.Fatalf("free input changed output price: %+v", q)
	}
}

func newPerSecondReferenceFixture(t *testing.T, enabled bool) (*Service, model.ModelChannel, model.ChannelModel) {
	t.Helper()
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", channelModel.ID).Updates(map[string]any{
		"billing_mode": "per_second", "unit_price_microcredits": 1_000_000, "output_token_price_microcredits": 0,
		"reference_video_unit_price_microcredits": 2_000_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("reference_video_billing", enabled).Error; err != nil {
		t.Fatal(err)
	}
	return svc, channel, channelModel
}

func perSecondReferenceOrder(t *testing.T, svc *Service, channel model.ModelChannel, channelModel model.ChannelModel, measure func() (int64, error)) (*model.BillingOrder, error) {
	t.Helper()
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
	estimate := tokenBillingEstimate{ReferenceVideos: referenceVideoUsage{Count: 1, RecordedMillis: 3_000, RecordedKnown: true, Measure: measure}}
	return svc.newBillingOrderWithPriceTier("quote-user", "task", "reference-test", channel.ID, channelModel.ModelKey, "video", "test", 5, estimate, "", intent)
}

func TestPerSecondReferenceBillingAddsMeasuredSeconds(t *testing.T) {
	svc, channel, channelModel := newPerSecondReferenceFixture(t, true)
	order, err := perSecondReferenceOrder(t, svc, channel, channelModel, func() (int64, error) { return 7_200, nil })
	if err != nil {
		t.Fatal(err)
	}
	// 5 秒输出 × 1 + 8 秒输入 × 2。
	if order.Quantity != 13 || order.UnitPriceMicrocredits != 1_000_000 || order.VideoInputSeconds != 8 || order.VideoInputUnitPriceMicrocredits != 2_000_000 || order.AmountMicrocredits != 21_000_000 {
		t.Fatalf("order = quantity %d unit %d amount %d", order.Quantity, order.UnitPriceMicrocredits, order.AmountMicrocredits)
	}
	if !order.ReferenceVideoBilled || order.ReferenceVideoCount != 1 || order.ReferenceVideoMillis != 7_200 {
		t.Fatalf("reference snapshot = %#v", order)
	}
}

func TestPerSecondReferenceBillingRejectsUnmeasuredReference(t *testing.T) {
	svc, channel, channelModel := newPerSecondReferenceFixture(t, true)
	measureErr := BadAuthRequest("第 1 个参考视频时长无法测量")
	if _, err := perSecondReferenceOrder(t, svc, channel, channelModel, func() (int64, error) { return 0, measureErr }); !errors.Is(err, measureErr) && (err == nil || !strings.Contains(err.Error(), "无法测量")) {
		t.Fatalf("unmeasured reference must be rejected, got %v", err)
	}
}

func TestPerSecondReferenceBillingDisabledChargesGeneratedSecondsOnly(t *testing.T) {
	svc, channel, channelModel := newPerSecondReferenceFixture(t, false)
	order, err := perSecondReferenceOrder(t, svc, channel, channelModel, func() (int64, error) {
		t.Fatal("reference duration must not be measured when reference billing is disabled")
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Quantity != 5 || order.UnitPriceMicrocredits != 1_000_000 || order.AmountMicrocredits != 5_000_000 {
		t.Fatalf("order = quantity %d unit %d amount %d", order.Quantity, order.UnitPriceMicrocredits, order.AmountMicrocredits)
	}
	if order.ReferenceVideoBilled || order.ReferenceVideoCount != 1 || order.ReferenceVideoMillis != 3_000 {
		t.Fatalf("reference snapshot = %#v", order)
	}
}

func TestPerSecondReferenceBillingTaskPathRejectsReferenceOutsideResourceLibrary(t *testing.T) {
	svc, channel, channelModel := newPerSecondReferenceFixture(t, true)
	intent := ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
	input := quoteInput(intent, channelModel.ModelKey)
	input["config"].(map[string]any)["channelId"] = channel.ID
	resolved, err := svc.resolveSystemChannelModelSelection(testGroupAccess(svc), input, "canvas_video", "")
	if err != nil {
		t.Fatal(err)
	}
	// 客户端声明的 durationMs 不能替代后端实测。
	resolved["referenceVideos"] = []any{map[string]any{"url": "https://example.com/reference.mp4", "durationMs": 3000}}
	_, err = svc.taskBillingOrder("quote-user", &model.Task{ID: "video-task", Type: "canvas_video"}, resolved)
	if err == nil || !strings.Contains(err.Error(), "无法测量时长") {
		t.Fatalf("reference outside resource library must be rejected, got %v", err)
	}
}

func TestValidateReferenceVideoTierPrices(t *testing.T) {
	for _, mode := range []string{"per_second", "token"} {
		tier := model.ChannelModelPriceTier{BillingMode: mode, UnitPriceMicrocredits: 1, OutputTokenPriceMicrocredits: 1, Enabled: true, PriceConfigured: true}
		if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err != nil {
			t.Fatalf("free input: %v", err)
		}
		tier.ReferenceVideoUnitPriceMicrocredits = maxChannelModelTokenPriceMicrocredits + 1
		tier.ReferenceVideoOutputTokenPriceMicrocredits = maxChannelModelTokenPriceMicrocredits + 1
		if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err == nil {
			t.Error("out-of-range input accepted")
		}
	}
}

func TestVideoTokenEqualRatesMeasureReferenceBeforeReservation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		billed, cost bool
	}{
		{"sale", true, false}, {"cost", false, true}, {"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, channel, item, _ := newVideoTokenQuoteFixture(t)
			probes := setupUnifiedVideoReference(t, db, "10.000")
			if err := db.Model(&item).Update("reference_video_billing", tc.billed).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-audio").Updates(map[string]any{
				"reference_video_output_token_price_microcredits": 16_000_000, "cost_configured": tc.cost,
				"cost_output_token_price_microcredits": 8_000_000, "cost_reference_video_output_token_price_microcredits": 8_000_000,
			}).Error; err != nil {
				t.Fatal(err)
			}
			intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{1000},
				Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
			if _, err := s.QuoteChannelModel("quote-user", ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: item.ModelKey, Intent: intent}); err != nil {
				t.Fatal(err)
			}
			probes(0)
			input := quoteInput(intent, item.ModelKey)
			input["config"].(map[string]any)["channelId"] = channel.ID
			input["referenceVideos"] = []any{map[string]any{"storageKey": "resource:ref", "durationMs": 1000}}
			task := &model.Task{ID: "same-rate", Type: "canvas_video"}
			order, err := s.taskBillingOrder("quote-user", task, input)
			if err != nil {
				t.Fatal(err)
			}
			probes(1)
			wantReserve, wantCharge := int64(5_702_400), int64(5_184_000)
			if !tc.billed {
				wantReserve, wantCharge = 1_900_800, 1_728_000
			}
			if order.ReservedAmountMicrocredits != wantReserve || order.ReferenceVideoMillis != 10_000 {
				t.Errorf("reference=%dms reserved=%d, want 10000ms and %d", order.ReferenceVideoMillis, order.ReservedAmountMicrocredits, wantReserve)
			}
			order.Status = model.BillingStatusRunning
			billing, _ := videoSettlementFixture(t, *order)
			if err := billing.SettleBilling(order.ID, "provider"); err != nil {
				t.Fatal(err)
			}
			got, err := billing.repo.BillingOrder(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.ActualAmountMicrocredits != wantCharge {
				t.Errorf("charge=%d want=%d", got.ActualAmountMicrocredits, wantCharge)
			}
			if tc.cost {
				cost, err := billingCreditCost(*got)
				if err != nil || cost == nil || *cost != 2_592_000 {
					t.Errorf("wrong cost on %d input tokens: %v", got.CostVideoInputTokens, err)
				}
			}
			t.Setenv("PATH", t.TempDir())
			if _, err := s.taskBillingOrder("quote-user", task, input); err == nil {
				t.Error("accepted unmeasurable reference")
			}
		})
	}
}

func TestReferenceVideoMeasurementUsesOfficialAssetAccess(t *testing.T) {
	s, db, _, _, _ := newVideoTokenQuoteFixture(t)
	probes := setupUnifiedVideoReference(t, db, "7.200")
	if err := db.AutoMigrate(&model.OfficialAsset{}, &model.OfficialAssetImport{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Resource{}).Where("id = ?", "ref").Update("user_id", "publisher").Error; err != nil {
		t.Fatal(err)
	}
	references := []any{map[string]any{"storageKey": "resource:ref", "officialAssetId": "public-asset"}}
	if _, err := s.measureReferenceVideoMillis("quote-user", references); err == nil {
		t.Fatal("unpublished foreign resource accepted")
	}
	probes(0)
	if err := db.Create(&model.OfficialAsset{ID: "public-asset", ResourceID: "ref", MediaType: model.OfficialAssetMediaTypeVideo, Status: model.OfficialAssetStatusPublished}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := s.measureReferenceVideoMillis("quote-user", references)
	if err != nil || got != 7200 {
		t.Fatalf("published reference duration=%d err=%v", got, err)
	}
	probes(1)
}

func TestSplitVideoTokenOrderMeasuresBeforePricing(t *testing.T) {
	svc, db, channel, item, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", item.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", item.ID).Updates(map[string]any{
		"reference_video_output_token_price_microcredits": 32_000_000,
		"cost_configured": true, "cost_output_token_price_microcredits": 8_000_000, "cost_reference_video_output_token_price_microcredits": 12_000_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{1000}, Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
	estimate := estimateTaskBillingTokens(quoteInput(intent, item.ModelKey), "video")
	estimate.ReferenceVideos.Measure = func() (int64, error) { return 10_000, nil }
	order, err := svc.newBillingOrderWithPriceTier("quote-user", "task", "split-token", channel.ID, item.ModelKey, "video", "test", 5, estimate, "", intent)
	if err != nil {
		t.Fatal(err)
	}
	// 实测 10 秒参考 × 21600 Token/秒，生成 5 秒。预留含 10% 余量，成本不含余量。
	if order.VideoInputFormulaTokens != 216000 || order.VideoFormulaTokens != 324000 || order.Quantity != 356400 || order.AmountMicrocredits != 9504000 || order.InputTokenPriceMicrocredits != 32_000_000 || order.OutputTokenPriceMicrocredits != 16_000_000 {
		t.Fatalf("bad price snapshot: %+v", order)
	}
	order.Status = model.BillingStatusSettled
	cost, err := billingCreditCost(*order)
	if err != nil || cost == nil || *cost != 3_456_000 {
		t.Fatalf("bad cost snapshot: %+v %v", order.BillingCostSnapshot, err)
	}
}

func TestPerSecondReferenceQuoteUsesDeclaredDurationsAndBreakdown(t *testing.T) {
	svc, channel, channelModel := newPerSecondReferenceFixture(t, true)
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 2}, ReferenceVideoDurationsMs: []int64{3_000, 4_500},
		Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
	quote, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: intent})
	if err != nil {
		t.Fatal(err)
	}
	want := QuoteReferenceVideo{Count: 2, Billed: true, GeneratedSeconds: 5, ReferenceSeconds: 7.5, BilledSeconds: 8}
	if quote.ReferenceVideo == nil || *quote.ReferenceVideo != want || quote.Quantity != 13 || quote.AmountMicrocredits != 21_000_000 || !quote.Estimated {
		t.Fatalf("quote = %#v reference = %#v", quote, quote.ReferenceVideo)
	}

	intent.ReferenceVideoDurationsMs = nil
	quote, err = svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: intent})
	if err != nil {
		t.Fatal(err)
	}
	if quote.ReferenceVideo == nil || !quote.ReferenceVideo.Estimated || quote.ReferenceVideo.BilledSeconds != 15 || !quote.Estimated {
		t.Fatalf("unknown durations must be estimated: %#v", quote.ReferenceVideo)
	}

	intent.ReferenceVideoDurationsMs = []int64{3_000}
	if _, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: intent}); err == nil {
		t.Fatal("duration count mismatch must be rejected")
	}
}

func TestPerSecondReferenceQuoteFreeOutput(t *testing.T) {
	svc, db, channel, item, _ := newVideoTokenQuoteFixture(t)
	probes := setupUnifiedVideoReference(t, db, "5.100")
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", item.ID).Updates(map[string]any{
		"billing_mode": "per_second", "unit_price_microcredits": 0, "output_token_price_microcredits": 0,
		"reference_video_unit_price_microcredits": 2_000_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&item).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{5000},
		Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
	q, err := svc.QuoteChannelModel("quote-user", ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: item.ModelKey, Intent: intent})
	if err != nil {
		t.Fatal(err)
	}
	probes(0)
	input := quoteInput(intent, item.ModelKey)
	input["config"].(map[string]any)["channelId"] = channel.ID
	input["referenceVideos"] = []any{map[string]any{"storageKey": "resource:ref", "mimeType": "video/mp4", "durationMs": 5000}}
	resolved, err := svc.resolveSystemChannelModelSelection(testGroupAccess(svc), input, "canvas_video", "")
	if err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "video-task", UserID: "quote-user", Type: "canvas_video"}
	order, err := svc.taskBillingOrder(task.UserID, &task, resolved)
	if err != nil {
		t.Fatal(err)
	}
	probes(1)
	if !q.Estimated || q.AmountMicrocredits != 10_000_000 || q.ReferenceVideo == nil || q.ReferenceVideo.Estimated || order.AmountMicrocredits != 12_000_000 {
		t.Fatalf("quote=%+v reserve=%d", q, order.AmountMicrocredits)
	}
}

func TestReferenceVideoQuotePartiallyKnownDurations(t *testing.T) {
	seconds, sc, sm := newPerSecondReferenceFixture(t, true)
	tokens, db, tc, tm, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", tm.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-audio").Update("reference_video_output_token_price_microcredits", 32_000_000).Error; err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		durations []int64
		want      int64
	}{
		{[]int64{20000, 0}, 20},
		{[]int64{0, 3000}, 15},
		{[]int64{0, 0}, 15},
	} {
		intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 2}, ReferenceVideoDurationsMs: tt.durations,
			Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
		q, err := seconds.QuoteChannelModel(testGroupUserID(seconds), ChannelModelQuoteRequest{ChannelID: sc.ID, ModelKey: sm.ModelKey, Intent: intent})
		if err != nil || !q.Estimated || q.ReferenceVideo == nil || !q.ReferenceVideo.Estimated || q.ReferenceVideo.BilledSeconds != tt.want || q.AmountMicrocredits != 5_000_000+tt.want*2_000_000 {
			t.Fatalf("seconds %v quote=%+v err=%v", tt.durations, q, err)
		}
		q, err = tokens.QuoteChannelModel(testGroupUserID(tokens), ChannelModelQuoteRequest{ChannelID: tc.ID, ModelKey: tm.ModelKey, Intent: intent})
		if err != nil || !q.Estimated || q.VideoTokenEstimate == nil || !q.VideoTokenEstimate.ReferenceDurationEstimated || q.VideoTokenEstimate.ReferenceSeconds != float64(tt.want) || q.AmountMicrocredits != 1_900_800+tt.want*23_760*32 {
			t.Fatalf("tokens %v quote=%+v err=%v", tt.durations, q, err)
		}
	}
	for _, invalid := range []int64{-1, 3600001} {
		intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 2}, ReferenceVideoDurationsMs: []int64{invalid, 0}}
		if err := validateQuoteIntent(intent); err == nil {
			t.Fatalf("invalid duration %d accepted", invalid)
		}
	}
}

func TestReferenceQuoteUnbilledDurationIndependentOfCost(t *testing.T) {
	svc, db, channel, item, _ := newVideoTokenQuoteFixture(t)
	for _, configured := range []bool{false, true} {
		if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", item.ID).Updates(map[string]any{
			"billing_mode": "per_second", "unit_price_microcredits": 90_000_000,
			"cost_configured": configured, "cost_unit_price_microcredits": 60_000_000, "cost_reference_video_unit_price_microcredits": 30_000_000,
		}).Error; err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			durations []int64
			seconds   float64
		}{
			{[]int64{0}, 0},
			{[]int64{21_000, 0}, 0},
			{[]int64{8_000}, 8},
			{[]int64{4_000, 3_500}, 7.5},
		} {
			intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": len(tc.durations)}, ReferenceVideoDurationsMs: tc.durations,
				Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
			q, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: item.ModelKey, Intent: intent})
			if err != nil {
				t.Fatal(err)
			}
			want := QuoteReferenceVideo{Count: len(tc.durations), GeneratedSeconds: 5, ReferenceSeconds: tc.seconds}
			if q.ReferenceVideo == nil || *q.ReferenceVideo != want || q.Estimated || q.Quantity != 5 || q.AmountMicrocredits != 450_000_000 {
				t.Errorf("cost=%v durations=%v quote=%+v reference=%+v", configured, tc.durations, q, q.ReferenceVideo)
			}
		}
	}
}

func TestReferenceQuoteReportsUnbilledReferences(t *testing.T) {
	svc, channel, channelModel := newPerSecondReferenceFixture(t, false)
	intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{8_000},
		Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
	quote, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: intent})
	if err != nil {
		t.Fatal(err)
	}
	want := QuoteReferenceVideo{Count: 1, GeneratedSeconds: 5, ReferenceSeconds: 8}
	if quote.ReferenceVideo == nil || *quote.ReferenceVideo != want || quote.Quantity != 5 || quote.AmountMicrocredits != 5_000_000 {
		t.Fatalf("quote = %#v reference = %#v", quote, quote.ReferenceVideo)
	}
}

// 输入 10 秒、输出 5 秒。与前端目录回归共用同一组金额，精确到微积分。
func TestCatalogVideoSecondRatesMatchQuote(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		input, output, bps    int64
		enabled               bool
		inputRate, outputRate string
		want                  int64
	}{
		{"half", 54_000_001, 90_000_001, 5000, true, "270000005000", "450000005000", 495_000_008},
		{"tiny", 1, 1, 5000, true, "5000", "5000", 8},
		{"fraction", 123456, 555555, 12345, true, "1524064320", "6858326475", 4_953_228},
		{"double", 54_000_000, 90_000_000, 20000, true, "1080000000000", "1800000000000", 1_980_000_000},
		{"free-input", 0, 90_000_001, 5000, true, "0", "450000005000", 225_000_003},
		{"disabled", 54_000_001, 90_000_001, 5000, false, "0", "450000005000", 225_000_003},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db, ch, item, _ := newVideoTokenQuoteFixture(t)
			policy := defaultCreditPolicy()
			policy.DefaultMultiplierBPS = tc.bps
			if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: creditPolicySettingKey, ValueJSON: mustJSON(policy)}); err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&item).Update("reference_video_billing", tc.enabled).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", item.ID).Updates(map[string]any{
				"billing_mode": "per_second", "unit_price_microcredits": tc.output, "reference_video_unit_price_microcredits": tc.input, "output_token_price_microcredits": 0,
			}).Error; err != nil {
				t.Fatal(err)
			}
			access, err := svc.userGroupAccess("quote-user")
			if err != nil {
				t.Fatal(err)
			}
			channels, err := svc.publicSystemChannelCatalog(access, nil)
			if err != nil || len(channels) != 1 || len(channels[0].Models) != 1 || len(channels[0].Models[0].PriceTiers) == 0 {
				t.Fatalf("expected published video tiers, err=%v", err)
			}
			for _, tier := range channels[0].Models[0].PriceTiers {
				payload := mustJSON(tier)
				var public struct {
					Rates map[string]string `json:"videoSecondRates"`
				}
				if err := json.Unmarshal([]byte(payload), &public); err != nil {
					t.Fatal(err)
				}
				if len(public.Rates) != 2 || public.Rates["input"] != tc.inputRate || public.Rates["output"] != tc.outputRate {
					t.Errorf("expected rates %s/%s, got %v", tc.inputRate, tc.outputRate, public.Rates)
				}
				if strings.Contains(strings.ToLower(payload), "multiplier") || strings.Contains(strings.ToLower(payload), "cost") {
					t.Fatal("private pricing in public catalog")
				}
			}
			intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{10000}, Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
			q, err := svc.QuoteChannelModel("quote-user", ChannelModelQuoteRequest{ChannelID: ch.ID, ModelKey: item.ModelKey, Intent: intent})
			if err != nil {
				t.Fatal(err)
			}
			order, err := perSecondReferenceOrder(t, svc, ch, item, func() (int64, error) { return 10000, nil })
			if err != nil {
				t.Fatal(err)
			}
			if q.AmountMicrocredits != tc.want || order.AmountMicrocredits != tc.want {
				t.Fatalf("quote=%d reserve=%d want=%d", q.AmountMicrocredits, order.AmountMicrocredits, tc.want)
			}
		})
	}
}

func TestCatalogPublishesReferenceVideoBilling(t *testing.T) {
	svc, db, _, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", channelModel.ID).Update("reference_video_output_token_price_microcredits", 32_000_000).Error; err != nil {
		t.Fatal(err)
	}
	item, err := svc.repo.ChannelModelByKey(channelModel.ChannelID, channelModel.ModelKey)
	if err != nil {
		t.Fatal(err)
	}
	public, err := svc.sanitizeChannelModel(item)
	if err != nil {
		t.Fatal(err)
	}
	if !public.ReferenceVideoBilling || len(public.PriceTiers) == 0 || public.PriceTiers[0].ReferenceVideoOutputTokenPriceMicrocredits != 32_000_000 {
		t.Fatalf("catalog model = %#v", public)
	}
	item.ReferenceVideoBilling = false
	if public, err = svc.sanitizeChannelModel(item); err != nil || public.ReferenceVideoBilling || public.PriceTiers[0].ReferenceVideoOutputTokenPriceMicrocredits != 0 {
		t.Fatalf("disabled switch must hide reference prices: %#v %v", public, err)
	}
}

func TestVideoInputCostAndProfit(t *testing.T) {
	for _, tc := range []struct {
		mode             string
		billed, provider bool
		want             int64
	}{
		{"per_second", true, false, 9_200_000}, {"per_second", false, false, 9_200_000},
		{"token", true, false, 4_536_000}, {"token", true, true, 3_600_000}, {"token", false, false, 4_536_000},
		{"token", false, true, 3_600_000},
	} {
		tier := &model.ChannelModelPriceTier{BillingMode: tc.mode, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400_000, ReferenceVideoUnitPriceMicrocredits: 900_000, OutputTokenPriceMicrocredits: 6_000_000, ReferenceVideoOutputTokenPriceMicrocredits: 12_000_000}}
		order := model.BillingOrder{Capability: "video", Status: model.BillingStatusSettled, ReferenceVideoBilled: tc.billed, UsageAvailable: tc.provider, InputTokens: 200_000, OutputTokens: 200_000}
		if tc.billed && tc.mode == "token" {
			order.VideoInputFormulaTokens = 324_000
		}
		snapshotCreditCost(&order, tier, 5, tokenBillingEstimate{ReferenceVideos: referenceVideoUsage{Count: 1, RecordedMillis: 7_200}, Video: &VideoTokenEstimate{FormulaTokens: 432_000, InputFormulaTokens: 324_000}})
		cost, err := billingCreditCost(order)
		if err != nil || cost == nil || *cost != tc.want {
			t.Fatalf("%+v: cost %v error %v", tc, cost, err)
		}
		var f AnalyticsFinance
		f.add(analyticsFinancialRecord{Revenue: 10_000_000, Cost: cost})
		if f.ProfitMicrocredits == nil || *f.ProfitMicrocredits != 10_000_000-tc.want {
			t.Fatalf("profit: %+v", f)
		}
	}
}

// 视频处理的源视频在 referenceVideos 里，但不是参考素材：开关开启也不能按参考视频再计一次秒数。
func TestVideoProcessingSourceIsNotReferenceVideo(t *testing.T) {
	input := map[string]any{
		"config":          map[string]any{"videoSeconds": 8, "size": "1280x720"},
		"referenceVideos": []any{map[string]any{"storageKey": "resource:source", "durationMs": 8_000}},
		"metadata":        map[string]any{videoProcessingMetadataKey: true},
	}
	if usage := referenceVideoUsageFromInput(input); usage.Count != 0 || usage.RecordedMillis != 0 {
		t.Fatalf("processing source counted as reference video: %#v", usage)
	}
	estimate := estimateTaskBillingTokens(input, "video")
	if estimate.Err != nil {
		t.Fatal(estimate.Err)
	}
	order := model.BillingOrder{Capability: "video", BillingMode: "token", Status: model.BillingStatusSettled}
	tier := &model.ChannelModelPriceTier{BillingMode: "token", CostPricing: model.CreditCostPricing{Configured: true, ReferenceVideoOutputTokenPriceMicrocredits: 12_000_000, OutputTokenPriceMicrocredits: 6_000_000}}
	snapshotCreditCost(&order, tier, 8, estimate)
	cost, err := billingCreditCost(order)
	if err != nil || cost == nil {
		t.Fatalf("missing cost: %v", err)
	}
	if order.CostVideoInputFormulaTokens != 0 || order.CostVideoFormulaTokens != 172800 || *cost != 1_036_800 || estimate.OutputTokens != 190080 {
		t.Fatalf("processing input=%d total=%d cost=%d reserved=%d", order.CostVideoInputFormulaTokens, order.CostVideoFormulaTokens, *cost, estimate.OutputTokens)
	}
	delete(input, "metadata")
	ordinary := estimateTaskBillingTokens(input, "video")
	if ordinary.Err != nil || ordinary.Video.InputFormulaTokens != 172800 {
		t.Fatalf("regular video estimate=%+v", ordinary)
	}
	if usage := referenceVideoUsageFromInput(input); usage.Count != 1 || usage.RecordedMillis != 8_000 || !usage.RecordedKnown {
		t.Fatalf("generation reference video = %#v", usage)
	}
}

// 按次计费与时长无关：报价不返回“生成 N 秒 + 参考视频 M 秒”的构成。
func TestFixedRequestQuoteHasNoReferenceBreakdown(t *testing.T) {
	order := &model.BillingOrder{Capability: "video", BillingMode: "fixed_request", Quantity: 1}
	estimate := tokenBillingEstimate{ReferenceVideos: referenceVideoUsage{Count: 1, RecordedMillis: 8_000, RecordedKnown: true}}
	if detail := quoteReferenceVideo(order, estimate); detail != nil {
		t.Fatalf("fixed request quote must not describe seconds: %#v", detail)
	}
}

// Token 订单的参考视频时长未知时公式按 15 秒预估；预估值不写进账单快照，流水只记个数。
func TestTokenReferenceSnapshotSkipsEstimatedDuration(t *testing.T) {
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", channelModel.ID).Update("reference_video_output_token_price_microcredits", 32_000_000).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		durations []int64
		want      int64
	}{{nil, 0}, {[]int64{8_000}, 8_000}} {
		intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: tc.durations, Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
		estimate := estimateTaskBillingTokens(quoteInput(intent, channelModel.ModelKey), "video")
		order, err := svc.newBillingOrderWithPriceTier("quote-user", "task", "reference-token", channel.ID, channelModel.ModelKey, "video", "test", 5, estimate, "", intent)
		if err != nil {
			t.Fatal(err)
		}
		if !order.ReferenceVideoBilled || order.ReferenceVideoMillis != tc.want {
			t.Fatalf("durations %v: billed=%v millis=%d, want %d", tc.durations, order.ReferenceVideoBilled, order.ReferenceVideoMillis, tc.want)
		}
	}
}
