package model

import "testing"

func TestDecodeSKUSelectorRejectsMalformedJSON(t *testing.T) {
	selector, err := DecodeSKUSelector(`{"quality":"2k"`)
	if err == nil {
		t.Fatal("malformed selector JSON must fail instead of being silently truncated")
	}
	if selector != nil {
		t.Fatalf("selector on error = %#v, want nil", selector)
	}
}

func TestDecodeSKUSelectorTreatsEmptyAndNullAsEmptySelector(t *testing.T) {
	for _, raw := range []string{"", "  ", "null"} {
		selector, err := DecodeSKUSelector(raw)
		if err != nil {
			t.Fatalf("DecodeSKUSelector(%q) error = %v", raw, err)
		}
		if selector == nil || len(selector) != 0 {
			t.Fatalf("DecodeSKUSelector(%q) = %#v, want empty non-nil map", raw, selector)
		}
	}
}
