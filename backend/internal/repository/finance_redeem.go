// 积分调整与兑换码批次。

package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) AdjustCredits(userID string, actorUserID string, amount int64, note string) (*model.CreditAccount, error) {
	var account model.CreditAccount
	err := r.db.Transaction(func(tx *gorm.DB) error {
		account = model.CreditAccount{UserID: userID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return err
		}
		// 先锁定账户再决定负向调整从哪些来源扣减，避免并发调整读到过期的分桶。
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", userID).Error; err != nil {
			return err
		}
		updates := map[string]any{
			"available_microcredits": gorm.Expr("available_microcredits + ?", amount),
			"version":                gorm.Expr("version + 1"),
			"updated_at":             time.Now(),
		}
		available := generalAvailableSplit(account)
		var taken generalSplit
		switch {
		case amount > 0:
			// 管理员加分无法证明资金来源，按 legacy 入账。
			updates["legacy_available_microcredits"] = available.Legacy + amount
		case amount < 0:
			if account.AvailableMicrocredits <= 0 || amount < -account.AvailableMicrocredits {
				return ErrInsufficientCredits
			}
			deduction := -amount
			var rem int64
			taken, rem = allocateGeneral(available, generalSplit{}, deduction)
			if rem > 0 {
				return ErrInsufficientCredits
			}
			if taken.Gift != 0 {
				updates["gift_available_microcredits"] = gorm.Expr("gift_available_microcredits - ?", taken.Gift)
			}
			if taken.Topup != 0 {
				updates["topup_available_microcredits"] = gorm.Expr("topup_available_microcredits - ?", taken.Topup)
			}
			// legacy 承接残差，保证分桶变化之和等于通用总额变化。
			updates["legacy_available_microcredits"] = available.Legacy - taken.Legacy
		}
		// 正向调账是还款，可以把负余额补回但不必立刻还清；负向调账才要求扣减后不为负。
		query := tx.Model(&model.CreditAccount{}).Where("user_id = ?", userID)
		if amount < 0 {
			query = query.Where("available_microcredits + ? >= 0", amount)
		} else if amount > 0 {
			if amount > maxPaymentCreditBalance {
				return ErrPaymentCreditOverflow
			}
			query = query.Where("available_microcredits <= ?", maxPaymentCreditBalance-amount)
		}
		if taken.Gift != 0 {
			query = query.Where("gift_available_microcredits >= ?", taken.Gift)
		}
		if taken.Topup != 0 {
			query = query.Where("topup_available_microcredits >= ?", taken.Topup)
		}
		updated := query.Updates(updates)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			if amount > 0 {
				return ErrPaymentCreditOverflow
			}
			return ErrInsufficientCredits
		}
		if err := tx.First(&account, "user_id = ?", userID).Error; err != nil {
			return err
		}
		entryType := model.CreditLedgerAdminAdjust
		if amount > 0 {
			entryType = model.CreditLedgerAdminGrant
		}
		return tx.Create(&model.CreditLedgerEntry{
			ID:                         newRepositoryID(),
			UserID:                     userID,
			Type:                       entryType,
			AmountMicrocredits:         amount,
			AvailableDeltaMicrocredits: amount,
			AvailableAfterMicrocredits: account.AvailableMicrocredits,
			ReservedAfterMicrocredits:  account.ReservedMicrocredits,
			ActorUserID:                actorUserID,
			Note:                       note,
		}).Error
	})
	return &account, err
}

func (r *Repository) CreateRedeemBatch(batch *model.RedeemBatch, codes []model.RedeemCode) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(batch).Error; err != nil {
			return err
		}
		return tx.CreateInBatches(&codes, 200).Error
	})
}

func (r *Repository) AdminRedeemBatches(keyword string, validity string, limit int, offset int) ([]model.RedeemBatch, int64, error) {
	var items []model.RedeemBatch
	var total int64
	query := r.db.Model(&model.RedeemBatch{})
	if value := strings.TrimSpace(keyword); value != "" {
		pattern := "%" + strings.ToLower(value) + "%"
		query = query.Where("lower(note) LIKE ? OR CAST(amount_microcredits AS TEXT) LIKE ? OR CAST(count AS TEXT) LIKE ?", pattern, pattern, pattern)
	}
	if validity == "active" {
		query = query.Where("expires_at IS NULL OR expires_at > ?", time.Now())
	} else if validity == "expired" {
		query = query.Where("expires_at IS NOT NULL AND expires_at <= ?", time.Now())
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	now := time.Now()
	listQuery := query.Select(`redeem_batches.id, redeem_batches.amount_microcredits, redeem_batches.count,
		redeem_batches.note, redeem_batches.one_per_user, redeem_batches.allowed_capability, redeem_batches.created_by, redeem_batches.expires_at, redeem_batches.created_at,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'unused' AND (rc.expires_at IS NULL OR rc.expires_at > ?)) AS available_count,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'redeemed') AS redeemed_count,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'disabled') AS disabled_count,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'unused' AND rc.expires_at IS NOT NULL AND rc.expires_at <= ?) AS expired_count`, now, now)
	if err := listQuery.Order("created_at desc").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *Repository) RedeemBatch(id string) (*model.RedeemBatch, error) {
	var batch model.RedeemBatch
	now := time.Now()
	query := r.db.Model(&model.RedeemBatch{}).Select(`redeem_batches.*,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'unused' AND (rc.expires_at IS NULL OR rc.expires_at > ?)) AS available_count,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'redeemed') AS redeemed_count,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'disabled') AS disabled_count,
		(SELECT COUNT(*) FROM redeem_codes rc WHERE rc.batch_id = redeem_batches.id AND rc.status = 'unused' AND rc.expires_at IS NOT NULL AND rc.expires_at <= ?) AS expired_count`, now, now)
	if err := query.First(&batch, "redeem_batches.id = ?", id).Error; err != nil {
		return nil, err
	}
	return &batch, nil
}

func (r *Repository) AdminRedeemCodes(batchID string, status string, limit int, offset int) ([]AdminRedeemCodeRow, int64, error) {
	var items []AdminRedeemCodeRow
	var total int64
	query := r.db.Model(&model.RedeemCode{}).Where("redeem_codes.batch_id = ?", batchID)
	now := time.Now()
	switch status {
	case "available":
		query = query.Where("redeem_codes.status = ? AND (redeem_codes.expires_at IS NULL OR redeem_codes.expires_at > ?)", model.RedeemCodeUnused, now)
	case "redeemed":
		query = query.Where("redeem_codes.status = ?", model.RedeemCodeRedeemed)
	case "disabled":
		query = query.Where("redeem_codes.status = ?", model.RedeemCodeDisabled)
	case "expired":
		query = query.Where("redeem_codes.status = ? AND redeem_codes.expires_at IS NOT NULL AND redeem_codes.expires_at <= ?", model.RedeemCodeUnused, now)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Select("redeem_codes.*, users.username AS redeemed_username, users.display_name AS redeemed_display_name").
		Joins("LEFT JOIN users ON users.id = redeem_codes.redeemed_by").
		Order("redeem_codes.created_at asc, redeem_codes.id asc").Limit(limit).Offset(offset).Scan(&items).Error
	return items, total, err
}

func (r *Repository) RedeemCode(userID string, codeHash string, redeemedIP string) (*model.CreditAccount, error) {
	var account model.CreditAccount
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 先创建并锁定当前用户积分账户行，使同一用户的并发兑换严格串行，防止绕过单批次限兑校验。
		account = model.CreditAccount{UserID: userID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", userID).Error; err != nil {
			return err
		}
		var code model.RedeemCode
		if err := tx.First(&code, "code_hash = ?", codeHash).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRedeemCodeInvalid
			}
			return err
		}
		now := time.Now()
		if code.Status != model.RedeemCodeUnused || (code.ExpiresAt != nil && !code.ExpiresAt.After(now)) {
			return ErrRedeemCodeInvalid
		}
		allowedCapability := model.RedeemCapabilityAll
		if code.BatchID != "" {
			var batch model.RedeemBatch
			if err := tx.Select("id, one_per_user, allowed_capability").First(&batch, "id = ?", code.BatchID).Error; err != nil {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			} else {
				allowedCapability = strings.ToLower(strings.TrimSpace(batch.AllowedCapability))
				if batch.OnePerUser {
					var redeemedCount int64
					if err := tx.Model(&model.RedeemCode{}).
						Where("batch_id = ? AND status = ? AND redeemed_by = ?", code.BatchID, model.RedeemCodeRedeemed, userID).
						Count(&redeemedCount).Error; err != nil {
						return err
					}
					if redeemedCount > 0 {
						return ErrRedeemBatchAlreadyRedeemed
					}
				}
			}
		}
		query := tx.Model(&model.RedeemCode{}).Where("id = ? AND status = ?", code.ID, model.RedeemCodeUnused)
		if code.ExpiresAt != nil {
			query = query.Where("expires_at > ?", now)
		}
		updated := query.Updates(map[string]any{"status": model.RedeemCodeRedeemed, "redeemed_by": userID, "redeemed_at": &now, "redeemed_ip": redeemedIP, "updated_at": now})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrRedeemCodeInvalid
		}
		balanceColumn := "available_microcredits"
		generalDelta := code.AmountMicrocredits
		note := "兑换码充值"
		switch allowedCapability {
		case model.RedeemCapabilityImage:
			balanceColumn = "image_available_microcredits"
			generalDelta = 0
			note = "兑换码充值（仅限图片）"
		case model.RedeemCapabilityVideo:
			balanceColumn = "video_available_microcredits"
			generalDelta = 0
			note = "兑换码充值（仅限视频）"
		}
		if code.AmountMicrocredits <= 0 || code.AmountMicrocredits > maxPaymentCreditBalance {
			return ErrPaymentCreditOverflow
		}
		updates := map[string]any{
			balanceColumn: gorm.Expr(balanceColumn+" + ?", code.AmountMicrocredits),
			"version":     gorm.Expr("version + 1"),
			"updated_at":  now,
		}
		if generalDelta > 0 {
			// 兑换码无法证明实付来源，通用部分按 legacy 入账；图片/视频专享额度保持原分桶。
			updates["legacy_available_microcredits"] = gorm.Expr("legacy_available_microcredits + ?", generalDelta)
		}
		balanceUpdated := tx.Model(&model.CreditAccount{}).
			Where("user_id = ? AND "+balanceColumn+" <= ?", userID, maxPaymentCreditBalance-code.AmountMicrocredits).
			Updates(updates)
		if balanceUpdated.Error != nil {
			return balanceUpdated.Error
		}
		if balanceUpdated.RowsAffected != 1 {
			return ErrPaymentCreditOverflow
		}
		if err := tx.First(&account, "user_id = ?", userID).Error; err != nil {
			return err
		}
		return tx.Create(&model.CreditLedgerEntry{
			ID:                         newRepositoryID(),
			UserID:                     userID,
			Type:                       model.CreditLedgerRedeem,
			AmountMicrocredits:         code.AmountMicrocredits,
			AvailableDeltaMicrocredits: generalDelta,
			AvailableAfterMicrocredits: account.AvailableMicrocredits,
			ReservedAfterMicrocredits:  account.ReservedMicrocredits,
			RedeemCodeID:               code.ID,
			Note:                       note,
		}).Error
	})
	return &account, err
}
