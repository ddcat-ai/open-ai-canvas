package repository

import (
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Read only the immutable attribution and debit fields. In particular, never
// fall back to the employee or to today's company binding for a missing snapshot.
type PromotionDebitSnapshot struct {
	OrderID            string
	SubjectKey         string `json:"-"`
	AttributionState   string
	ActualMicrocredits int64
	SettledAt          time.Time
}

func readPromotionDebits(q *gorm.DB, limit, offset int) ([]PromotionDebitSnapshot, int64, error) {
	q = q.Model(&model.BillingOrder{}).Where("status = ? AND actual_amount_microcredits > 0", model.BillingStatusSettled)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []PromotionDebitSnapshot
	err := q.Select("id AS order_id, promotion_subject_key AS subject_key, promotion_attribution_state AS attribution_state, actual_amount_microcredits AS actual_microcredits, settled_at").Order("settled_at_ns DESC, id ASC").Limit(limit).Offset(offset).Scan(&rows).Error
	return rows, total, err
}

func (r *Repository) PromotionStatementDebits(id string, limit, offset int) (rows []PromotionDebitSnapshot, total int64, err error) {
	err = r.ReadPromotionSnapshot(func(tx *Repository) error {
		var period model.PromotionStatement
		if err := tx.db.Select("partner_id, month, cutoff_at").First(&period, "id = ?", id).Error; err != nil {
			return err
		}
		start, end, err := promotionBounds(period.Month)
		if err != nil {
			return err
		}
		if period.CutoffAt.Before(end) {
			end = period.CutoffAt
		}
		q := tx.db.Where("promotion_attribution_state = 'bound' AND promotion_partner_id = ? AND settled_at_ns >= ? AND settled_at_ns < ?", period.PartnerID, start.UnixNano(), end.UnixNano())
		rows, total, err = readPromotionDebits(q, limit, offset)
		return err
	})
	return
}

func (r *Repository) PromotionReviewDebits(limit, offset int) (rows []PromotionDebitSnapshot, total int64, err error) {
	err = r.ReadPromotionSnapshot(func(tx *Repository) error {
		var readErr error
		rows, total, readErr = readPromotionDebits(tx.db.Where("promotion_attribution_state = 'review'"), limit, offset)
		return readErr
	})
	return
}
