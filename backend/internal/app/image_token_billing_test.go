package app

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func openAIImageTokenPricingFixture() *model.ImageTokenPricing {
	return &model.ImageTokenPricing{
		TextInputPriceMicrocredits:        5_000_000,
		ImageInputPriceMicrocredits:       8_000_000,
		TextOutputPriceMicrocredits:       10_000_000,
		ImageOutputPriceMicrocredits:      30_000_000,
		CachedTextInputPriceMicrocredits:  1_250_000,
		CachedImageInputPriceMicrocredits: 2_000_000,
	}
}

func TestImageTokenBillingProtocolAllowlistAndValidation(t *testing.T) {
	pricing := openAIImageTokenPricingFixture()
	tier := model.ChannelModelPriceTier{Enabled: true, PriceConfigured: true, BillingMode: "token", ImageTokenPricing: pricing}
	if !ValidatePriceTierPrice(&tier, "image", model.ChannelInterfaceOpenAIImage) {
		t.Fatal("openai-image token tier should be valid")
	}
	for _, disallowed := range []model.ChannelInterfaceType{
		model.ChannelInterfaceGeminiImage,
		model.ChannelInterfaceVolcengineArkImage,
		model.ChannelInterfaceGrokImage,
	} {
		if ValidatePriceTierPrice(&tier, "image", disallowed) {
			t.Fatalf("protocol %q must not allow image token billing", disallowed)
		}
		if validateChannelModelTierPricing("image", disallowed, "token", ChannelModelPriceTierRequest{ImageTokenPricing: pricing}) == nil {
			t.Fatalf("protocol %q tier validation must fail", disallowed)
		}
	}
	if validateChannelModelTierPricing("image", model.ChannelInterfaceOpenAIImage, "token", ChannelModelPriceTierRequest{}) == nil {
		t.Fatal("missing imageTokenPricing accepted")
	}
	if validateChannelModelTierPricing("image", model.ChannelInterfaceOpenAIImage, "token", ChannelModelPriceTierRequest{ImageTokenPricing: pricing, OutputTokenPriceMicrocredits: 100}) == nil {
		t.Fatal("non-zero scalar token price accepted alongside imageTokenPricing")
	}
	if validateChannelModelTierPricing("image", model.ChannelInterfaceOpenAIImage, "fixed_request", ChannelModelPriceTierRequest{ImageTokenPricing: pricing}) == nil {
		t.Fatal("imageTokenPricing accepted on fixed_request tier")
	}
	if validateChannelModelTierPricing("text", model.ChannelInterfaceChatCompletion, "token", ChannelModelPriceTierRequest{ImageTokenPricing: pricing}) == nil {
		t.Fatal("imageTokenPricing accepted on text tier")
	}
	if err := applyChannelModelTierPrices(&tier, "image", model.ChannelInterfaceOpenAIImage, false, map[string]*int64{}); err == nil {
		t.Fatal("scalar repricing should reject image token tier")
	}
	if fields := batchRequiredAmounts("image", "token", false); len(fields) != 1 || fields[0] != "imageTokenPricing" {
		t.Fatalf("batchRequiredAmounts = %v", fields)
	}
}

func TestEstimateImageTokensIgnoresBase64PayloadAndScales(t *testing.T) {
	hugeBase64 := "data:image/png;base64," + strings.Repeat("A", 2_000_000)
	est := estimateTaskBillingTokens(map[string]any{
		"mode":   "image",
		"prompt": "A red apple on a wooden table",
		"config": map[string]any{"quality": "high", "size": "1536x1024", "count": "2"},
		"referenceImages": []any{
			map[string]any{"dataUrl": hugeBase64},
			map[string]any{"dataUrl": hugeBase64},
		},
		"mask": map[string]any{"dataUrl": hugeBase64},
	}, "image")
	if est.Err != nil || est.Image == nil {
		t.Fatalf("estimate failed: %#v", est)
	}
	if est.Image.TextInputTokens > 100 {
		t.Fatalf("base64 data leaked into text token estimate: %d", est.Image.TextInputTokens)
	}
	if est.Image.InputImages != 3 || est.Image.ImageInputTokens != 3*1024 {
		t.Fatalf("unexpected image input estimate: %#v", est.Image)
	}
	// high=4160, 1536x1024 -> 150% = 6240 per image, count=2 -> 12480.
	if est.Image.OutputImages != 2 || est.Image.ImageOutputTokens != 12480 || est.Image.TextOutputTokens != 512 {
		t.Fatalf("unexpected output estimate: %#v", est.Image)
	}

	low := estimateTaskBillingTokens(map[string]any{
		"mode":   "image",
		"prompt": "",
		"config": map[string]any{"quality": "low", "size": "1024x1024"},
	}, "image")
	if low.Err != nil || low.Image.ImageOutputTokens != 1024 || low.Image.TextInputTokens != defaultImagePromptBaselineTokens {
		t.Fatalf("unexpected low estimate: %#v", low.Image)
	}

	gif := estimateTaskBillingTokens(map[string]any{
		"mode":   "image",
		"prompt": "spin",
		"config": map[string]any{"quality": "low", "size": "1024x1024", "outputFormat": "gif"},
	}, "image")
	if gif.Err != nil || gif.Image.ImageOutputTokens != 1024*9 {
		t.Fatalf("unexpected gif estimate: %#v", gif.Image)
	}
}

func TestImageProxyRequestParsesMultipartWithoutCountingRawBytes(t *testing.T) {
	buf := &bytes.Buffer{}
	writer := multipart.NewWriter(buf)
	_ = writer.WriteField("model", "gpt-image-2.6-sunburst")
	_ = writer.WriteField("prompt", "Make it sunset")
	_ = writer.WriteField("quality", "medium")
	_ = writer.WriteField("size", "1024x1024")
	_ = writer.WriteField("n", "1")
	part, _ := writer.CreateFormFile("image", "source.png")
	_, _ = part.Write(bytes.Repeat([]byte{0x89, 0x50, 0x4e, 0x47}, 200_000))
	_ = writer.Close()

	intent, hasIntent, est, err := imageProxyRequest(writer.FormDataContentType(), buf.Bytes())
	if err != nil || !hasIntent || est.Err != nil || est.Image == nil {
		t.Fatalf("imageProxyRequest failed: intent=%#v has=%v est=%#v err=%v", intent, hasIntent, est, err)
	}
	if intent.Operation != "image_to_image" || intent.Inputs["image"] != 1 {
		t.Fatalf("unexpected intent: %#v", intent)
	}
	if est.Image.TextInputTokens > 100 || est.Image.ImageInputTokens != 1024 || est.Image.ImageOutputTokens != 1600 {
		t.Fatalf("unexpected multipart estimate: %#v", est.Image)
	}
}

func TestEnrichAPICallLogParsesOpenAIImageUsageStrictly(t *testing.T) {
	svc := &Service{}
	full := model.ApiCallLog{Capability: "image", Status: model.ApiCallStatusSucceeded}
	svc.EnrichAPICallLog(&full, []byte(`{"data":[{"b64_json":"abc"}],"usage":{"input_tokens":50,"input_tokens_details":{"text_tokens":10,"image_tokens":40},"output_tokens":481,"output_tokens_details":{"text_tokens":209,"image_tokens":272},"total_tokens":531}}`))
	if !full.UsageAvailable || full.ImageTokenUsage == nil {
		t.Fatalf("expected full usage parsed: %#v", full)
	}
	u := full.ImageTokenUsage
	if u.TextInputTokens != 10 || u.ImageInputTokens != 40 || u.TextOutputTokens != 209 || u.ImageOutputTokens != 272 || !u.InputDetailsExplicit || !u.OutputDetailsExplicit {
		t.Fatalf("unexpected breakdown: %#v", u)
	}
	if full.InputTokens != 50 || full.OutputTokens != 481 || full.CachedTokens != 0 {
		t.Fatalf("unexpected totals: in=%d out=%d cached=%d", full.InputTokens, full.OutputTokens, full.CachedTokens)
	}

	legacy := model.ApiCallLog{Capability: "image", Status: model.ApiCallStatusSucceeded}
	svc.EnrichAPICallLog(&legacy, []byte(`{"data":[{"b64_json":"abc"}],"usage":{"input_tokens":20,"input_tokens_details":{"text_tokens":20,"image_tokens":0},"output_tokens":1056,"total_tokens":1076}}`))
	if !legacy.UsageAvailable || legacy.ImageTokenUsage == nil || legacy.ImageTokenUsage.ImageOutputTokens != 1056 || legacy.ImageTokenUsage.OutputDetailsExplicit {
		t.Fatalf("unexpected legacy breakdown: %#v", legacy.ImageTokenUsage)
	}

	cached := model.ApiCallLog{Capability: "image", Status: model.ApiCallStatusSucceeded}
	svc.EnrichAPICallLog(&cached, []byte(`{"usage":{"input_tokens":100,"input_tokens_details":{"text_tokens":40,"image_tokens":60},"output_tokens":272,"cached_tokens":30,"cached_tokens_details":{"cached_text_tokens":10,"cached_image_tokens":20}}}`))
	if !cached.UsageAvailable || cached.ImageTokenUsage.CachedTextInputTokens != 10 || cached.ImageTokenUsage.CachedImageInputTokens != 20 || cached.CachedTokens != 30 {
		t.Fatalf("unexpected cached breakdown: %#v (cached=%d)", cached.ImageTokenUsage, cached.CachedTokens)
	}

	ambiguousCached := model.ApiCallLog{Capability: "image", Status: model.ApiCallStatusSucceeded}
	svc.EnrichAPICallLog(&ambiguousCached, []byte(`{"usage":{"input_tokens":100,"input_tokens_details":{"text_tokens":40,"image_tokens":60},"output_tokens":272,"cached_tokens":30}}`))
	if !ambiguousCached.UsageAvailable || ambiguousCached.ImageTokenUsage.CachedTokensUnassigned != 30 {
		t.Fatalf("expected unassigned cached tokens: %#v", ambiguousCached.ImageTokenUsage)
	}

	for _, invalid := range []string{
		`{"usage":{"input_tokens":50,"input_tokens_details":{"text_tokens":10,"image_tokens":39},"output_tokens":272}}`,
		`{"usage":{"input_tokens":50,"output_tokens":272,"total_tokens":300}}`,
		`{"usage":{"input_tokens":50,"output_tokens":272,"output_tokens_details":{"text_tokens":10,"image_tokens":200}}}`,
		`{"usage":{"input_tokens":50,"output_tokens":272.5}}`,
		`{"usage":{"input_tokens":-1,"output_tokens":272}}`,
		`{"usage":{"input_images":1,"generated_images":1}}`,
	} {
		entry := model.ApiCallLog{Capability: "image", Status: model.ApiCallStatusSucceeded}
		svc.EnrichAPICallLog(&entry, []byte(invalid))
		if entry.UsageAvailable || entry.ImageTokenUsage != nil {
			t.Fatalf("expected invalid/non-token usage ignored for %s, got %#v", invalid, entry)
		}
	}
}

func TestImageTokenBillingOrderCurrencySnapshotAndPrivateCost(t *testing.T) {
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:" + newID() + "?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ModelChannel{}, &model.ChannelModel{}, &model.ChannelModelPriceTier{}, &model.User{}, &model.UserGroup{}, &model.UserGroupChannel{}, &model.SystemSetting{}, &model.BillingOrder{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	ensureTestUsers(t, db, "tok-user")
	s := &Service{repo: repository.New(db), dataDir: t.TempDir()}
	if err := db.Create(&model.ModelChannel{ID: "oai-ch", Name: "OpenAI", Scope: model.ChannelScopeSystem, Enabled: true, ModelsJSON: `[]`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "oai-cm", ChannelID: "oai-ch", ModelKey: "gpt-image-2.6-sunburst", ProviderModelKey: "gpt-image-2.6-sunburst", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, Enabled: true, PriceConfigured: true, PriceCurrency: "credits"}).Error; err != nil {
		t.Fatal(err)
	}
	sale := openAIImageTokenPricingFixture()
	costPricing := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:   2_000_000,
		ImageInputPriceMicrocredits:  4_000_000,
		TextOutputPriceMicrocredits:  5_000_000,
		ImageOutputPriceMicrocredits: 15_000_000,
	}
	tier := model.ChannelModelPriceTier{
		ID: "oai-tier", ChannelModelID: "oai-cm", SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*",
		ProviderModelKey: "gpt-image-2.6-sunburst", BillingMode: "token", ImageTokenPricing: sale,
		CostPricing:     model.CreditCostPricing{Configured: true, ImageTokenPricing: costPricing},
		PriceConfigured: true, Enabled: true, PriceVersion: 1,
	}
	if err := db.Create(&tier).Error; err != nil {
		t.Fatal(err)
	}

	input := map[string]any{"mode": "image", "prompt": "cat", "config": map[string]any{"quality": "low", "size": "1024x1024"}, "referenceImages": []any{map[string]any{"dataUrl": "data:image/png;base64," + strings.Repeat("Z", 100_000)}}}
	est := estimateTaskBillingTokens(input, "image")
	order, err := s.newBillingOrderWithPriceTier("tok-user", "task-1", "idem-1", "oai-ch", "gpt-image-2.6-sunburst", "image", "image_to_image", 1, est, tier.ID)
	if err != nil {
		t.Fatal(err)
	}
	if order.ImageTokenPricing == nil || order.ImageInputImages != 1 || order.ImageMaxOutputImages != 1 || order.AmountMicrocredits <= 0 {
		t.Fatalf("unexpected order: %#v", order)
	}
	// Quote includes ImageTokenEstimate and matches order amount.
	quote := quoteFromOrder("", order, est)
	if !quote.Estimated || quote.ImageTokenEstimate == nil || quote.AmountMicrocredits != order.AmountMicrocredits {
		t.Fatalf("unexpected quote: %#v", quote)
	}
	hashBefore := cloudAgentQuoteHash(order)
	orderCopy := *order
	changedPricing := *order.ImageTokenPricing
	changedPricing.ImageOutputPriceMicrocredits += 1
	orderCopy.ImageTokenPricing = &changedPricing
	if hashBefore == cloudAgentQuoteHash(&orderCopy) {
		t.Fatal("cloudAgentQuoteHash ignored ImageTokenPricing mutation")
	}

	// Internal cost snapshot ignores sale multiplier and is omitted from JSON.
	order.Status = model.BillingStatusSettled
	order.UsageAvailable = true
	order.MultiplierBasisPoints = 20_000
	order.ImageTokenUsage = &model.ImageTokenUsage{TextInputTokens: 100, ImageInputTokens: 1000, TextOutputTokens: 200, ImageOutputTokens: 1000, InputDetailsExplicit: true, OutputDetailsExplicit: true}
	cost, err := billingCreditCost(*order)
	// 100*2 + 1000*4 + 200*5 + 1000*15 = 200 + 4000 + 1000 + 15000 = 20200
	if err != nil || cost == nil || *cost != 20_200 {
		t.Fatalf("cost=%v err=%v; want 20200", cost, err)
	}
	raw, err := json.Marshal(order)
	if err != nil {
		t.Fatal(err)
	}
	var public map[string]any
	_ = json.Unmarshal(raw, &public)
	if public["costPricing"] != nil || public["costImageTokenPricing"] != nil {
		t.Fatalf("internal cost exposed: %s", string(raw))
	}
}
