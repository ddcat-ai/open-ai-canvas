package repository

import (
	"time"
	"yingce/backend/internal/model"
)

type PromotionDownlineOption struct {
	PartnerID string `json:"partnerId"`
	Label     string `json:"label"`
}

func (r *Repository) PromotionActiveDownlines(parent string) ([]PromotionDownlineOption, error) {
	items := []PromotionDownlineOption{}
	err := r.db.Table("promotion_partners AS p").Select("p.user_id AS partner_id, u.username AS label").Joins("JOIN users u ON u.id = p.user_id").Where("p.parent_partner_id = ? AND p.level = 2 AND p.enabled = ? AND u.status = ?", parent, true, model.UserStatusActive).Order("p.user_id").Scan(&items).Error
	return items, err
}

// Read-side state mirrors the transactional rule; the write remains authoritative.
func promotionTransferAvailability(rows []model.PromotionBindingHistory, level int, now time.Time) (bool, string, time.Time) {
	effective := PromotionNextDayStart(now)
	for _, row := range rows {
		if row.StartsAt.After(now) {
			return false, "已有待生效转接", effective
		}
	}
	if level == 2 {
		month := effective.In(promotionZone).Format("2006-01")
		for _, row := range rows {
			if promotionIsL2Transfer(row) && row.StartsAt.In(promotionZone).Format("2006-01") == month {
				return false, "该客户在生效月份已由二级推广人转出一次", effective
			}
		}
	}
	return true, "", effective
}
