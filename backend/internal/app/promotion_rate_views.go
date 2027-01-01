package app

import (
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionRateChangeView struct {
	ID                 string     `json:"id"`
	L1PartnerID        string     `json:"l1PartnerId"`
	L2PartnerID        string     `json:"l2PartnerId"`
	OldRateBasisPoints int64      `json:"oldRateBasisPoints"`
	OldCapBasisPoints  int64      `json:"oldCapBasisPoints"`
	NewRateBasisPoints int64      `json:"newRateBasisPoints"`
	NewCapBasisPoints  int64      `json:"newCapBasisPoints"`
	Status             string     `json:"status"`
	ReviewNote         string     `json:"reviewNote"`
	CreatedAt          time.Time  `json:"createdAt"`
	ReviewedAt         *time.Time `json:"reviewedAt"`
	EffectiveAt        *time.Time `json:"effectiveAt"`
}

func PromotionRateChangeResponse(row *model.PromotionRateChangeRequest) PromotionRateChangeView {
	return PromotionRateChangeView{ID: row.ID, L1PartnerID: row.L1PartnerID, L2PartnerID: row.L2PartnerID, OldRateBasisPoints: row.OldRateBasisPoints, OldCapBasisPoints: row.OldCapBasisPoints, NewRateBasisPoints: row.NewRateBasisPoints, NewCapBasisPoints: row.NewCapBasisPoints, Status: row.Status, ReviewNote: row.ReviewNote, CreatedAt: row.CreatedAt, ReviewedAt: row.ReviewedAt, EffectiveAt: row.EffectiveAt}
}

type PromotionDownlineParameterView struct {
	PartnerID      string                              `json:"partnerId"`
	Label          string                              `json:"label"`
	Enabled        bool                                `json:"enabled"`
	AccountActive  bool                                `json:"accountActive"`
	Current        *repository.PromotionParameterValue `json:"current"`
	Scheduled      *repository.PromotionParameterValue `json:"scheduled"`
	Requests       []PromotionRateChangeView           `json:"requests"`
	CanSubmit      bool                                `json:"canSubmit"`
	DisabledReason string                              `json:"disabledReason"`
}
type PromotionDownlineParameterList struct {
	Items              []PromotionDownlineParameterView `json:"items"`
	MaxRateBasisPoints int64                            `json:"maxRateBasisPoints"`
	MaxCapBasisPoints  *int64                           `json:"maxCapBasisPoints"`
	AsOf               time.Time                        `json:"asOf"`
}

func (s *Service) PromotionMyDownlineParameters(actor *model.User) (*PromotionDownlineParameterList, error) {
	if err := s.requirePromotionLevel1(actor); err != nil {
		return nil, err
	}
	now := promotionL2Now()
	snapshot, err := s.repo.PromotionDownlineParameterSnapshot(actor.ID, now)
	if err != nil {
		return nil, promotionL2Error(err)
	}
	result := &PromotionDownlineParameterList{Items: []PromotionDownlineParameterView{}, MaxRateBasisPoints: snapshot.MaxRateBasisPoints, MaxCapBasisPoints: snapshot.MaxCapBasisPoints, AsOf: now}
	for _, row := range snapshot.Items {
		item := PromotionDownlineParameterView{PartnerID: row.PartnerID, Label: row.Label, Enabled: row.Enabled, AccountActive: row.AccountActive, Current: row.Current, Scheduled: row.Scheduled, Requests: []PromotionRateChangeView{}, CanSubmit: true}
		for _, request := range row.Requests {
			item.Requests = append(item.Requests, PromotionRateChangeResponse(&request))
			if request.Status == model.PromotionRateChangePending {
				item.DisabledReason = "已有待审批申请，可先撤回"
			}
		}
		if !row.Enabled || !row.AccountActive {
			item.DisabledReason = "二级推广人或账号已停用"
		} else if row.Current == nil {
			item.DisabledReason = "暂无当前生效参数"
		} else if snapshot.MaxCapBasisPoints == nil {
			item.DisabledReason = "请先由管理员配置全局毛利封顶"
		}
		item.CanSubmit = item.DisabledReason == ""
		result.Items = append(result.Items, item)
	}
	return result, nil
}
func (s *Service) AdminPromotionRateChangeViews(actor *model.User, status string) ([]PromotionRateChangeView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	switch status {
	case "", "pending", "approved", "rejected", "withdrawn", "superseded":
	default:
		return nil, BadAuthRequest("申请状态无效")
	}
	rows, err := s.AdminPromotionRateChanges(actor, status)
	if err != nil {
		return nil, err
	}
	items := make([]PromotionRateChangeView, 0, len(rows))
	for i := range rows {
		items = append(items, PromotionRateChangeResponse(&rows[i]))
	}
	return items, nil
}
