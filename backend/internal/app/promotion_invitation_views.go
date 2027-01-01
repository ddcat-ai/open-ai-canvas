package app

import (
	"time"
	"yingce/backend/internal/model"
)

// InvitationView deliberately excludes both account IDs and financial parameters.
type PromotionInvitationView struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"createdAt"`
	RespondedAt *time.Time `json:"respondedAt,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
}

func PromotionInvitationResponse(row *model.PromotionInvitation) PromotionInvitationView {
	return PromotionInvitationView{row.ID, row.Status, row.CreatedAt, row.RespondedAt, row.RevokedAt}
}
func (s *Service) PromotionInvitationListView(actor *model.User, sent bool) ([]PromotionInvitationView, error) {
	var rows []model.PromotionInvitation
	var err error
	if sent {
		rows, err = s.PromotionSentInvitations(actor)
	} else {
		rows, err = s.PromotionMyInvitations(actor)
	}
	if err != nil {
		return nil, err
	}
	items := make([]PromotionInvitationView, 0, len(rows))
	for i := range rows {
		items = append(items, PromotionInvitationResponse(&rows[i]))
	}
	return items, nil
}
