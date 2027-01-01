package repository

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) ApprovePromotionStatement(actorID, id string, version int64, now time.Time) (*model.PromotionStatement, error) {
	var result model.PromotionStatement
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&result, "id = ?", id).Error; err != nil {
			return err
		}
		// Partner rows are locked upper first: an L2 statement locks its L1
		// before itself, so L1 and L2 approvals, refreshes and cost resolutions
		// never wait on each other in a cycle.
		root, err := promotionStatementRoot(tx, result.PartnerID)
		if err != nil {
			return err
		}
		if root != result.PartnerID {
			if err := lockPromotionPartner(tx, root); err != nil {
				return err
			}
		}
		if err := lockPromotionPartner(tx, result.PartnerID); err != nil {
			return err
		}
		if err := tx.First(&result, "id = ?", id).Error; err != nil {
			return err
		}
		if result.Status != model.PromotionDraft || result.Version != version {
			return ErrPromotionStatement
		}
		start, end, err := promotionBounds(result.Month)
		if err != nil {
			return err
		}
		if now.Before(end) {
			return promotionRule("本月尚未结束，不能封账审核")
		}
		// Settlement timestamps are assigned after updating the credit account.
		// Waiting for those locks drains in-flight month-end charges before sealing.
		// SQLite already holds the writer lock acquired by lockPromotionPartner.
		// Both levels lock the same set, the L1's direct customers plus every
		// customer of its L2s, because either statement depends on all of them.
		// Account rows are locked in user_id order.
		if tx.Dialector.Name() == "postgres" {
			var accounts []model.CreditAccount
			customers := promotionFamilyCustomerUsers(tx, root)
			// Team-member accounts have no user_id. Reservations already carry the
			// payer subject, so include original debit accounts for this family.
			teamAccounts := tx.Model(&model.BillingOrder{}).Select("billing_account_id").Where("team_id <> '' AND promotion_subject_key IN (?)", customers)
			if err := tx.Select("id").Where("user_id IN (?) OR id IN (?)", customers, teamAccounts).Order("user_id, id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&accounts).Error; err != nil {
				return err
			}
		}
		fresh, _, err := promotionBuildSnapshot(tx, result.PartnerID, result.Month, end)
		if err != nil {
			return err
		}
		if fresh.Digest != result.Digest || result.CutoffAt.Before(end) {
			return promotionRule("账单有新变动，请先更新汇总并重新核对")
		}
		if fresh.PendingOrderCount > 0 || fresh.DownlinePending {
			return promotionRule("仍有成本待核算的订单，请先补录成本并更新汇总")
		}
		var partner model.PromotionPartner
		if err := tx.First(&partner, "user_id = ?", result.PartnerID).Error; err != nil {
			return err
		}
		first := partner.CreatedAt.In(promotionZone)
		firstMonth := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, promotionZone)
		var previous []model.PromotionStatement
		if err := tx.Where("partner_id = ? AND month < ?", result.PartnerID, result.Month).Order("month").Find(&previous).Error; err != nil {
			return err
		}
		expectedMonths := 0
		for m := firstMonth; m.Before(start); m = m.AddDate(0, 1, 0) {
			expectedMonths++
		}
		if len(previous) != expectedMonths {
			return promotionRule("请先生成并审核此前月份的账单")
		}
		carry := "0"
		for _, p := range previous {
			if p.Status == model.PromotionDraft {
				return promotionRule("请按月份顺序审核，先处理此前账单")
			}
			carry = p.CarryOutNumerator
		}
		total := new(big.Int)
		for _, v := range []string{result.CommissionNumerator, result.AdjustmentNumerator, carry} {
			n, ok := new(big.Int).SetString(v, 10)
			if !ok {
				return promotionRule("账单金额损坏，停止审核")
			}
			total.Add(total, n)
		}
		cents := new(big.Int)
		if total.Sign() > 0 {
			cents.Quo(total, big.NewInt(1_000_000_000))
		}
		if !cents.IsInt64() {
			return promotionRule("应付金额超出上限")
		}
		result.CarryInNumerator, result.PayableCents = carry, cents.Int64()
		result.CarryOutNumerator = new(big.Int).Sub(total, new(big.Int).Mul(cents, big.NewInt(1_000_000_000))).String()
		result.Status = model.PromotionApproved
		if result.PayableCents == 0 {
			result.Status = model.PromotionCarried
		}
		stamp := now.UTC()
		result.ApprovedBy, result.ApprovedAt, result.Version = actorID, &stamp, version+1
		if err := tx.Save(&result).Error; err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: id, Action: "statement.approve", Detail: fmt.Sprintf("month=%s cents=%d", result.Month, result.PayableCents)}).Error
	})
	return &result, err
}

type PromotionPayment struct {
	PayoutAccountID         string
	Version                 int64
	AmountCents             int64
	PaidAt                  time.Time
	Method, Reference, Note string
	Proof                   model.PromotionProof
}

func (r *Repository) PayPromotionStatement(actorID, id string, payment PromotionPayment, now time.Time) (*model.PromotionStatement, error) {
	var result model.PromotionStatement
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&result, "id = ?", id).Error; err != nil {
			return err
		}
		if err := lockPromotionPartner(tx, result.PartnerID); err != nil {
			return err
		}
		if err := tx.First(&result, "id = ?", id).Error; err != nil {
			return err
		}
		if result.Status != model.PromotionApproved || result.Version != payment.Version {
			return ErrPromotionStatement
		}
		payout, err := (&Repository{db: tx}).PromotionPayoutAccount(result.PartnerID, "", false)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return promotionRule("请先提交并审核收款资料")
		}
		if err != nil {
			return err
		}
		if payout.Status != "approved" || payout.ID != payment.PayoutAccountID {
			return promotionRule("收款资料尚未审核或已变更，请重新核对后登记打款")
		}
		result.PayoutAccountID = payout.ID
		if payment.AmountCents <= 0 || payment.AmountCents != result.PayableCents {
			return promotionRule("实付金额必须与已审核应付金额一致")
		}
		_, end, err := promotionBounds(result.Month)
		if err != nil {
			return err
		}
		if payment.PaidAt.Before(end) || payment.PaidAt.After(now.Add(time.Minute)) {
			return promotionRule("打款时间应在账期结束之后，且不能是未来时间")
		}
		result.Status, result.PaidCents, result.Version = model.PromotionPaid, payment.AmountCents, payment.Version+1
		stamp := payment.PaidAt.UTC()
		result.PaidBy, result.PaidAt = actorID, &stamp
		result.PaymentMethod, result.PaymentReference, result.PaymentNote = payment.Method, payment.Reference, payment.Note
		if err := tx.Save(&result).Error; err != nil {
			return err
		}
		if len(payment.Proof.Data) > 0 {
			payment.Proof.StatementID = id
			if err := tx.Create(&payment.Proof).Error; err != nil {
				return err
			}
			result.HasPaymentProof = true
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: id, Action: "statement.paid", Detail: fmt.Sprintf("cents=%d proof=%s", payment.AmountCents, payment.Proof.SHA256)}).Error
	})
	return &result, err
}

func (r *Repository) PromotionPaymentProof(id string) (*model.PromotionProof, error) {
	var proof model.PromotionProof
	err := r.db.First(&proof, "statement_id = ?", id).Error
	return &proof, err
}

// Linked refunds return credits once and record the commission reversal in the
// same transaction. Frozen statements stay immutable; reversals go to the open month.
func (r *Repository) RefundPromotionConsumption(actorID, partnerID, orderID, requestID, reason string, amount int64, now time.Time) (*model.PromotionRefund, error) {
	// An order that belonged to an L2 at settlement is reversed at both levels.
	// Direct L1 orders keep the unchanged path below.
	if child, parent, err := promotionLevel2OrderChain(r.db, orderID); err != nil {
		return nil, err
	} else if child != "" {
		if partnerID != parent && partnerID != child {
			return nil, ErrPromotionRefundOwner
		}
		return r.refundLevel2Consumption(actorID, partnerID, orderID, requestID, reason, amount, now)
	}
	var result model.PromotionRefund
	err := r.db.Transaction(func(tx *gorm.DB) (err error) {
		// Company binding writes lock the team before the partner.
		if err := lockTeamForBilling(tx, orderID); err != nil {
			return err
		}
		if err := lockPromotionPartner(tx, partnerID); err != nil {
			return err
		}
		err = tx.First(&result, "request_id = ?", requestID).Error
		if err == nil {
			if result.BillingOrderID != orderID || result.PartnerID != partnerID || result.Microcredits != amount || result.Reason != reason {
				return ErrPromotionStatement
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", orderID).Error; err != nil {
			return err
		}
		// Same contract as the former binding lookup: the customer must have
		// belonged to this partner at some point, otherwise the record is not
		// found. Orders settled outside the ownership interval still refund the
		// customer; promotionRefundCommission reverses 0 commission for them.
		_, known, err := promotionOrderOwnership(tx, partnerID, order)
		if err != nil {
			return err
		}
		if !known {
			return gorm.ErrRecordNotFound
		}
		// Display label only; ownership is decided from history.
		var binding model.PromotionBinding
		subject, _ := promotionReportIdentity(order)
		if err := tx.Where("user_id = ?", subject).Limit(1).Find(&binding).Error; err != nil {
			return err
		}
		if order.Status != model.BillingStatusSettled || order.SettledAt == nil || amount <= 0 || amount > order.ActualAmountMicrocredits-order.SettledRefundMicrocredits {
			return promotionRule("退款超出剩余实际扣款或订单未完成")
		}
		if err := verifyCompanyPromotionRefund(tx, order); err != nil {
			return err
		}
		commission, pending, err := promotionRefundCommission(tx, partnerID, order, amount)
		if err != nil {
			return err
		}
		original := order.SettledAt.In(promotionZone).Format("2006-01")
		target := original
		var originalStatement model.PromotionStatement
		err = tx.First(&originalStatement, "partner_id = ? AND month = ?", partnerID, original).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && originalStatement.Status != model.PromotionDraft {
			target = now.In(promotionZone).Format("2006-01")
		}
		var targetStatement model.PromotionStatement
		err = tx.First(&targetStatement, "partner_id = ? AND month = ?", partnerID, target).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && targetStatement.Status != model.PromotionDraft {
			return promotionRule("退款调整账期已关闭")
		}
		u := tx.Model(&model.BillingOrder{}).Where("id = ? AND status = ? AND settled_refund_microcredits = ?", orderID, model.BillingStatusSettled, order.SettledRefundMicrocredits).
			Updates(map[string]any{"settled_refund_microcredits": order.SettledRefundMicrocredits + amount, "updated_at": now.UTC()})
		if u.Error != nil {
			return u.Error
		}
		if u.RowsAffected != 1 {
			return ErrPromotionStatement
		}
		u = billingAccountQuery(tx, order).Where("available_microcredits <= ?", math.MaxInt64-amount).
			Updates(map[string]any{"available_microcredits": gorm.Expr("available_microcredits + ?", amount), "version": gorm.Expr("version + 1"), "updated_at": now.UTC()})
		if u.Error != nil {
			return u.Error
		}
		if u.RowsAffected != 1 {
			return promotionRule("积分账户不存在或余额超限")
		}
		var account model.CreditAccount
		if err := billingAccountQuery(tx, order).First(&account).Error; err != nil {
			return err
		}
		result = model.PromotionRefund{ID: newRepositoryID(), RequestID: requestID, BillingOrderID: orderID, PartnerID: partnerID, Month: target, OriginalMonth: original, CustomerLabel: binding.CustomerLabel, Microcredits: amount, CommissionNumerator: commission, CalculationPending: pending, Reason: reason, ActorID: actorID, CreatedAt: now.UTC()}
		result.EffectiveAt = *order.SettledAt
		if target != original {
			result.EffectiveAt = now.UTC()
		}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		key := "promotion-refund:" + requestID
		if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: account.ID, TeamID: order.TeamID, MembershipID: order.MembershipID, Type: model.CreditLedgerRefund, AmountMicrocredits: amount, AvailableDeltaMicrocredits: amount, AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits, BillingOrderID: orderID, ActorUserID: actorID, Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, ReferenceKey: &key, Note: "已结算消费退款：" + reason}).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: orderID, Action: "consumption.refund", Detail: fmt.Sprintf("refund=%s microcredits=%d month=%s", result.ID, amount, target)}).Error; err != nil {
			return err
		}
		_, err = promotionRefreshLocked(tx, partnerID, target, promotionDayStart(now))
		return err
	})
	return &result, err
}

// promotionStatementRoot is the L1 a statement belongs to: the parent of an L2
// partner, or the partner itself.
func promotionStatementRoot(tx *gorm.DB, partnerID string) (string, error) {
	var partner model.PromotionPartner
	if err := tx.Where("user_id = ?", partnerID).Limit(1).Find(&partner).Error; err != nil {
		return "", err
	}
	if partner.Level == promotionLevel2 && partner.ParentPartnerID != nil {
		return *partner.ParentPartnerID, nil
	}
	return partnerID, nil
}

// promotionFamilyCustomerUsers is a subquery of every customer that has ever
// belonged to the L1 root or to any of its level 2 partners.
func promotionFamilyCustomerUsers(tx *gorm.DB, root string) *gorm.DB {
	children := tx.Model(&model.PromotionPartner{}).Select("user_id").Where("parent_partner_id = ? AND level = ?", root, promotionLevel2)
	return tx.Model(&model.PromotionBindingHistory{}).Select("user_id").Where("partner_id = ? OR partner_id IN (?)", root, children)
}
