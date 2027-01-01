package repository

import (
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/model"
)

type PromotionParameterValue struct {
	RateBasisPoints int64     `json:"rateBasisPoints"`
	CapBasisPoints  *int64    `json:"capBasisPoints"`
	StartsAt        time.Time `json:"startsAt"`
}
type PromotionDownlineParameters struct {
	PartnerID     string
	Label         string
	Enabled       bool
	AccountActive bool
	Current       *PromotionParameterValue
	Scheduled     *PromotionParameterValue
	Requests      []model.PromotionRateChangeRequest
}
type PromotionDownlineSnapshot struct {
	Items              []PromotionDownlineParameters
	MaxRateBasisPoints int64
	MaxCapBasisPoints  *int64
}

// Read rates as intervals, not partner.rate_basis_points or the newest open
// interval: an approved future interval must never masquerade as current.
func (r *Repository) PromotionDownlineParameterSnapshot(parentID string, now time.Time) (*PromotionDownlineSnapshot, error) {
	result := &PromotionDownlineSnapshot{Items: []PromotionDownlineParameters{}}
	err := r.db.Transaction(func(tx *gorm.DB) error {
		parent, err := activeLevel1(tx, parentID)
		if err != nil {
			return err
		}
		result.MaxRateBasisPoints = parent.RateBasisPoints
		var policy model.PromotionCapPolicy
		err = tx.Order("version DESC").First(&policy).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil {
			cap := policy.ProfitBasisPoints
			result.MaxCapBasisPoints = &cap
		}
		var children []struct {
			UserID  string
			Label   string
			Enabled bool
			Status  model.UserStatus
		}
		if err := tx.Table("promotion_partners AS p").Select("p.user_id, u.username AS label, p.enabled, u.status").Joins("JOIN users u ON u.id = p.user_id").Where("p.parent_partner_id = ? AND p.level = 2", parentID).Order("p.user_id").Scan(&children).Error; err != nil {
			return err
		}
		for _, child := range children {
			item := PromotionDownlineParameters{PartnerID: child.UserID, Label: child.Label, Enabled: child.Enabled, AccountActive: child.Status == model.UserStatusActive, Requests: []model.PromotionRateChangeRequest{}}
			var rates []model.PromotionRate
			if err := tx.Where("partner_id = ?", child.UserID).Order("starts_at").Find(&rates).Error; err != nil {
				return err
			}
			for _, rate := range rates {
				if rate.EndsAt != nil && !rate.EndsAt.After(rate.StartsAt) {
					continue
				}
				value := &PromotionParameterValue{RateBasisPoints: rate.RateBasisPoints, CapBasisPoints: rate.CapBasisPoints, StartsAt: rate.StartsAt}
				if !rate.StartsAt.After(now) && (rate.EndsAt == nil || now.Before(*rate.EndsAt)) {
					item.Current = value
				}
				if rate.StartsAt.After(now) && (item.Scheduled == nil || rate.StartsAt.Before(item.Scheduled.StartsAt)) {
					item.Scheduled = value
				}
			}
			if err := tx.Where("l1_partner_id = ? AND l2_partner_id = ?", parentID, child.UserID).Order("created_at DESC, id DESC").Find(&item.Requests).Error; err != nil {
				return err
			}
			result.Items = append(result.Items, item)
		}
		return nil
	})
	return result, err
}
