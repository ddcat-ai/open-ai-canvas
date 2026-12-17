package imagebilling

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestImageTokenPricingUnmarshalRejectsMissingCoreAndNullCached(t *testing.T) {
	var parsed model.ImageTokenPricing
	valid := `{"textInputPriceMicrocredits":5000000,"imageInputPriceMicrocredits":8000000,"textOutputPriceMicrocredits":10000000,"imageOutputPriceMicrocredits":30000000}`
	if err := json.Unmarshal([]byte(valid), &parsed); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if parsed.CachedTextInputPriceMicrocredits != 0 || parsed.CachedImageInputPriceMicrocredits != 0 {
		t.Fatalf("expected omitted cached fields to default to 0: %#v", parsed)
	}
	for _, bad := range []string{
		`{"textInputPriceMicrocredits":5,"imageInputPriceMicrocredits":8,"imageOutputPriceMicrocredits":30}`,
		`{"textInputPriceMicrocredits":null,"imageInputPriceMicrocredits":8,"textOutputPriceMicrocredits":10,"imageOutputPriceMicrocredits":30}`,
		`{"textInputPriceMicrocredits":5,"imageInputPriceMicrocredits":8,"textOutputPriceMicrocredits":10,"imageOutputPriceMicrocredits":30,"cachedTextInputPriceMicrocredits":null}`,
		`{"textInputPriceMicrocredits":5,"imageInputPriceMicrocredits":8,"textOutputPriceMicrocredits":10,"imageOutputPriceMicrocredits":30,"cachedImageInputPriceMicrocredits":null}`,
	} {
		var dst model.ImageTokenPricing
		if err := json.Unmarshal([]byte(bad), &dst); err == nil {
			t.Fatalf("expected error for %s, got %#v", bad, dst)
		}
	}
}

func TestValidateAndMapImageTokenPricing(t *testing.T) {
	if ValidateTokenPricing(nil) == nil {
		t.Fatal("nil pricing accepted")
	}
	if IsZeroTokenPricing(nil) {
		t.Fatal("nil pricing reported as zero")
	}
	zero := &model.ImageTokenPricing{}
	if err := ValidateTokenPricing(zero); err != nil || !IsZeroTokenPricing(zero) {
		t.Fatalf("zero pricing invalid: err=%v zero=%v", err, IsZeroTokenPricing(zero))
	}
	if ValidateTokenPricing(&model.ImageTokenPricing{TextInputPriceMicrocredits: -1}) == nil {
		t.Fatal("negative price accepted")
	}
	if ValidateTokenPricing(&model.ImageTokenPricing{ImageOutputPriceMicrocredits: MaxTokenPriceMicrocredits + 1}) == nil {
		t.Fatal("oversized price accepted")
	}
	base := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:        5_000_000,
		ImageInputPriceMicrocredits:       8_000_000,
		TextOutputPriceMicrocredits:       10_000_000,
		ImageOutputPriceMicrocredits:      30_000_000,
		CachedTextInputPriceMicrocredits:  1_250_000,
		CachedImageInputPriceMicrocredits: 2_000_000,
	}
	mapped, err := MapTokenPrices(base, func(v int64) (int64, error) { return v * 7, nil })
	if err != nil {
		t.Fatal(err)
	}
	if mapped.TextInputPriceMicrocredits != 35_000_000 || mapped.ImageOutputPriceMicrocredits != 210_000_000 || mapped.CachedImageInputPriceMicrocredits != 14_000_000 {
		t.Fatalf("mapped=%#v", mapped)
	}
}

func TestTokenAmountAndReserveExactArithmetic(t *testing.T) {
	pricing := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:        5_000_000,
		ImageInputPriceMicrocredits:       8_000_000,
		TextOutputPriceMicrocredits:       10_000_000,
		ImageOutputPriceMicrocredits:      30_000_000,
		CachedTextInputPriceMicrocredits:  1_250_000,
		CachedImageInputPriceMicrocredits: 2_000_000,
	}
	// OpenAI example: 100 text in (40 cached, 60 uncached), 200 image in (50 cached, 150 uncached), 209 text out, 272 image out.
	// Uncached text: 60 * 5 = 300; cached text: 40 * 1.25 = 50;
	// Uncached img in: 150 * 8 = 1200; cached img in: 50 * 2 = 100;
	// Text out: 209 * 10 = 2090; img out: 272 * 30 = 8160;
	// Total = 11,900 microcredits at 1.0x multiplier.
	usage := &model.ImageTokenUsage{
		TextInputTokens:        100,
		ImageInputTokens:       200,
		TextOutputTokens:       209,
		ImageOutputTokens:      272,
		CachedTextInputTokens:  40,
		CachedImageInputTokens: 50,
		InputDetailsExplicit:   true,
		OutputDetailsExplicit:  true,
	}
	got, err := TokenAmount(pricing, usage, 1, 10_000)
	if err != nil || got != 11_900 {
		t.Fatalf("TokenAmount() = %d, err=%v; want 11900", got, err)
	}
	// Ceiling rounding at 1.5x (15000 bps) -> 17850; 1 token of cached text (1.25) -> ceil(1.25) = 2.
	ceilGot, err := TokenAmount(pricing, &model.ImageTokenUsage{
		TextInputTokens:       1,
		CachedTextInputTokens: 1,
		ImageOutputTokens:     1,
		InputDetailsExplicit:  true,
		OutputDetailsExplicit: true,
	}, 0, 10_000)
	if err != nil || ceilGot != 32 {
		t.Fatalf("TokenAmount ceil = %d, err=%v; want 32", ceilGot, err)
	}
	// Reserve never assumes cache hits.
	reserved, err := ReserveTokenAmount(pricing, 100, 200, 209, 272, 10_000)
	// 100*5 + 200*8 + 209*10 + 272*30 = 500 + 1600 + 2090 + 8160 = 12350
	if err != nil || reserved != 12_350 {
		t.Fatalf("ReserveTokenAmount() = %d, err=%v; want 12350", reserved, err)
	}
}

func TestTokenAmountRejectsAmbiguousAndInvalidUsage(t *testing.T) {
	pricing := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:        5_000_000,
		ImageInputPriceMicrocredits:       8_000_000,
		TextOutputPriceMicrocredits:       10_000_000,
		ImageOutputPriceMicrocredits:      30_000_000,
		CachedTextInputPriceMicrocredits:  1_250_000,
		CachedImageInputPriceMicrocredits: 2_000_000,
	}
	// Missing input details with reference images and differing text/image input rates.
	if _, err := TokenAmount(pricing, &model.ImageTokenUsage{TextInputTokens: 500, ImageOutputTokens: 272, InputDetailsExplicit: false}, 1, 10_000); err == nil {
		t.Fatal("expected error when input details omitted for edit with differing input rates")
	}
	// Allowed when no reference images were sent.
	if _, err := TokenAmount(pricing, &model.ImageTokenUsage{TextInputTokens: 500, ImageOutputTokens: 272, InputDetailsExplicit: false}, 0, 10_000); err != nil {
		t.Fatalf("unexpected error without input images: %v", err)
	}
	// Zero output rejected.
	if _, err := TokenAmount(pricing, &model.ImageTokenUsage{TextInputTokens: 50, InputDetailsExplicit: true}, 0, 10_000); err == nil {
		t.Fatal("expected error for zero output tokens")
	}
	// Cached exceeds input.
	if _, err := TokenAmount(pricing, &model.ImageTokenUsage{TextInputTokens: 10, CachedTextInputTokens: 11, ImageOutputTokens: 100, InputDetailsExplicit: true}, 0, 10_000); err == nil {
		t.Fatal("expected error for cached > input")
	}
	// Unassigned flat cached rejected when rates differ.
	if _, err := TokenAmount(pricing, &model.ImageTokenUsage{TextInputTokens: 100, ImageInputTokens: 100, CachedTokensUnassigned: 50, ImageOutputTokens: 100, InputDetailsExplicit: true}, 1, 10_000); err == nil {
		t.Fatal("expected error for unassigned cached tokens with differing rates")
	}
	// Unassigned flat cached allowed when text and image input/cached rates match.
	equal := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:        5_000_000,
		ImageInputPriceMicrocredits:       5_000_000,
		TextOutputPriceMicrocredits:       10_000_000,
		ImageOutputPriceMicrocredits:      30_000_000,
		CachedTextInputPriceMicrocredits:  1_000_000,
		CachedImageInputPriceMicrocredits: 1_000_000,
	}
	got, err := TokenAmount(equal, &model.ImageTokenUsage{TextInputTokens: 100, ImageInputTokens: 100, CachedTokensUnassigned: 50, ImageOutputTokens: 100, InputDetailsExplicit: true}, 1, 10_000)
	// (150*5 + 50*1 + 100*30) = 750 + 50 + 3000 = 3800
	if err != nil || got != 3_800 {
		t.Fatalf("equal rate unassigned cached = %d, err=%v; want 3800", got, err)
	}
}
