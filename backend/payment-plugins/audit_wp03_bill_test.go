package paymentplugins

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestReadBillCSVStopsAtRecordLimit(t *testing.T) {
	// Allocations to read and process the first 50 rows must be independent of how many
	// trailing rows follow (proves the full [][]string is never materialized).
	buildCSV := func(rows int) []byte {
		var b strings.Builder
		b.WriteString("order_id,trade_id\n")
		for i := 0; i < rows; i++ {
			fmt.Fprintf(&b, "order-%d,trade-%d\n", i, i)
		}
		return []byte(b.String())
	}
	stopEarly := errors.New("stop after 50")
	consume50 := func(data []byte) func() {
		return func() {
			seen := 0
			_ = forEachBillCSVRow(data, func(_ int, _ []string) error {
				seen++
				if seen >= 50 {
					return stopEarly
				}
				return nil
			})
		}
	}
	smallAllocs := testing.AllocsPerRun(5, consume50(buildCSV(100)))
	largeAllocs := testing.AllocsPerRun(5, consume50(buildCSV(200_000)))
	if largeAllocs > smallAllocs*3+50 {
		t.Fatalf("streaming CSV allocations scale with trailing input size: small=%.0f large=%.0f", smallAllocs, largeAllocs)
	}

	// Record cap on parsed bills triggers an error rather than growing an unbounded slice.
	var bill strings.Builder
	bill.WriteString("商户订单号,微信订单号,交易状态,订单金额\n")
	for i := 0; i < maxTradeBillRecords+1; i++ {
		fmt.Fprintf(&bill, "order-limit-%d,trade-limit-%d,SUCCESS,1.00\n", i, i)
	}
	if _, err := parseWeChatTradeBill([]byte(bill.String())); err == nil || !strings.Contains(err.Error(), "超过安全限制") {
		t.Fatalf("expected record limit error beyond maxTradeBillRecords, got %v", err)
	}
}
