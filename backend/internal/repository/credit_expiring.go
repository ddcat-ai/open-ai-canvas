package repository

import (
	"errors"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GrantExpiringCreditsOnce 同时写入积分账本和过期批次，保证签到积分到期只清未使用部分。
func (r *Repository) GrantExpiringCreditsOnce(userID string, entryType model.CreditLedgerType, amount int64, referenceKey, note string, expiresAt time.Time) (*model.CreditAccount, bool, error) {
	var account model.CreditAccount
	granted := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		account = model.CreditAccount{UserID: userID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return err
		}
		entry := model.CreditLedgerEntry{ID: newRepositoryID(), UserID: userID, Type: entryType, AmountMicrocredits: amount, ReferenceKey: &referenceKey, Note: note}
		created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&entry)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 0 {
			return tx.First(&account, "user_id = ?", userID).Error
		}
		if err := tx.Create(&model.CreditExpiringGrant{
			ID: newRepositoryID(), UserID: userID, Source: string(entryType),
			AmountMicrocredits: amount, RemainingMicrocredits: amount, ExpiresAt: expiresAt,
		}).Error; err != nil {
			return err
		}
		granted = true
		if err := tx.Model(&model.CreditAccount{}).Where("user_id = ?", userID).Updates(map[string]any{
			"available_microcredits": gorm.Expr("available_microcredits + ?", amount),
			"version":                gorm.Expr("version + 1"),
			"updated_at":             time.Now(),
		}).Error; err != nil {
			return err
		}
		if err := tx.First(&account, "user_id = ?", userID).Error; err != nil {
			return err
		}
		return tx.Model(&entry).Updates(map[string]any{
			"available_delta_microcredits": amount,
			"available_after_microcredits": account.AvailableMicrocredits,
			"reserved_after_microcredits":  account.ReservedMicrocredits,
		}).Error
	})
	return &account, granted, err
}

// SyncExpiringCredits 按“签到积分优先消费”的约定，从账本净消费量推算各批次剩余，
// 再把已到期批次的未使用积分从可用余额扣除。调用方应在读取余额前执行。
func (r *Repository) SyncExpiringCredits(userID string, now time.Time) (*model.CreditAccount, error) {
	var account model.CreditAccount
	err := r.db.Transaction(func(tx *gorm.DB) error {
		account = model.CreditAccount{UserID: userID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", userID).Error; err != nil {
			return err
		}
		var grants []model.CreditExpiringGrant
		if err := tx.Where("user_id = ?", userID).Order("created_at ASC, id ASC").Find(&grants).Error; err != nil {
			return err
		}
		if len(grants) == 0 {
			return nil
		}

		// 订单金额可能包含图片或视频专享积分，只有通用账户的可用与预留变动能消耗签到积分。
		var netConsumed int64
		if err := tx.Raw(`SELECT COALESCE(SUM(CASE
			WHEN COALESCE(billing_order_id, '') = '' AND available_delta_microcredits = 0 AND reserved_delta_microcredits = 0 THEN -amount_microcredits
			ELSE -COALESCE(available_delta_microcredits, 0) - COALESCE(reserved_delta_microcredits, 0) END), 0)
			FROM credit_ledger_entries
			WHERE user_id = ? AND COALESCE(team_id, '') = '' AND created_at >= ? AND type IN ('consume', 'refund')`,
			userID, grants[0].CreatedAt).Scan(&netConsumed).Error; err != nil {
			return err
		}
		if netConsumed < 0 {
			netConsumed = 0
		}

		remainingConsumption := netConsumed
		for index := range grants {
			grant := &grants[index]
			used := grant.AmountMicrocredits
			if remainingConsumption < used {
				used = remainingConsumption
			}
			if used < 0 {
				used = 0
			}
			remaining := grant.AmountMicrocredits - used
			remainingConsumption -= used
			if grant.ExpiredAt == nil && !grant.ExpiresAt.After(now) {
				deduct := remaining
				if deduct < 0 {
					deduct = 0
				}
				if deduct > account.AvailableMicrocredits {
					deduct = account.AvailableMicrocredits
				}
				if deduct < 0 {
					deduct = 0
				}
				if deduct > 0 {
					account.AvailableMicrocredits -= deduct
					if err := tx.Model(&model.CreditAccount{}).Where("user_id = ?", userID).Updates(map[string]any{
						"available_microcredits": account.AvailableMicrocredits,
						"version":                gorm.Expr("version + 1"),
						"updated_at":             now,
					}).Error; err != nil {
						return err
					}
					reference := "checkin-expire:" + grant.ID
					expireEntry := model.CreditLedgerEntry{
						ID: newRepositoryID(), UserID: userID, Type: model.CreditLedgerCheckinExpire,
						AmountMicrocredits: -deduct, AvailableDeltaMicrocredits: -deduct,
						AvailableAfterMicrocredits: account.AvailableMicrocredits,
						ReservedAfterMicrocredits:  account.ReservedMicrocredits,
						Note:                       "签到积分到期清零", ReferenceKey: &reference, CreatedAt: now,
					}
					if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&expireEntry).Error; err != nil {
						return err
					}
				}
				if err := tx.Model(&model.CreditExpiringGrant{}).Where("id = ?", grant.ID).Updates(map[string]any{
					"remaining_microcredits": 0, "expired_at": now,
				}).Error; err != nil {
					return err
				}
				continue
			}
			if grant.RemainingMicrocredits != remaining {
				if err := tx.Model(&model.CreditExpiringGrant{}).Where("id = ?", grant.ID).Update("remaining_microcredits", remaining).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &account, nil
	}
	return &account, err
}
