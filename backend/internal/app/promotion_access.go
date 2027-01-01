package app

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionAccessView struct {
	Enabled                bool                                 `json:"enabled"`
	Role                   string                               `json:"role"`
	UserID                 string                               `json:"userId"`
	ParentPartnerID        *string                              `json:"parentPartnerId,omitempty"`
	PendingInvitationCount int                                  `json:"pendingInvitationCount"`
	Downlines              []repository.PromotionDownlineOption `json:"downlines"`
}

func (s *Service) PromotionAccessDetails(actor *model.User) (*PromotionAccessView, error) {
	if err := requireActiveUser(actor); err != nil {
		return nil, err
	}
	enabled, err := s.PromotionAccess(actor)
	if err != nil {
		return nil, err
	}
	view := &PromotionAccessView{Enabled: enabled, Role: "none", UserID: actor.ID, Downlines: []repository.PromotionDownlineOption{}}
	partner, err := s.repo.PromotionPartner(actor.ID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil {
		if partner.Level == 2 {
			view.Role = "l2"
			view.ParentPartnerID = partner.ParentPartnerID
		} else {
			view.Role = "l1"
		}
		if enabled && partner.Level == 1 {
			view.Downlines, err = s.repo.PromotionActiveDownlines(actor.ID)
			if err != nil {
				return nil, err
			}
		}
	}
	invitations, err := s.repo.PromotionInvitationsForInvitee(actor.ID)
	if err != nil {
		return nil, err
	}
	view.PendingInvitationCount = len(invitations)
	return view, nil
}
