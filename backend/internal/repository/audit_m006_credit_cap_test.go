package repository

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestAuditM006AdjustCreditsCapBoundary(t *testing.T) {
	repo := setupBillingPoolTestRepo(t)

	account := model.CreditAccount{UserID: "u-boundary", AvailableMicrocredits: maxPaymentCreditBalance - 100}
	if err := repo.db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AdjustCredits("u-boundary", "admin", 100, "reach cap"); err != nil {
		t.Fatalf("adjust up to exact cap failed: %v", err)
	}
	if _, err := repo.AdjustCredits("u-boundary", "admin", 1, "over cap"); !errors.Is(err, ErrPaymentCreditOverflow) {
		t.Fatalf("adjust past cap err = %v, want ErrPaymentCreditOverflow", err)
	}
	reloaded, err := repo.CreditAccount("u-boundary")
	if err != nil || reloaded.AvailableMicrocredits != maxPaymentCreditBalance {
		t.Fatalf("balance must stay at cap after rejected adjust: %+v, %v", reloaded, err)
	}

	// A single adjustment larger than the cap itself is rejected without touching the balance.
	if _, err := repo.AdjustCredits("u-single", "admin", maxPaymentCreditBalance+1, "huge"); !errors.Is(err, ErrPaymentCreditOverflow) {
		t.Fatalf("single huge adjust err = %v, want ErrPaymentCreditOverflow", err)
	}
	created, err := repo.CreditAccount("u-single")
	if err != nil || created.AvailableMicrocredits != 0 {
		t.Fatalf("rejected huge adjust changed balance: %+v, %v", created, err)
	}
}

func TestAuditM006RedeemCodeCapabilityPoolCap(t *testing.T) {
	repo := setupBillingPoolTestRepo(t)

	account := model.CreditAccount{
		UserID:                     "u-pool-cap",
		AvailableMicrocredits:      0,
		ImageAvailableMicrocredits: maxPaymentCreditBalance - 100,
	}
	if err := repo.db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	seedRedeemCodeWithCapability(t, repo, "m006-batch-img", "m006-code-img", "m006-hash-img", model.RedeemCapabilityImage, 200)
	if _, err := repo.RedeemCode("u-pool-cap", "m006-hash-img", "127.0.0.1"); !errors.Is(err, ErrPaymentCreditOverflow) {
		t.Fatalf("image pool redeem past cap err = %v, want ErrPaymentCreditOverflow", err)
	}
	reloaded, err := repo.CreditAccount("u-pool-cap")
	if err != nil || reloaded.ImageAvailableMicrocredits != maxPaymentCreditBalance-100 {
		t.Fatalf("image pool balance changed after rejection: %+v, %v", reloaded, err)
	}
	var code model.RedeemCode
	if err := repo.db.First(&code, "id = ?", "m006-code-img").Error; err != nil || code.Status != model.RedeemCodeUnused || code.RedeemedBy != "" {
		t.Fatalf("image code must stay unused after rejection: %+v, %v", code, err)
	}

	// A video-only code goes to its own pool and is unaffected by the image pool being full.
	seedRedeemCodeWithCapability(t, repo, "m006-batch-vid", "m006-code-vid", "m006-hash-vid", model.RedeemCapabilityVideo, 200)
	reloaded, err = repo.RedeemCode("u-pool-cap", "m006-hash-vid", "127.0.0.1")
	if err != nil || reloaded.VideoAvailableMicrocredits != 200 {
		t.Fatalf("video pool redeem should succeed independently: %+v, %v", reloaded, err)
	}

	// A code amount above the cap is rejected even from an empty pool.
	seedRedeemCodeWithCapability(t, repo, "m006-batch-huge", "m006-code-huge", "m006-hash-huge", model.RedeemCapabilityAll, maxPaymentCreditBalance+1)
	if _, err := repo.RedeemCode("u-pool-cap", "m006-hash-huge", "127.0.0.1"); !errors.Is(err, ErrPaymentCreditOverflow) {
		t.Fatalf("oversized code redeem err = %v, want ErrPaymentCreditOverflow", err)
	}
	code = model.RedeemCode{}
	if err := repo.db.First(&code, "id = ?", "m006-code-huge").Error; err != nil || code.Status != model.RedeemCodeUnused {
		t.Fatalf("oversized code must stay unused: %+v, %v", code, err)
	}

	// Redeeming exactly up to the cap from an empty pool still succeeds.
	seedRedeemCodeWithCapability(t, repo, "m006-batch-exact", "m006-code-exact", "m006-hash-exact", model.RedeemCapabilityAll, maxPaymentCreditBalance)
	reloaded, err = repo.RedeemCode("u-pool-cap", "m006-hash-exact", "127.0.0.1")
	if err != nil || reloaded.AvailableMicrocredits != maxPaymentCreditBalance {
		t.Fatalf("redeem exactly to cap should succeed: %+v, %v", reloaded, err)
	}
}
