package paymentplugins

import (
	"strings"
	"testing"
)

func TestAuditM010XunhupayHashEqualConstantTimeSemantics(t *testing.T) {
	params := map[string]string{
		"appid":        "201906175612",
		"nonce_str":    "nonce123",
		"out_trade_no": "order-1",
		"total_fee":    "100",
		"hash":         "ignored",
		"empty":        "",
	}
	const secret = "app-secret"
	expected := xunhupayHash(params, secret)
	if expected == "" {
		t.Fatal("xunhupayHash returned an empty digest")
	}

	if !xunhupayHashEqual(params, secret, expected) {
		t.Fatal("valid signature was rejected")
	}
	if !xunhupayHashEqual(params, secret, "  "+strings.ToUpper(expected)+"\t") {
		t.Fatal("case-insensitive trimmed signature was rejected")
	}
	if xunhupayHashEqual(params, secret, "") {
		t.Fatal("empty signature was accepted")
	}
	if xunhupayHashEqual(params, secret, "   ") {
		t.Fatal("blank signature was accepted")
	}
	if xunhupayHashEqual(params, "other-secret", expected) {
		t.Fatal("signature computed with another secret was accepted")
	}

	// Flip one byte at both ends and the middle: a prefix-only or suffix-only
	// comparison must not pass any of these.
	for _, idx := range []int{0, len(expected) / 2, len(expected) - 1} {
		tampered := []byte(expected)
		if tampered[idx] == '0' {
			tampered[idx] = '1'
		} else {
			tampered[idx] = '0'
		}
		if xunhupayHashEqual(params, secret, string(tampered)) {
			t.Fatalf("tampered signature at index %d was accepted", idx)
		}
	}
	if xunhupayHashEqual(params, secret, expected+"0") {
		t.Fatal("overlong signature was accepted")
	}
	if xunhupayHashEqual(params, secret, expected[:len(expected)-1]) {
		t.Fatal("truncated signature was accepted")
	}
}
