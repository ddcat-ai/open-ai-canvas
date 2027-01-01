package repository

import (
	"gorm.io/gorm"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

// Read the account actually debited, not the user's current workspace. Keep the
// root company even if this member leaves the group before settlement.
func snapshotPromotionPayer(tx *gorm.DB, order *model.BillingOrder, account model.CreditAccount) error {
	order.PromotionSubjectKey, order.PromotionPartnerID, order.PromotionAttributionState = "", "", "review"
	if account.ID != order.BillingAccountID {
		return nil
	}
	if order.TeamID == "" {
		if order.MembershipID == "" && account.Kind == model.CreditAccountPersonal && account.UserID == order.UserID && account.ID == model.PersonalCreditAccountID(order.UserID) && !strings.HasPrefix(order.UserID, "co:") {
			order.PromotionSubjectKey = order.UserID
			order.PromotionAttributionState = "reserved"
		}
		return nil
	}
	if account.Kind != model.CreditAccountTeamMember || account.TeamID != order.TeamID || account.MembershipID != order.MembershipID || account.ID != model.TeamMemberCreditAccountID(order.MembershipID) {
		return nil
	}
	var root struct{ ID string }
	err := tx.Table("teams space").Select("company.id").Joins("JOIN teams company ON company.id = CASE WHEN space.parent_id = '' THEN space.id ELSE space.parent_id END AND company.parent_id = ''").Where("space.id = ?", order.TeamID).Scan(&root).Error
	if err != nil {
		return err
	}
	if key := model.PromotionCompanyKey(root.ID); key != "" {
		order.PromotionSubjectKey = key
		order.PromotionAttributionState = "reserved"
	}
	return nil
}

// Commit the original partner and actual debit together. An unbound payer
// cannot acquire commission retroactively; ambiguous attribution earns none.
func settleWithPromotion(tx *gorm.DB, order model.BillingOrder, at time.Time, usage *BillingUsage, updates map[string]any) error {
	applyPromotionSettlement(order, at, usage, updates)
	subject := order.PromotionSubjectKey
	if order.PromotionAttributionState == "" && order.TeamID == "" && order.MembershipID == "" && (order.BillingAccountID == "" || order.BillingAccountID == model.PersonalCreditAccountID(order.UserID)) && !strings.HasPrefix(order.UserID, "co:") {
		subject = order.UserID
	}
	state, partner := "review", ""
	if subject != "" && order.PromotionAttributionState != "review" {
		if !tx.Migrator().HasTable(&model.PromotionBindingHistory{}) {
			state = "unbound"
		} else {
			var matches []string
			if err := tx.Model(&model.PromotionBindingHistory{}).Where("user_id = ? AND starts_at <= ? AND (ends_at IS NULL OR ends_at > ?)", subject, at.UTC(), at.UTC()).Limit(2).Pluck("partner_id", &matches).Error; err != nil {
				return err
			}
			if len(matches) == 0 {
				state = "unbound"
			} else if len(matches) == 1 && matches[0] != "" {
				state, partner = "bound", matches[0]
			}
		}
	}
	updates["promotion_subject_key"], updates["promotion_partner_id"], updates["promotion_attribution_state"] = subject, partner, state
	return updateBillingOrderState(tx, order, updates)
}
