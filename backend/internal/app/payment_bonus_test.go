package app

import "testing"

func TestTopupProductBonusCreditsValidation(t *testing.T) {
	product, err := topupProductFromRequest("product", "admin", TopupProductRequest{
		Name: "加赠积分商品", AmountFen: 100, CreditsMicrocredits: 100 * CreditScale, BonusCreditsMicrocredits: 20 * CreditScale,
	})
	if err != nil {
		t.Fatalf("valid bonus product: %v", err)
	}
	if product.CreditsMicrocredits != 100*CreditScale || product.BonusCreditsMicrocredits != 20*CreditScale {
		t.Fatalf("unexpected product credits: base=%d bonus=%d", product.CreditsMicrocredits, product.BonusCreditsMicrocredits)
	}
	if got := topupProductTotalCredits(product); got != 120*CreditScale {
		t.Fatalf("total credits = %d, want %d", got, 120*CreditScale)
	}

	if _, err := topupProductFromRequest("product", "admin", TopupProductRequest{
		Name: "超限加赠商品", AmountFen: 100, CreditsMicrocredits: maxTopupCreditsMicrocredits, BonusCreditsMicrocredits: 1,
	}); err == nil {
		t.Fatal("expected base + bonus above the safe limit to be rejected")
	}

	if _, err := topupProductFromRequest("product", "admin", TopupProductRequest{
		Name: "存储加赠商品", Kind: "storage", AmountFen: 100, BonusCreditsMicrocredits: 1, StorageBytes: 1024, StorageDurationDays: 30,
	}); err == nil {
		t.Fatal("expected storage product with bonus credits to be rejected")
	}
}
