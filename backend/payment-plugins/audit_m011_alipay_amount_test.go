package paymentplugins

import (
	"errors"
	"testing"
)

// 支付宝查单金额是入账凭据，终态（已支付/已关闭）下金额不可解析或非正数必须报错，
// 不能回落成 0 后返回成功。
func TestAuditM011AlipayResultRejectsInvalidAmountOnTerminalStatus(t *testing.T) {
	cases := []struct {
		name        string
		tradeStatus string
		totalAmount string
	}{
		{name: "paid-unparseable", tradeStatus: "TRADE_SUCCESS", totalAmount: "abc"},
		{name: "finished-unparseable", tradeStatus: "TRADE_FINISHED", totalAmount: ""},
		{name: "closed-unparseable", tradeStatus: "TRADE_CLOSED", totalAmount: "abc"},
		{name: "paid-zero", tradeStatus: "TRADE_SUCCESS", totalAmount: "0.00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := alipayResult(alipayTradeResponse{
				OutTradeNo: "O-1", TradeNo: "T-1", TradeStatus: tc.tradeStatus, TotalAmount: tc.totalAmount,
			})
			var providerErr *ProviderError
			if !errors.As(err, &providerErr) || providerErr.Code != "alipay_amount_invalid" {
				t.Fatalf("expected alipay_amount_invalid ProviderError, got %+v, %v", result, err)
			}
		})
	}
}

// 非终态（等待付款）的查单结果不参与入账，金额缺失不应变成错误；
// 终态金额正常时仍要正确换算成分。
func TestAuditM011AlipayResultKeepsNonTerminalAndValidAmounts(t *testing.T) {
	pending, err := alipayResult(alipayTradeResponse{
		OutTradeNo: "O-2", TradeStatus: "WAIT_BUYER_PAY", TotalAmount: "abc",
	})
	if err != nil {
		t.Fatalf("non-terminal query must not fail on unparseable amount: %v", err)
	}
	if pending.Paid || pending.Closed || pending.AmountFen != 0 {
		t.Fatalf("unexpected non-terminal result: %+v", pending)
	}

	paid, err := alipayResult(alipayTradeResponse{
		OutTradeNo: "O-3", TradeNo: "T-3", TradeStatus: "TRADE_SUCCESS", TotalAmount: "12.34",
		SendPayDate: "2026-12-24 13:00:00",
	})
	if err != nil {
		t.Fatalf("valid paid amount must parse: %v", err)
	}
	if !paid.Paid || paid.Closed || paid.AmountFen != 1234 {
		t.Fatalf("unexpected paid result: %+v", paid)
	}
}
