package repository

import (
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// PromotionBindingHistoryBindReason marks the open interval written together
// with a new promotion_bindings row.
const PromotionBindingHistoryBindReason = "bind:admin"

// promotionOwnership is one customer's ownership interval [StartsAt, EndsAt)
// for a partner, with the customer's current label. EndsAt nil means open.
type promotionOwnership struct {
	SnapshotPartner string
	UserID          string
	CustomerLabel   string
	StartsAt        time.Time
	EndsAt          *time.Time
}

func (o promotionOwnership) contains(at time.Time) bool {
	return !at.Before(o.StartsAt) && (o.EndsAt == nil || at.Before(*o.EndsAt))
}

// promotionOwnershipIntervals loads all ownership intervals of a partner in a
// single query. Historical SQLite rows can mix UTC and local offsets, so time
// comparisons happen in Go rather than as SQL text comparisons.
func promotionOwnershipIntervals(tx *gorm.DB, partnerID string) ([]promotionOwnership, error) {
	rows := []promotionOwnership{}
	err := tx.Table("promotion_binding_histories AS h").
		Select("h.user_id, COALESCE(b.customer_label, '') AS customer_label, h.starts_at, h.ends_at").
		Joins("LEFT JOIN promotion_bindings b ON b.user_id = h.user_id").
		Where("h.partner_id = ?", partnerID).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].UserID != rows[j].UserID {
			return rows[i].UserID < rows[j].UserID
		}
		return rows[i].StartsAt.Before(rows[j].StartsAt)
	})
	for i := range rows {
		if rows[i].EndsAt != nil && rows[i].EndsAt.Before(rows[i].StartsAt) {
			return nil, promotionRule("推广归属历史无效")
		}
		if i > 0 && rows[i-1].UserID == rows[i].UserID && (rows[i-1].EndsAt == nil || rows[i-1].EndsAt.After(rows[i].StartsAt)) {
			return nil, promotionRule("推广归属历史重叠")
		}
	}
	return rows, nil
}

// promotionOrderOwnership reports whether the order's customer belonged to
// partnerID at the order's settlement time. known is false when the customer
// has never belonged to the partner at all.
func promotionOrderOwnership(tx *gorm.DB, partnerID string, order model.BillingOrder) (owned, known bool, err error) {
	subject, frozen := promotionReportIdentity(order)
	if subject == "" {
		return false, false, nil
	}
	if frozen != "" {
		return frozen == partnerID && order.SettledAt != nil, frozen == partnerID, nil
	}
	var history []model.PromotionBindingHistory
	if err := tx.Where("user_id = ? AND partner_id = ?", subject, partnerID).Find(&history).Error; err != nil {
		return false, false, err
	}
	if len(history) == 0 {
		return false, false, nil
	}
	if order.SettledAt == nil {
		return false, true, nil
	}
	for _, h := range history {
		if (promotionOwnership{StartsAt: h.StartsAt, EndsAt: h.EndsAt}).contains(*order.SettledAt) {
			return true, true, nil
		}
	}
	return false, true, nil
}

// isPromotionOpenHistoryConflict matches the open-interval unique index
// violation on SQLite ("UNIQUE constraint failed") and PostgreSQL ("duplicate
// key value violates unique constraint ... idx_promotion_binding_history_open_user").
func isPromotionOpenHistoryConflict(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "idx_promotion_binding_history_open_user") ||
		(strings.Contains(message, "promotion_binding_histories") && (strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key")))
}

// promotionCustomerHistoryUsers is a subquery of every customer that has ever
// belonged to partnerID, for row locks that must cover settlement customers.
func promotionCustomerHistoryUsers(tx *gorm.DB, partnerID string) *gorm.DB {
	return tx.Model(&model.PromotionBindingHistory{}).Select("user_id").Where("partner_id = ?", partnerID)
}
