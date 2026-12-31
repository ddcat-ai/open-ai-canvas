package paymentplugins

import (
	"fmt"
	"strings"
	"testing"
)

func TestAuditM001BillCSVRowLimitStopsStreaming(t *testing.T) {
	var raw strings.Builder
	raw.Grow((maxTradeBillCSVRows + 1) * 2)
	for i := 0; i < maxTradeBillCSVRows+1; i++ {
		raw.WriteString("x\n")
	}

	seen := 0
	err := forEachBillCSVRow([]byte(raw.String()), func(_ int, row []string) error {
		seen++
		if len(row) != 1 || row[0] != "x" {
			return fmt.Errorf("unexpected row: %#v", row)
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "账单物理行数超过安全限制") {
		t.Fatalf("expected physical row limit error, got %v", err)
	}
	if seen != maxTradeBillCSVRows {
		t.Fatalf("yielded %d rows, want %d before stopping", seen, maxTradeBillCSVRows)
	}
}

func TestAuditM001ParseAlipayTradeBillStopsAtRecordLimit(t *testing.T) {
	var raw strings.Builder
	raw.WriteString("商户订单号,支付宝交易号,订单金额\n")
	for i := 0; i < maxTradeBillRecords+1; i++ {
		fmt.Fprintf(&raw, "o%d,t%d,1\n", i, i)
	}

	_, err := parseAlipayTradeBill([]byte(raw.String()))
	if err == nil || !strings.Contains(err.Error(), "支付宝交易账单记录数超过安全限制") {
		t.Fatalf("expected Alipay record limit error, got %v", err)
	}
}
