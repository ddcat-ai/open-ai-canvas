package repository

import (
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionReservationAndSettlementFreezeOriginalWallet(t *testing.T) {
	repo, db := newTeamWalletTestRepo(t)
	if err := db.AutoMigrate(&model.PromotionBindingHistory{}); err != nil {
		t.Fatal(err)
	}
	company := "0123456789abcdef0123456789abcdef"
	subject := model.PromotionCompanyKey(company)
	past := time.Now().UTC().Add(-time.Hour)
	for _, v := range []any{&model.Team{ID: company, OwnerUserID: "owner", Status: model.TeamActive}, &model.TeamMembership{ID: "parent-member", TeamID: company, UserID: "member", Role: model.TeamMember, Status: model.TeamActive}, &model.PromotionBindingHistory{ID: "person", UserID: "member", PartnerID: "personal-partner", StartsAt: past}, &model.PromotionBindingHistory{ID: "company", UserID: subject, PartnerID: "company-partner", StartsAt: past}} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.Team{}).Where("id = ?", "team").Update("parent_id", company).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CreditAccount{}).Where("id = ?", model.TeamMemberCreditAccountID("member-1")).Update("available_microcredits", 100).Error; err != nil {
		t.Fatal(err)
	}
	for i, teamPay := range []bool{true, false} {
		ids := []string{"company-payment", "personal-payment"}
		o := &model.BillingOrder{ID: ids[i], IdempotencyKey: ids[i], UserID: "member", Capability: "text", BillingMode: "fixed_request", AmountMicrocredits: 20, ChargeLimitSet: true, ChargeLimitMicrocredits: 20, Status: model.BillingStatusReserved}
		if teamPay {
			o.TeamID = "team"
			o.MembershipID = "member-1"
			o.BillingAccountID = model.TeamMemberCreditAccountID(o.MembershipID)
			o.Scene = "team_text"
		}
		if err := repo.ReserveBillingOrder(o); err != nil {
			t.Fatal(err)
		}
		if err := repo.SettleBillingOrder(o.ID, ""); err != nil {
			t.Fatal(err)
		}
		saved, err := repo.BillingOrder(o.ID)
		if err != nil {
			t.Fatal(err)
		}
		key, partner := "member", "personal-partner"
		if teamPay {
			key, partner = subject, "company-partner"
		}
		if saved.PromotionSubjectKey != key || saved.PromotionPartnerID != partner || saved.PromotionAttributionState != "bound" || saved.ActualAmountMicrocredits != 20 {
			t.Fatalf("wallet=%v: %s %s %s actual=%d", teamPay, saved.PromotionSubjectKey, saved.PromotionPartnerID, saved.PromotionAttributionState, saved.ActualAmountMicrocredits)
		}
	}
	requireTeamBalance(t, repo, model.TeamMemberCreditAccountID("member-1"), 80, 0)
	requireTeamBalance(t, repo, model.PersonalCreditAccountID("member"), 480, 0)
}
