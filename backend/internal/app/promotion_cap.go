package app

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionCapRequest struct {
	Enabled           bool  `json:"enabled"`
	ProfitBasisPoints int64 `json:"profitBasisPoints"`
	Version           int64 `json:"version"`
}
type PromotionCostRequest struct {
	OrderID      string `json:"orderId"`
	Microcredits string `json:"microcredits"`
	Reason       string `json:"reason"`
}
type PromotionPendingCostPage struct {
	Items []repository.PromotionPendingCost `json:"items"`
	Total int64                             `json:"total"`
}

func (s *Service) ReadPromotionCapPolicy(actor *model.User) (*model.PromotionCapPolicy, error) {
	if err := s.RequireAdmin(actor); err != nil {
		allowed, e := s.PromotionAccess(actor)
		if e != nil {
			return nil, e
		}
		if !allowed {
			return nil, Forbidden("无权访问推广规则")
		}
		limited, e := s.promotionLimitedView(actor)
		if e != nil {
			return nil, e
		}
		if limited {
			return nil, Forbidden("二级推广人无权访问平台封顶规则")
		}
	}
	return s.repo.PromotionCapPolicy()
}
func (s *Service) SavePromotionCapPolicy(actor *model.User, req PromotionCapRequest) (*model.PromotionCapPolicy, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	p, err := s.repo.SavePromotionCapPolicy(actor.ID, req.Enabled, req.ProfitBasisPoints, req.Version, time.Now().UTC())
	return p, promotionStatementError(err)
}
func (s *Service) PromotionPendingCosts(actor *model.User, id string, page, size int) (*PromotionPendingCostPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if err := promotionPageValid(page, size); err != nil {
		return nil, err
	}
	row, err := s.promotionStatementScope(actor, id)
	if err != nil {
		return nil, err
	}
	items, total, err := s.repo.PromotionPendingCosts(row.PartnerID, row.Month, row.CutoffAt, size, (page-1)*size)
	return &PromotionPendingCostPage{items, total}, promotionStatementError(err)
}
func (s *Service) ResolvePromotionCost(actor *model.User, partner string, req PromotionCostRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	amount, err := strconv.ParseInt(req.Microcredits, 10, 64)
	req.OrderID, req.Reason = strings.TrimSpace(req.OrderID), strings.TrimSpace(req.Reason)
	if err != nil || amount < 0 || req.OrderID == "" || req.Reason == "" || utf8.RuneCountInString(req.Reason) > 200 {
		return BadAuthRequest("请填写有效的非负成本和不超过200字的核对依据")
	}
	return promotionStatementError(s.repo.ResolvePromotionCost(actor.ID, partner, req.OrderID, req.Reason, amount, time.Now().UTC()))
}
