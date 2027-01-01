package repository

import (
	"time"
	"yingce/backend/internal/model"
)

type PromotionAdminHistoryRow struct {
	PromotionCompanySubject `gorm:"-"`
	ID                      string     `json:"id"`
	CustomerID              string     `json:"customerId,omitempty"`
	CustomerLabel           string     `json:"customerLabel"`
	PartnerID               string     `json:"partnerId"`
	StartsAt                time.Time  `json:"startsAt"`
	EndsAt                  *time.Time `json:"endsAt"`
	Operator                string     `json:"operator"`
	Reason                  string     `json:"reason"`
	State                   string     `json:"state"`
}

// Include every interval for customers ever owned by this partner, so a
// transfer out remains discoverable without mistaking the original binding for ownership.
func (r *Repository) PromotionAdminOwnershipHistory(partnerID string, now time.Time) ([]PromotionAdminHistoryRow, error) {
	var partner model.PromotionPartner
	if err := r.db.First(&partner, "user_id = ?", partnerID).Error; err != nil {
		return nil, err
	}
	items := []PromotionAdminHistoryRow{}
	customers := r.db.Model(&model.PromotionBindingHistory{}).Select("user_id").Where("partner_id = ?", partnerID)
	err := r.db.Table("promotion_binding_histories AS h").Select("h.id, h.user_id AS customer_id, b.customer_label, h.partner_id, h.starts_at, h.ends_at, h.operator, h.reason").Joins("LEFT JOIN promotion_bindings b ON b.user_id = h.user_id").Where("h.user_id IN (?)", customers).Order("h.user_id, h.starts_at, h.id").Scan(&items).Error
	if err != nil {
		return nil, err
	}
	for i := range items {
		row := &items[i]
		row.PromotionCompanySubject = promotionCompanySubject(row.CustomerID, row.CustomerLabel)
		if row.CompanyID != "" {
			row.CustomerID = ""
		}
		row.State = "history"
		if row.EndsAt != nil && !row.EndsAt.After(row.StartsAt) {
			continue
		}
		if row.StartsAt.After(now) {
			row.State = "scheduled"
		} else if row.EndsAt == nil || now.Before(*row.EndsAt) {
			row.State = "current"
		}
	}
	return items, nil
}
