package app

import (
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) AdminPromotionOwnershipHistory(actor *model.User, partnerID string) ([]repository.PromotionAdminHistoryRow, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	rows, err := s.repo.PromotionAdminOwnershipHistory(strings.TrimSpace(partnerID), promotionL2Now())
	return rows, promotionL2Error(err)
}
