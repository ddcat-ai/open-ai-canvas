package repository

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// promotionRateAt returns the rate interval containing at, ignoring ownership.
// An L1's rate applies to its L2s' customers, which the L1 does not own.
func promotionRateAt(tx *gorm.DB, partnerID string, at time.Time) (int64, bool, error) {
	var rates []model.PromotionRate
	if err := tx.Where("partner_id = ?", partnerID).Find(&rates).Error; err != nil {
		return 0, false, err
	}
	rate, matched := int64(0), false
	for _, r := range rates {
		if !at.Before(r.StartsAt) && (r.EndsAt == nil || at.Before(*r.EndsAt)) {
			if matched || r.RateBasisPoints < 0 || r.RateBasisPoints > 10000 {
				return 0, false, promotionRule("推广比例历史异常")
			}
			rate, matched = r.RateBasisPoints, true
		}
	}
	return rate, matched, nil
}

// promotionLevel2RateSet is what an L2 customer's order is worth at each level,
// read at the order's settlement time.
type promotionLevel2RateSet struct {
	ParentID, ChildID string
	L1Rate            int64
	L2Rate            int64 // min(p2, p1)
	L2Cap             int64 // c2, bounded by the global ratio in the calculator
	EnforceL2         bool  // the L2 had a rate interval at settlement
	Policy            *model.PromotionCapPolicy
}

// promotionLevel2RatesAt resolves the two partners and their parameters for an
// L2 customer's order. When the L2 was disabled at settlement the order is paid
// to the L1 alone, so L2Rate and L2Cap are 0 and EnforceL2 is false.
func promotionLevel2RatesAt(tx *gorm.DB, order model.BillingOrder) (*promotionLevel2RateSet, error) {
	if order.SettledAt == nil {
		return nil, nil
	}
	child, parent, err := promotionLevel2OrderChain(tx, order.ID)
	if err != nil || child == "" {
		return nil, err
	}
	policy, err := promotionOrderPolicy(tx, order.SettledAtNS)
	if err != nil {
		return nil, err
	}
	set := &promotionLevel2RateSet{ParentID: parent, ChildID: child, Policy: policy}
	if set.L1Rate, _, err = promotionRateAt(tx, parent, *order.SettledAt); err != nil {
		return nil, err
	}
	l2Rate, l2Matched, err := promotionRateAt(tx, child, *order.SettledAt)
	if err != nil {
		return nil, err
	}
	if !l2Matched {
		// L2 disabled at settlement: only the L1 total applies.
		return set, nil
	}
	var partner model.PromotionPartner
	if err := tx.Where("user_id = ?", child).Limit(1).Find(&partner).Error; err != nil {
		return nil, err
	}
	current, _, err := promotionRateIntervalAt(tx, child, *order.SettledAt)
	if err != nil {
		return nil, err
	}
	if current.CapBasisPoints == nil {
		return nil, promotionRule("推广比例历史无效")
	}
	if policy.Version == 0 {
		return nil, promotionRule("请先配置毛利封顶规则")
	}
	set.EnforceL2 = true
	set.L2Rate = min(l2Rate, set.L1Rate)
	set.L2Cap = *current.CapBasisPoints
	return set, nil
}

// promotionRateIntervalAt returns the whole rate row containing at.
func promotionRateIntervalAt(tx *gorm.DB, partnerID string, at time.Time) (*model.PromotionRate, bool, error) {
	var rates []model.PromotionRate
	if err := tx.Where("partner_id = ?", partnerID).Find(&rates).Error; err != nil {
		return nil, false, err
	}
	var found *model.PromotionRate
	for i := range rates {
		r := &rates[i]
		if !at.Before(r.StartsAt) && (r.EndsAt == nil || at.Before(*r.EndsAt)) {
			if found != nil {
				return nil, false, promotionRule("推广比例历史异常")
			}
			found = r
		}
	}
	return found, found != nil, nil
}

// promotionShareCommission returns one level's commission numerator for an
// order with `refunded` microcredits already refunded, mirroring the statement
// rule min(revenue × rate, gross × cap). capBPS nil means the L1 rule (the
// global policy, uncapped when it is disabled); non-nil means the L2 rule, which
// caps at min(cap, global ratio) even when the global cap is switched off.
func promotionShareCommission(order model.BillingOrder, rate int64, capBPS *int64, refunded int64, policy *model.PromotionCapPolicy) (*big.Int, bool) {
	revenue := max(int64(0), order.ActualAmountMicrocredits-refunded)
	nominal := new(big.Int).Mul(big.NewInt(revenue), big.NewInt(rate))
	enforce := capBPS != nil || policy.Enabled
	if !enforce {
		return nominal, false
	}
	if order.SettledCostMicrocredits == nil || *order.SettledCostMicrocredits < 0 {
		return new(big.Int), true
	}
	limitBPS := policy.ProfitBasisPoints
	if capBPS != nil && *capBPS < limitBPS {
		limitBPS = *capBPS
	}
	gross := max(int64(0), revenue-*order.SettledCostMicrocredits)
	limit := new(big.Int).Mul(big.NewInt(gross), big.NewInt(limitBPS))
	if nominal.Cmp(limit) > 0 {
		return limit, false
	}
	return nominal, false
}

// promotionRefundTargetMonth applies the existing rule: the order's own month
// while it is still a draft, otherwise the current month; both closed is an
// error.
func promotionRefundTargetMonth(tx *gorm.DB, partner, original string, now time.Time) (string, error) {
	target := original
	var statement model.PromotionStatement
	err := tx.First(&statement, "partner_id = ? AND month = ?", partner, original).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if err == nil && statement.Status != model.PromotionDraft {
		target = now.In(promotionZone).Format("2006-01")
	}
	// Do not carry the original month's primary key into the target lookup.
	statement = model.PromotionStatement{}
	err = tx.First(&statement, "partner_id = ? AND month = ?", partner, target).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if err == nil && statement.Status != model.PromotionDraft {
		return "", promotionRule("退款调整账期已关闭")
	}
	return target, nil
}

// promotionLevel2ShareRequestID is the L2 ledger row's request id. It is derived
// from the L1 row's primary key, so a refund has exactly one pair of rows and
// replays stay idempotent under the existing unique index.
func promotionLevel2ShareRequestID(l1RefundID string) string { return "l2:" + l1RefundID }

// refundLevel2Consumption is RefundPromotionConsumption for an order that
// belonged to an L2 at settlement. The admin may name the L2 or its L1; both
// levels are reversed in one transaction: the L1 row carries the net reversal
// (L1 − L2 share) and the L2 row carries the share, so each statement's
// adjustment is the plain negation of its own row and the two together equal
// the L1 reversal.
func (r *Repository) refundLevel2Consumption(actorID, partnerID, orderID, requestID, reason string, amount int64, now time.Time) (*model.PromotionRefund, error) {
	var result model.PromotionRefund
	err := r.db.Transaction(func(tx *gorm.DB) (err error) {
		// Company binding writes lock the team before the partner.
		if err := lockTeamForBilling(tx, orderID); err != nil {
			return err
		}
		child, parent, err := promotionLevel2OrderChain(tx, orderID)
		if err != nil {
			return err
		}
		if partnerID != parent && partnerID != child {
			return ErrPromotionRefundOwner
		}
		// Serialize the existing-request check with first-time writes across instances.
		if err := lockPromotionPartner(tx, parent); err != nil {
			return err
		}
		if err := lockPromotionPartner(tx, child); err != nil {
			return err
		}
		if child, parent, err = promotionLevel2OrderChain(tx, orderID); err != nil {
			return err
		}
		if partnerID != parent && partnerID != child {
			return ErrPromotionRefundOwner
		}
		var existing model.PromotionRefund
		err = tx.First(&existing, "request_id = ?", requestID).Error
		if err == nil {
			if existing.BillingOrderID != orderID || existing.PartnerID != parent || existing.Microcredits != amount || existing.Reason != reason {
				return ErrPromotionStatement
			}
			if partnerID == parent {
				result = existing
				return nil
			}
			var order model.BillingOrder
			if err := tx.First(&order, "id = ?", orderID).Error; err != nil {
				return err
			}
			rates, err := promotionLevel2RatesAt(tx, order)
			if err != nil {
				return err
			}
			if rates == nil || rates.ChildID != child || rates.ParentID != parent {
				return promotionRule("该订单结算时不属于此推广人")
			}
			if !rates.EnforceL2 {
				// The same settlement rule used on first refund created only the L1 row.
				result = existing
				return nil
			}
			shareID := promotionLevel2ShareRequestID(existing.ID)
			var share model.PromotionRefund
			if err := tx.First(&share, "request_id = ?", shareID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrPromotionStatement
				}
				return err
			}
			if share.BillingOrderID != orderID || share.PartnerID != child || share.Microcredits != amount || share.Reason != reason {
				return ErrPromotionStatement
			}
			result = share
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", orderID).Error; err != nil {
			return err
		}
		if order.Status != model.BillingStatusSettled || order.SettledAt == nil || amount <= 0 || amount > order.ActualAmountMicrocredits-order.SettledRefundMicrocredits {
			return promotionRule("退款超出剩余实际扣款或订单未完成")
		}
		if err := verifyCompanyPromotionRefund(tx, order); err != nil {
			return err
		}
		rates, err := promotionLevel2RatesAt(tx, order)
		if err != nil {
			return err
		}
		if rates == nil || rates.ChildID != child || rates.ParentID != parent {
			return promotionRule("该订单结算时不属于此推广人")
		}
		// Customers whose cost is still unknown keep the refund pending; the
		// commission is recalculated when the cost is resolved.
		beforeL1, pendingL1 := promotionShareCommission(order, rates.L1Rate, nil, order.SettledRefundMicrocredits, rates.Policy)
		afterL1, _ := promotionShareCommission(order, rates.L1Rate, nil, order.SettledRefundMicrocredits+amount, rates.Policy)
		l1 := new(big.Int).Sub(beforeL1, afterL1)
		l2 := new(big.Int)
		pending := pendingL1
		if rates.EnforceL2 {
			beforeL2, pendingL2 := promotionShareCommission(order, rates.L2Rate, &rates.L2Cap, order.SettledRefundMicrocredits, rates.Policy)
			afterL2, _ := promotionShareCommission(order, rates.L2Rate, &rates.L2Cap, order.SettledRefundMicrocredits+amount, rates.Policy)
			l2.Sub(beforeL2, afterL2)
			pending = pending || pendingL2
			// A faster decrease in the L2 share can increase the L1 net share.
		}
		net := new(big.Int).Sub(l1, l2)
		if pending {
			// Either level lacks a cost, so the net figure is unknown as well.
			net, l2 = new(big.Int), new(big.Int)
		}
		var binding model.PromotionBinding
		subject, _ := promotionReportIdentity(order)
		if err := tx.Where("user_id = ?", subject).Limit(1).Find(&binding).Error; err != nil {
			return err
		}
		original := order.SettledAt.In(promotionZone).Format("2006-01")
		l1Month, err := promotionRefundTargetMonth(tx, parent, original, now)
		if err != nil {
			return err
		}
		l2Month := l1Month
		if rates.EnforceL2 {
			if l2Month, err = promotionRefundTargetMonth(tx, child, original, now); err != nil {
				return err
			}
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
		effective := *order.SettledAt
		if l1Month != original {
			effective = now.UTC()
		}
		result = model.PromotionRefund{ID: newRepositoryID(), RequestID: requestID, BillingOrderID: orderID, PartnerID: parent, Month: l1Month, OriginalMonth: original, CustomerLabel: binding.CustomerLabel, Microcredits: amount, CommissionNumerator: net.String(), CalculationPending: pending, Reason: reason, ActorID: actorID, CreatedAt: now.UTC(), EffectiveAt: effective}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		if rates.EnforceL2 {
			shareEffective := *order.SettledAt
			if l2Month != original {
				shareEffective = now.UTC()
			}
			share := model.PromotionRefund{ID: newRepositoryID(), RequestID: promotionLevel2ShareRequestID(result.ID), BillingOrderID: orderID, PartnerID: child, Month: l2Month, OriginalMonth: original, CustomerLabel: binding.CustomerLabel, Microcredits: amount, CommissionNumerator: l2.String(), CalculationPending: pending, Reason: reason, ActorID: actorID, CreatedAt: now.UTC(), EffectiveAt: shareEffective}
			if err := tx.Create(&share).Error; err != nil {
				return err
			}
			if partnerID == child {
				result = share
			}
		}
		key := "promotion-refund:" + requestID
		if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: account.ID, TeamID: order.TeamID, MembershipID: order.MembershipID, Type: model.CreditLedgerRefund, AmountMicrocredits: amount, AvailableDeltaMicrocredits: amount, AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits, BillingOrderID: orderID, ActorUserID: actorID, Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, ReferenceKey: &key, Note: "已结算消费退款：" + reason}).Error; err != nil {
			return err
		}
		detail := fmt.Sprintf("refund=%s microcredits=%d month=%s l1=%s l2=%s l2Month=%s pending=%t", result.ID, amount, l1Month, parent, child, l2Month, pending)
		if err := tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: orderID, Action: "consumption.refund", Detail: truncatePromotionDetail(detail)}).Error; err != nil {
			return err
		}
		if _, err := promotionRefreshLocked(tx, parent, l1Month, promotionDayStart(now)); err != nil {
			return err
		}
		if rates.EnforceL2 {
			if _, err := promotionRefreshLocked(tx, child, l2Month, promotionDayStart(now)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// recalculateLevel2Refunds re-derives every refund of an L2 customer's order
// after its cost was recorded, keeping the same cumulative order the single
// level path uses (refunds applied one after another in creation order).
func recalculateLevel2Refunds(tx *gorm.DB, order model.BillingOrder, now time.Time) error {
	var refunds []model.PromotionRefund
	if err := tx.Where("billing_order_id = ?", order.ID).Order("created_at, id").Find(&refunds).Error; err != nil {
		return err
	}
	shares := map[string]model.PromotionRefund{}
	l1Rows := []model.PromotionRefund{}
	for _, row := range refunds {
		if strings.HasPrefix(row.RequestID, "l2:") {
			// "l2:<L1 row id>" ties the share row to its event.
			shares[strings.TrimPrefix(row.RequestID, "l2:")] = row
			continue
		}
		l1Rows = append(l1Rows, row)
	}
	if len(l1Rows) == 0 {
		return nil
	}
	rates, err := promotionLevel2RatesAt(tx, order)
	if err != nil {
		return err
	}
	if rates == nil {
		return promotionRule("该订单结算时不属于此推广人")
	}
	months := map[string]map[string]bool{}
	mark := func(partner, month string) {
		if months[partner] == nil {
			months[partner] = map[string]bool{}
		}
		months[partner][month] = true
	}
	// One event at a time, in creation order, so the cumulative refunded base
	// matches the single level path.
	refunded := int64(0)
	for _, row := range l1Rows {
		if !row.CalculationPending {
			return promotionRule("退款核算状态已变化，请刷新")
		}
		beforeL1, _ := promotionShareCommission(order, rates.L1Rate, nil, refunded, rates.Policy)
		afterL1, _ := promotionShareCommission(order, rates.L1Rate, nil, refunded+row.Microcredits, rates.Policy)
		l1 := new(big.Int).Sub(beforeL1, afterL1)
		numerator := l1
		share, hasShare := shares[row.ID]
		if hasShare && !share.CalculationPending {
			return promotionRule("退款核算状态已变化，请刷新")
		}
		if hasShare {
			if !rates.EnforceL2 {
				return promotionRule("退款核算状态已变化，请刷新")
			}
			beforeL2, _ := promotionShareCommission(order, rates.L2Rate, &rates.L2Cap, refunded, rates.Policy)
			afterL2, _ := promotionShareCommission(order, rates.L2Rate, &rates.L2Cap, refunded+row.Microcredits, rates.Policy)
			deduct := new(big.Int).Sub(beforeL2, afterL2)
			// Keep the signed net reversal, just as in the original refund.
			numerator = new(big.Int).Sub(l1, deduct)
			if err := tx.Model(&model.PromotionRefund{}).Where("id = ?", share.ID).Updates(map[string]any{"commission_numerator": deduct.String(), "calculation_pending": false}).Error; err != nil {
				return err
			}
			mark(share.PartnerID, share.Month)
		}
		if err := tx.Model(&model.PromotionRefund{}).Where("id = ?", row.ID).Updates(map[string]any{"commission_numerator": numerator.String(), "calculation_pending": false}).Error; err != nil {
			return err
		}
		mark(row.PartnerID, row.Month)
		refunded += row.Microcredits
	}
	for partner, list := range months {
		for month := range list {
			if _, err := promotionRefreshLocked(tx, partner, month, promotionDayStart(now)); err != nil {
				return err
			}
		}
	}
	return nil
}

// revokePromotionInvitationsOnDisable cancels every pending invitation an L1
// has sent; accepts and rejects are history and stay untouched.
func revokePromotionInvitationsOnDisable(tx *gorm.DB, actorID, partnerID string, now time.Time) error {
	var pending []model.PromotionInvitation
	if err := tx.Where("inviter_partner_id = ? AND status = ?", partnerID, model.PromotionInvitationPending).Find(&pending).Error; err != nil {
		return err
	}
	for _, invitation := range pending {
		result := tx.Model(&model.PromotionInvitation{}).Where("id = ? AND status = ?", invitation.ID, model.PromotionInvitationPending).
			Updates(map[string]any{"status": model.PromotionInvitationRevoked, "revoked_at": now.UTC(), "updated_at": now.UTC()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			continue
		}
		if err := tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: invitation.ID, Action: "l2.invite.revoke", Detail: truncatePromotionDetail(fmt.Sprintf("inviter=%s invitee=%s reason=promotion_disabled", partnerID, invitation.InviteeUserID))}).Error; err != nil {
			return err
		}
	}
	return nil
}
