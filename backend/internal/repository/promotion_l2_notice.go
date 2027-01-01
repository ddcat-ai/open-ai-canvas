package repository

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
	"yingce/backend/internal/model"
)

func (n PromotionNotice) MarshalJSON() ([]byte, error) {
	type full PromotionNotice
	if !n.level2 {
		return json.Marshal(full(n))
	}
	return json.Marshal(struct {
		Token                    string     `json:"token"`
		AcceptedAt               *time.Time `json:"acceptedAt"`
		Role                     string     `json:"role"`
		EffectiveRateBasisPoints int64      `json:"effectiveRateBasisPoints"`
		AsOf                     time.Time  `json:"asOf"`
	}{n.Token, n.AcceptedAt, "l2", n.RateBasisPoints, n.asOf})
}

// Derive both the display and opaque token from the same effective intervals.
func (r *Repository) promotionL2NoticeTerms(p *model.PromotionPartner, policy *model.PromotionCapPolicy, now time.Time) (string, int64, error) {
	if p.ParentPartnerID == nil {
		return "", 0, promotionRule("推广关系无效")
	}
	parent, err := activeLevel1(r.db, *p.ParentPartnerID)
	if err != nil {
		return "", 0, err
	}
	childRate, ok, err := promotionRateIntervalAt(r.db, p.UserID, now)
	if err != nil {
		return "", 0, err
	}
	if !ok || childRate.CapBasisPoints == nil {
		return "", 0, promotionRule("推广比例历史无效")
	}
	parentRate, ok, err := promotionRateIntervalAt(r.db, parent.UserID, now)
	if err != nil {
		return "", 0, err
	}
	if !ok {
		return "", 0, promotionRule("上级推广资格未开启")
	}
	raw := fmt.Sprintf("l2-notice-1:%s:%s:%d:%d:%s:%d:%d:%t:%d", p.UserID, childRate.ID, childRate.RateBasisPoints, *childRate.CapBasisPoints, parentRate.ID, parentRate.RateBasisPoints, policy.Version, policy.Enabled, policy.ProfitBasisPoints)
	return fmt.Sprintf("l2:%x", sha256.Sum256([]byte(raw))), min(childRate.RateBasisPoints, parentRate.RateBasisPoints), nil
}
