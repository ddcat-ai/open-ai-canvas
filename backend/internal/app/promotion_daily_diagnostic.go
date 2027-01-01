package app

import (
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) AdminPromotionDailyStatus(actor *model.User, partnerID string) (*repository.PromotionDailyStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	result, err := s.repo.PromotionDailyStatus(strings.TrimSpace(partnerID))
	return result, promotionStatementError(err)
}
