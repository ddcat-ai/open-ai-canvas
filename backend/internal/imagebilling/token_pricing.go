package imagebilling

import (
	"errors"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const MaxTokenPriceMicrocredits int64 = 1_000_000_000_000

func ValidateTokenPricing(p *model.ImageTokenPricing) error {
	if p == nil {
		return errors.New("图片 Token 价格必须包含有效的文本与图片输入输出单价")
	}
	for _, price := range []int64{
		p.TextInputPriceMicrocredits,
		p.ImageInputPriceMicrocredits,
		p.TextOutputPriceMicrocredits,
		p.ImageOutputPriceMicrocredits,
		p.CachedTextInputPriceMicrocredits,
		p.CachedImageInputPriceMicrocredits,
	} {
		if price < 0 || price > MaxTokenPriceMicrocredits {
			return errors.New("图片 Token 每百万用量价格必须在 0 到 1,000,000 之间")
		}
	}
	return nil
}

func IsZeroTokenPricing(p *model.ImageTokenPricing) bool {
	if p == nil {
		return false
	}
	return p.TextInputPriceMicrocredits == 0 &&
		p.ImageInputPriceMicrocredits == 0 &&
		p.TextOutputPriceMicrocredits == 0 &&
		p.ImageOutputPriceMicrocredits == 0 &&
		p.CachedTextInputPriceMicrocredits == 0 &&
		p.CachedImageInputPriceMicrocredits == 0
}

func MapTokenPrices(p *model.ImageTokenPricing, convert func(int64) (int64, error)) (*model.ImageTokenPricing, error) {
	if err := ValidateTokenPricing(p); err != nil {
		return nil, err
	}
	result := *p
	for _, pair := range []struct {
		source int64
		target *int64
	}{
		{p.TextInputPriceMicrocredits, &result.TextInputPriceMicrocredits},
		{p.ImageInputPriceMicrocredits, &result.ImageInputPriceMicrocredits},
		{p.TextOutputPriceMicrocredits, &result.TextOutputPriceMicrocredits},
		{p.ImageOutputPriceMicrocredits, &result.ImageOutputPriceMicrocredits},
		{p.CachedTextInputPriceMicrocredits, &result.CachedTextInputPriceMicrocredits},
		{p.CachedImageInputPriceMicrocredits, &result.CachedImageInputPriceMicrocredits},
	} {
		converted, err := convert(pair.source)
		if err != nil {
			return nil, err
		}
		*pair.target = converted
	}
	return &result, nil
}

func ValidateTokenUsage(usage *model.ImageTokenUsage, pricing *model.ImageTokenPricing, inputImages int64) error {
	if usage == nil {
		return errors.New("图片 Token 实际用量不可用")
	}
	if usage.TextInputTokens < 0 || usage.ImageInputTokens < 0 ||
		usage.TextOutputTokens < 0 || usage.ImageOutputTokens < 0 ||
		usage.CachedTextInputTokens < 0 || usage.CachedImageInputTokens < 0 ||
		usage.CachedTokensUnassigned < 0 {
		return errors.New("图片 Token 用量不能为负数")
	}
	if usage.CachedTextInputTokens > usage.TextInputTokens || usage.CachedImageInputTokens > usage.ImageInputTokens {
		return errors.New("图片缓存输入 Token 不能超过对应模态输入总量")
	}
	totalInput := usage.TextInputTokens + usage.ImageInputTokens
	if usage.CachedTokensUnassigned > 0 {
		if usage.CachedTextInputTokens > 0 || usage.CachedImageInputTokens > 0 || usage.CachedTokensUnassigned > totalInput {
			return errors.New("图片缓存输入 Token 明细冲突")
		}
		if pricing != nil && (pricing.TextInputPriceMicrocredits != pricing.ImageInputPriceMicrocredits ||
			pricing.CachedTextInputPriceMicrocredits != pricing.CachedImageInputPriceMicrocredits) {
			return errors.New("上游未返回缓存 Token 模态明细，无法区分文本与图片缓存单价，需人工核对")
		}
	}
	if usage.TextOutputTokens+usage.ImageOutputTokens <= 0 {
		return errors.New("图片 Token 实际输出用量不可用")
	}
	if !usage.InputDetailsExplicit && inputImages > 0 && pricing != nil &&
		(pricing.TextInputPriceMicrocredits != pricing.ImageInputPriceMicrocredits ||
			((usage.CachedTextInputTokens > 0 || usage.CachedImageInputTokens > 0) &&
				pricing.CachedTextInputPriceMicrocredits != pricing.CachedImageInputPriceMicrocredits)) {
		return errors.New("上游未返回图片输入 Token 明细，无法区分文本与图片输入单价，需人工核对")
	}
	return nil
}

func TokenAmount(p *model.ImageTokenPricing, usage *model.ImageTokenUsage, inputImages int64, multiplierBPS int64) (int64, error) {
	if err := ValidateTokenPricing(p); err != nil {
		return 0, err
	}
	if err := ValidateTokenUsage(usage, p, inputImages); err != nil {
		return 0, err
	}
	terms := []kernel.TokenBillingTerm{
		{Tokens: usage.TextOutputTokens, PriceMicrocredits: p.TextOutputPriceMicrocredits},
		{Tokens: usage.ImageOutputTokens, PriceMicrocredits: p.ImageOutputPriceMicrocredits},
	}
	if usage.CachedTokensUnassigned > 0 {
		totalInput := usage.TextInputTokens + usage.ImageInputTokens
		terms = append(terms,
			kernel.TokenBillingTerm{Tokens: totalInput - usage.CachedTokensUnassigned, PriceMicrocredits: p.TextInputPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: usage.CachedTokensUnassigned, PriceMicrocredits: p.CachedTextInputPriceMicrocredits},
		)
	} else {
		terms = append(terms,
			kernel.TokenBillingTerm{Tokens: usage.TextInputTokens - usage.CachedTextInputTokens, PriceMicrocredits: p.TextInputPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: usage.CachedTextInputTokens, PriceMicrocredits: p.CachedTextInputPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: usage.ImageInputTokens - usage.CachedImageInputTokens, PriceMicrocredits: p.ImageInputPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: usage.CachedImageInputTokens, PriceMicrocredits: p.CachedImageInputPriceMicrocredits},
		)
	}
	return kernel.TokenBillingAmount(multiplierBPS, terms...)
}

func ReserveTokenAmount(p *model.ImageTokenPricing, textInput, imageInput, textOutput, imageOutput, multiplierBPS int64) (int64, error) {
	if err := ValidateTokenPricing(p); err != nil {
		return 0, err
	}
	if textInput < 0 || imageInput < 0 || textOutput < 0 || imageOutput < 0 || textOutput+imageOutput <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("图片 Token 预估参数无效")
	}
	// Pre-authorization never assumes cache hits.
	return kernel.TokenBillingAmount(multiplierBPS,
		kernel.TokenBillingTerm{Tokens: textInput, PriceMicrocredits: p.TextInputPriceMicrocredits},
		kernel.TokenBillingTerm{Tokens: imageInput, PriceMicrocredits: p.ImageInputPriceMicrocredits},
		kernel.TokenBillingTerm{Tokens: textOutput, PriceMicrocredits: p.TextOutputPriceMicrocredits},
		kernel.TokenBillingTerm{Tokens: imageOutput, PriceMicrocredits: p.ImageOutputPriceMicrocredits},
	)
}
