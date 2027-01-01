package app

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionTransferRequest struct {
	CustomerID      string `json:"customerId"`
	TargetPartnerID string `json:"targetPartnerId"`
	RequestID       string `json:"requestId"`
	Reason          string `json:"reason"`
}

type PromotionTransferView struct {
	ID              string    `json:"id"`
	CustomerID      string    `json:"customerId"`
	TargetPartnerID string    `json:"targetPartnerId"`
	EffectiveAt     time.Time `json:"effectiveAt"`
}

func (s *Service) requirePromotionTransferActor(actor *model.User) error {
	if err := requireActiveUser(actor); err != nil {
		return err
	}
	partner, err := s.repo.PromotionPartner(actor.ID)
	if err != nil || !partner.Enabled {
		return Forbidden("仅已开通推广资格的用户可以操作客户")
	}
	if partner.Level != 1 && partner.Level != 2 {
		return Forbidden("推广关系无效")
	}
	return nil
}

func (s *Service) TransferPromotionCustomer(actor *model.User, req PromotionTransferRequest) (*PromotionTransferView, error) {
	if err := s.requirePromotionTransferActor(actor); err != nil {
		return nil, err
	}
	req.CustomerID = strings.TrimSpace(req.CustomerID)
	req.TargetPartnerID = strings.TrimSpace(req.TargetPartnerID)
	req.RequestID = strings.TrimSpace(req.RequestID)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.CustomerID == "" || strings.HasPrefix(req.CustomerID, "co:") || len(req.CustomerID) > 36 || req.TargetPartnerID == "" || strings.HasPrefix(req.TargetPartnerID, "co:") || len(req.TargetPartnerID) > 36 || req.RequestID == "" || len(req.RequestID) > 80 || utf8.RuneCountInString(req.Reason) > 120 {
		return nil, BadAuthRequest("转接客户、目标、请求编号或备注无效")
	}
	row, err := s.repo.TransferPromotionCustomer(actor.ID, req.CustomerID, req.TargetPartnerID, req.RequestID, req.Reason, promotionL2Now())
	if errors.Is(err, repository.ErrPromotionTransferConflict) {
		return nil, kernel.NewAppError(kernel.CodeConflict, err.Error())
	}
	if err != nil {
		return nil, promotionL2Error(err)
	}
	return &PromotionTransferView{ID: row.ID, CustomerID: row.UserID, TargetPartnerID: row.PartnerID, EffectiveAt: row.StartsAt}, nil
}

func (s *Service) PromotionMyCustomers(actor *model.User) ([]repository.PromotionTransferCustomer, error) {
	if err := s.requirePromotionTransferActor(actor); err != nil {
		return nil, err
	}
	items, err := s.repo.PromotionTransferCustomers(actor.ID, promotionL2Now())
	return items, promotionL2Error(err)
}

func (s *Service) requirePromotionCompanyAdmin(actor *model.User) error {
	if err := requireActiveUser(actor); err != nil {
		return err
	}
	return s.RequireAdmin(actor)
}

func (s *Service) AdminPromotionCompanies(actor *model.User) ([]repository.PromotionCompanyOption, error) {
	if err := s.requirePromotionCompanyAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.PromotionCompanyOptions()
}

func (s *Service) TransferPromotionCompany(actor *model.User, companyID, expected, target, reason string) error {
	if err := s.requirePromotionCompanyAdmin(actor); err != nil {
		return err
	}
	expected, target, reason = strings.TrimSpace(expected), strings.TrimSpace(target), strings.TrimSpace(reason)
	if model.PromotionCompanyKey(companyID) == "" || expected == "" || target == "" || expected == target || strings.HasPrefix(expected, "co:") || strings.HasPrefix(target, "co:") || len(expected) > 36 || len(target) > 36 || reason == "" || utf8.RuneCountInString(reason) > 120 {
		return BadAuthRequest("请选择公司、当前和目标推广人，并填写不超过120字的转移原因")
	}
	err := s.repo.TransferPromotionCompany(actor.ID, companyID, expected, target, reason)
	if errors.Is(err, repository.ErrPromotionTransferConflict) {
		return kernel.NewAppError(kernel.CodeConflict, "公司归属已变更，请刷新后重试")
	}
	return promotionWriteError(err)
}
