package app

import (
	"context"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionDebitView struct {
	OrderID            string    `json:"orderId"`
	PayerType          string    `json:"payerType"`
	CompanyID          string    `json:"companyId,omitempty"`
	AttributionState   string    `json:"attributionState"`
	ActualMicrocredits int64     `json:"actualMicrocredits,string"`
	SettledAt          time.Time `json:"settledAt"`
}

type PromotionDebitPage struct {
	Items []PromotionDebitView `json:"items"`
	Total int64                `json:"total"`
}

func promotionDebitPage(rows []repository.PromotionDebitSnapshot, total int64, err error) (*PromotionDebitPage, error) {
	if err != nil {
		return nil, promotionStatementError(err)
	}
	page := &PromotionDebitPage{Items: make([]PromotionDebitView, 0, len(rows)), Total: total}
	for _, row := range rows {
		v := PromotionDebitView{OrderID: row.OrderID, PayerType: "unknown", AttributionState: row.AttributionState, ActualMicrocredits: row.ActualMicrocredits, SettledAt: row.SettledAt}
		if company, ok := strings.CutPrefix(row.SubjectKey, "co:"); ok {
			if model.PromotionCompanyKey(company) == row.SubjectKey {
				v.PayerType, v.CompanyID = "company", company
			}
		} else if row.SubjectKey != "" {
			v.PayerType = "personal"
		}
		page.Items = append(page.Items, v)
	}
	return page, nil
}

func (s *Service) checkPromotionDebitAccess(actor *model.User, page, size int) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if actor.Status != model.UserStatusActive {
		return Forbidden("账号不可用")
	}
	return promotionPageValid(page, size)
}

func (s *Service) PromotionStatementDebits(ctx context.Context, actor *model.User, id string, page, size int) (*PromotionDebitPage, error) {
	if err := s.checkPromotionDebitAccess(actor, page, size); err != nil {
		return nil, err
	}
	return promotionDebitPage(s.repo.WithContext(ctx).PromotionStatementDebits(id, size, (page-1)*size))
}

func (s *Service) PromotionReviewDebits(ctx context.Context, actor *model.User, page, size int) (*PromotionDebitPage, error) {
	if err := s.checkPromotionDebitAccess(actor, page, size); err != nil {
		return nil, err
	}
	return promotionDebitPage(s.repo.WithContext(ctx).PromotionReviewDebits(size, (page-1)*size))
}
