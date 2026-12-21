package kernel

import (
	"errors"
	"math/big"
)

var (
	ErrInvalidTokenBilling  = errors.New("按量计费参数无效")
	ErrTokenBillingOverflow = errors.New("按量计费金额超出上限")
)

type TokenBillingTerm struct {
	Tokens            int64
	PriceMicrocredits int64
}

// TokenBillingAmount 按每百万 Token 单价及万分比倍率汇总费用，只对最终微积分金额上取整。
func TokenBillingAmount(multiplierBPS int64, terms ...TokenBillingTerm) (int64, error) {
	return meteredAmount(multiplierBPS, 10_000_000_000, terms...)
}

// VideoSecondsAmount 合计两段用量后只应用一次倍率、一次微积分取整。
func VideoSecondsAmount(inputSeconds, outputSeconds, inputPrice, outputPrice, multiplierBPS int64) (int64, error) {
	if outputSeconds <= 0 {
		return 0, ErrInvalidTokenBilling
	}
	return meteredAmount(multiplierBPS, 10_000, TokenBillingTerm{inputSeconds, inputPrice}, TokenBillingTerm{outputSeconds, outputPrice})
}

func meteredAmount(multiplierBPS, divisor int64, terms ...TokenBillingTerm) (int64, error) {
	if multiplierBPS <= 0 {
		return 0, ErrInvalidTokenBilling
	}
	var total, product big.Int
	for _, term := range terms {
		if term.Tokens < 0 || term.PriceMicrocredits < 0 {
			return 0, ErrInvalidTokenBilling
		}
		product.Mul(big.NewInt(term.Tokens), big.NewInt(term.PriceMicrocredits))
		total.Add(&total, &product)
	}
	total.Mul(&total, big.NewInt(multiplierBPS))
	var remainder big.Int
	total.QuoRem(&total, big.NewInt(divisor), &remainder)
	if remainder.Sign() != 0 {
		total.Add(&total, big.NewInt(1))
	}
	if !total.IsInt64() {
		return 0, ErrTokenBillingOverflow
	}
	return total.Int64(), nil
}
