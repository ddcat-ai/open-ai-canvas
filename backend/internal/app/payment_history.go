package app

import (
	"strings"
	"time"

	"yingce/backend/internal/model"
)

type MyPaymentOrderView struct {
	ID                  string                 `json:"id"`
	OrderKind           string                 `json:"orderKind"`
	Currency            string                 `json:"currency"`
	ProductKind         model.TopupProductKind `json:"productKind"`
	ProductName         string                 `json:"productName"`
	AmountFen           int64                  `json:"amountFen"`
	CreditsMicrocredits int64                  `json:"creditsMicrocredits"`
	Status              string                 `json:"status"`
	CreatedAt           time.Time              `json:"createdAt"`
	CreditedAt          *time.Time             `json:"creditedAt,omitempty"`
}

type MyPaymentOrdersPageView struct {
	Records  []MyPaymentOrderView `json:"records"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
}

var myPaymentOrderStatusGroups = map[string][]string{
	"paid":    {string(model.PaymentOrderCredited)},
	"pending": {string(model.PaymentOrderCreated), string(model.PaymentOrderPending), string(model.PaymentOrderClosing)},
	"closed":  {string(model.PaymentOrderClosed)},
	"failed":  {string(model.PaymentOrderCreateFailed)},
}

func (s *Service) MyPaymentOrdersPage(user *model.User, status string, page, pageSize int) (*MyPaymentOrdersPageView, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	page, limit := normalizeAdminPage(page, pageSize)
	status = strings.TrimSpace(status)
	var statuses []string
	if status != "" && status != "all" {
		group, ok := myPaymentOrderStatusGroups[status]
		if !ok {
			return nil, BadAuthRequest("未知的订单状态筛选")
		}
		statuses = group
	}
	items, total, err := s.repo.UserPaymentOrdersPage(user.ID, statuses, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	records := make([]MyPaymentOrderView, 0, len(items))
	for _, item := range items {
		kind := item.OrderKind
		if kind == "" {
			kind = model.PaymentOrderKindCredits
		}
		records = append(records, MyPaymentOrderView{
			ID: item.ID, OrderKind: string(kind), ProductName: item.ProductName,
			Currency: item.Currency, ProductKind: item.ProductKind, AmountFen: item.AmountFen, CreditsMicrocredits: item.CreditsMicrocredits,
			Status: string(item.Status), CreatedAt: item.CreatedAt, CreditedAt: item.CreditedAt,
		})
	}
	return &MyPaymentOrdersPageView{Records: records, Total: total, Page: page, PageSize: limit}, nil
}
