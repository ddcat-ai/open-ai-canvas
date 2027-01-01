package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const (
	privatePromotionL2MigrationName     = "private_promotion_l2"
	privatePromotionL2MigrationChecksum = "sha256:private_promotion_l2-v1-20261101"
	// PromotionBindingHistoryBackfillReason marks history rows created from the
	// pre-L2 promotion_bindings table, so the backfill can detect its own work.
	PromotionBindingHistoryBackfillReason = "backfill:promotion_bindings"
	promotionInvitationPendingIndex       = "idx_promotion_invitation_pending_invitee"
	promotionRateChangePendingIndex       = "idx_promotion_rate_change_pending_l2"
	promotionBindingHistoryOpenIndex      = "idx_promotion_binding_history_open_user"
)

// migratePromotionL2 adds the level 2 partner schema without changing how
// existing statements are calculated. Every step is safe to run again.
func migratePromotionL2(tx *gorm.DB) error {
	for _, field := range []string{"Level", "ParentPartnerID"} {
		if !tx.Migrator().HasColumn(&model.PromotionPartner{}, field) {
			if err := tx.Migrator().AddColumn(&model.PromotionPartner{}, field); err != nil {
				return err
			}
		}
	}
	if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_promotion_partners_parent_partner_id ON promotion_partners (parent_partner_id)").Error; err != nil {
		return err
	}
	if !tx.Migrator().HasColumn(&model.PromotionRate{}, "CapBasisPoints") {
		if err := tx.Migrator().AddColumn(&model.PromotionRate{}, "CapBasisPoints"); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasColumn(&model.PromotionSummary{}, "Role") {
		if err := tx.Migrator().AddColumn(&model.PromotionSummary{}, "Role"); err != nil {
			return err
		}
	}
	// Adds DownlineNumerator and DownlinePending. The settlement and cap
	// migrations already AutoMigrate this table the same way; AutoMigrate only
	// adds missing columns and indexes, so repeated runs are safe.
	if err := tx.AutoMigrate(&model.PromotionStatement{}); err != nil {
		return err
	}
	if err := tx.AutoMigrate(&model.PromotionBindingHistory{}, &model.PromotionInvitation{}, &model.PromotionRateChangeRequest{}); err != nil {
		return err
	}
	// Both SQLite and PostgreSQL enforce partial unique indexes, so "one pending
	// row" holds even under concurrent writers; the app layer only maps the
	// constraint error to a friendly message.
	if err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + promotionInvitationPendingIndex + " ON promotion_invitations (invitee_user_id) WHERE status = 'pending'").Error; err != nil {
		return err
	}
	if err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + promotionRateChangePendingIndex + " ON promotion_rate_change_requests (l2_partner_id) WHERE status = 'pending'").Error; err != nil {
		return err
	}
	if err := backfillPromotionBindingHistory(tx); err != nil {
		return err
	}
	// At most one open interval per customer: concurrent transfers cannot leave
	// two current owners. promotion_bindings has user_id as primary key, so the
	// backfill above never produces duplicates.
	return tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + promotionBindingHistoryOpenIndex + " ON promotion_binding_histories (user_id) WHERE ends_at IS NULL").Error
}

// backfillPromotionBindingHistory opens one history interval per current
// binding that does not have any history yet. Customers who already have a
// history row are skipped, which keeps repeated runs from duplicating rows.
func backfillPromotionBindingHistory(tx *gorm.DB) error {
	var bindings []model.PromotionBinding
	return tx.Where("NOT EXISTS (SELECT 1 FROM promotion_binding_histories h WHERE h.user_id = promotion_bindings.user_id)").
		FindInBatches(&bindings, 500, func(_ *gorm.DB, _ int) error {
			now := time.Now().UTC()
			rows := make([]model.PromotionBindingHistory, 0, len(bindings))
			for _, binding := range bindings {
				rows = append(rows, model.PromotionBindingHistory{
					ID:        kernel.NewID(),
					UserID:    binding.UserID,
					PartnerID: binding.PartnerID,
					StartsAt:  binding.CreatedAt,
					Operator:  binding.ActorID,
					Reason:    PromotionBindingHistoryBackfillReason,
					CreatedAt: now,
				})
			}
			if len(rows) == 0 {
				return nil
			}
			return tx.Create(&rows).Error
		}).Error
}

func validatePromotionL2Schema(db *gorm.DB) error {
	for _, check := range []struct {
		table any
		field string
	}{
		{&model.PromotionPartner{}, "Level"},
		{&model.PromotionPartner{}, "ParentPartnerID"},
		{&model.PromotionRate{}, "CapBasisPoints"},
		{&model.PromotionSummary{}, "Role"},
		{&model.PromotionStatement{}, "DownlineNumerator"},
		{&model.PromotionStatement{}, "DownlinePending"},
	} {
		if !db.Migrator().HasColumn(check.table, check.field) {
			return fmt.Errorf("二级推广列 %s 缺失，请先执行 migrate-schema up", check.field)
		}
	}
	for _, table := range []any{&model.PromotionBindingHistory{}, &model.PromotionInvitation{}, &model.PromotionRateChangeRequest{}} {
		if !db.Migrator().HasTable(table) {
			return fmt.Errorf("二级推广数据表缺失，请先执行 migrate-schema up")
		}
	}
	for table, index := range map[string]string{
		"promotion_invitations":          promotionInvitationPendingIndex,
		"promotion_rate_change_requests": promotionRateChangePendingIndex,
		"promotion_binding_histories":    promotionBindingHistoryOpenIndex,
	} {
		if !db.Migrator().HasIndex(table, index) {
			return fmt.Errorf("二级推广待处理唯一索引 %s 缺失", index)
		}
	}
	return nil
}
