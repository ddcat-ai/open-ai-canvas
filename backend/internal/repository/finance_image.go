package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/model"
)

// RecordImageBillingUsage persists provider evidence before media downloads.
func (r *Repository) RecordImageBillingUsage(id string, usage *model.ImageBillingUsage) error {
	if err := imagebilling.ValidateUsage(usage); err != nil {
		return err
	}
	raw, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.ImageUsage != nil {
			previous, err := json.Marshal(order.ImageUsage)
			if err != nil {
				return err
			}
			if !bytes.Equal(raw, previous) {
				return errors.New("图片用量与已记录用量不一致，需人工核对")
			}
			return nil
		}
		if order.Status != model.BillingStatusReserved && order.Status != model.BillingStatusRunning && order.Status != model.BillingStatusUncertain {
			return errors.New("当前订单状态不允许记录图片用量")
		}
		return updateBillingOrderState(tx, order, map[string]any{"image_usage": string(raw), "usage_available": true, "usage_source": usage.Source, "updated_at": time.Now()})
	})
}

func settleImageBillingOrder(tx *gorm.DB, order model.BillingOrder, providerRequestID string) error {
	actual, err := imagebilling.Amount(order.ImagePricing, order.ImageUsage, order.MultiplierBasisPoints)
	if err != nil {
		return err
	}
	reserved := order.ReservedAmountMicrocredits
	if reserved == 0 {
		reserved = order.AmountMicrocredits
	}
	if actual > reserved || (billingChargeLimitApplies(order) && actual > order.ChargeLimitMicrocredits) || int64(len(order.ImageUsage.Outputs)) > order.ImageMaxOutputImages || order.ImageUsage.InputImages > order.ImageInputImages {
		return errors.New("图片实际费用或用量超过本次预留上限，需人工核对")
	}
	settlement, planConsumed, err := settlePlanAndOrderPools(tx, order, actual, false, false, "预留积分不足以完成图片结算")
	if err != nil {
		return err
	}
	account := settlement.Account
	now := time.Now()
	updates := map[string]any{"status": model.BillingStatusSettled, "quantity": len(order.ImageUsage.Outputs), "actual_amount_microcredits": actual, "uncapped_amount_microcredits": actual, "refunded_amount_microcredits": reserved - actual, "plan_consumed_microcredits": planConsumed, "image_actual_microcredits": settlement.Actual.Image, "video_actual_microcredits": settlement.Actual.Video, "settled_at": &now, "updated_at": now}
	if providerRequestID != "" {
		updates["provider_request_id"] = providerRequestID
	}
	if err := updateBillingOrderState(tx, order, updates); err != nil {
		return err
	}
	if settlement.Actual.total() > 0 || settlement.OrderReserved.total() > 0 || order.PlanReservedMicrocredits == 0 {
		if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID,
			Type: model.CreditLedgerConsume, AmountMicrocredits: -settlement.Actual.total(), ReservedDeltaMicrocredits: -settlement.OrderReserved.General,
			AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits, BillingOrderID: order.ID,
			Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, Note: "图片按实际输入张数及逐张输出像素结算"}).Error; err != nil {
			return err
		}
	}
	if settlement.TotalRefund > 0 {
		return tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID,
			Type: model.CreditLedgerRefund, AmountMicrocredits: settlement.TotalRefund, AvailableDeltaMicrocredits: settlement.Refund.General,
			AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits, BillingOrderID: order.ID,
			Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, Note: "图片实际费用低于预留，差额退回"}).Error
	}
	return nil
}
