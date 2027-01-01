package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Called under team and order locks. This endpoint issues a real wallet credit;
// it is not an importer for a refund already made by another system.
func verifyCompanyPromotionRefund(tx *gorm.DB, o model.BillingOrder) error {
	if o.TeamID == "" {
		return nil
	}
	subject, partner := promotionReportIdentity(o)
	if subject == "" || partner == "" || o.MembershipID == "" || o.BillingAccountID != model.TeamMemberCreditAccountID(o.MembershipID) {
		return promotionRule("公司订单原付款账户或推广归属不明确，不能退款")
	}
	member, err := New(tx).TeamMembershipForUser(o.TeamID, o.UserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return promotionRule("原成员账户已离组或不可用，须先人工核对公司退款")
	}
	if err != nil {
		return err
	}
	if member.ID != o.MembershipID {
		return promotionRule("原成员账户已变更，须先人工核对公司退款")
	}
	var n int64
	err = tx.Model(&model.CreditAccount{}).Where("id = ? AND team_id = ? AND membership_id = ? AND kind = ?", o.BillingAccountID, o.TeamID, o.MembershipID, model.CreditAccountTeamMember).Count(&n).Error
	if err != nil {
		return err
	}
	if n != 1 {
		return promotionRule("公司原付款账户无法核对")
	}
	var rows []model.CreditLedgerEntry
	if err := tx.Where("billing_order_id = ? AND type IN ?", o.ID, []model.CreditLedgerType{model.CreditLedgerConsume, model.CreditLedgerRefund}).Find(&rows).Error; err != nil {
		return err
	}
	// Account for preauthorization releases separately from settled refunds.
	// Unknown credits, recoveries and noncanonical ledgers require reconciliation.
	mismatch := promotionRule("公司原单扣款或退款流水不一致，须先人工核对")
	consumes := 0
	prior, release := o.SettledRefundMicrocredits, o.RefundedAmountMicrocredits
	if prior < 0 || release < 0 || o.RefundedAt != nil {
		return mismatch
	}
	for _, row := range rows {
		if row.AccountID != o.BillingAccountID || row.TeamID != o.TeamID || row.MembershipID != o.MembershipID || row.UserID != o.UserID {
			return mismatch
		}
		if row.Type == model.CreditLedgerConsume {
			if row.AmountMicrocredits != -o.ActualAmountMicrocredits {
				return mismatch
			}
			consumes++
			continue
		}
		amount := row.AmountMicrocredits
		if amount <= 0 || row.AvailableDeltaMicrocredits != amount {
			return mismatch
		}
		switch {
		case row.ReferenceKey == nil && amount <= release:
			release -= amount
		case row.ReferenceKey != nil && strings.HasPrefix(*row.ReferenceKey, "promotion-refund:") && amount <= prior:
			prior -= amount
		default:
			return mismatch
		}
	}
	if consumes != 1 || prior != 0 || release != 0 {
		return mismatch
	}
	return nil
}
