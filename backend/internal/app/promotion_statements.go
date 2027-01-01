package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"math/big"
	"mime/multipart"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionStatementView struct {
	model.PromotionStatement
	level2           bool
	CommissionYuan   string `json:"commissionYuan"`
	AdjustmentYuan   string `json:"adjustmentYuan"`
	CarryInYuan      string `json:"carryInYuan"`
	CarryOutYuan     string `json:"carryOutYuan"`
	NominalYuan      string `json:"nominalYuan"`
	CapReductionYuan string `json:"capReductionYuan"`
	PendingYuan      string `json:"pendingYuan"`
	DownlineYuan     string `json:"downlineYuan"`
	DownlinePending  bool   `json:"downlinePending"`
}
type PromotionSummaryView struct {
	model.PromotionSummary
	level2           bool
	CommissionYuan   string `json:"commissionYuan"`
	NominalYuan      string `json:"nominalYuan"`
	CapReductionYuan string `json:"capReductionYuan"`
	CapLimitYuan     string `json:"capLimitYuan"`
}
type PromotionRefundView struct {
	model.PromotionRefund
	level2         bool
	CommissionYuan string `json:"commissionYuan"`
	Included       bool   `json:"included"`
}
type PromotionStatementPage struct {
	Items []PromotionStatementView `json:"items"`
	Total int64                    `json:"total"`
}
type PromotionSummaryPage struct {
	Statement PromotionStatementView `json:"statement"`
	Items     []PromotionSummaryView `json:"items"`
	Total     int64                  `json:"total"`
}
type PromotionRefundPage struct {
	Items []PromotionRefundView `json:"items"`
	Total int64                 `json:"total"`
}
type PromotionRefundRequest struct {
	OrderID      string `json:"orderId"`
	RequestID    string `json:"requestId"`
	Microcredits string `json:"microcredits"`
	Reason       string `json:"reason"`
}
type PromotionPaidRequest struct {
	PayoutAccountID         string
	Version                 int64
	AmountCents             string
	PaidAt                  string
	Method, Reference, Note string
}

func promotionNumber(value string) (string, error) {
	n, ok := new(big.Int).SetString(value, 10)
	if !ok {
		return "", errors.New("推广账单金额无效")
	}
	return promotionYuan(n), nil
}

func promotionStatementView(row model.PromotionStatement) (PromotionStatementView, error) {
	view := PromotionStatementView{PromotionStatement: row, DownlinePending: row.DownlinePending}
	for _, v := range []struct {
		raw string
		out *string
	}{
		{row.CommissionNumerator, &view.CommissionYuan}, {row.AdjustmentNumerator, &view.AdjustmentYuan},
		{row.CarryInNumerator, &view.CarryInYuan}, {row.CarryOutNumerator, &view.CarryOutYuan},
		{row.NominalNumerator, &view.NominalYuan}, {row.CapReductionNumerator, &view.CapReductionYuan}, {row.PendingNumerator, &view.PendingYuan},
		{row.DownlineNumerator, &view.DownlineYuan},
	} {
		n, err := promotionNumber(v.raw)
		if err != nil {
			return view, err
		}
		*v.out = n
	}
	return view, nil
}

func promotionPageValid(page, size int) error {
	if page < 1 || page > 10000 || size < 1 || size > 50 {
		return BadAuthRequest("分页范围无效，每页最多50项")
	}
	return nil
}

func promotionStatementError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Forbidden("无权访问该推广账单")
	}
	var rule *repository.PromotionRuleError
	if errors.As(err, &rule) {
		return BadAuthRequest(rule.Message)
	}
	return err
}

func (s *Service) PromotionStatementList(actor *model.User, partnerID string, page, size int) (*PromotionStatementPage, error) {
	if err := s.promotionReadScope(actor, partnerID); err != nil {
		return nil, err
	}
	if err := promotionPageValid(page, size); err != nil {
		return nil, err
	}
	rows, total, err := s.repo.PromotionStatements(partnerID, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	result := &PromotionStatementPage{Items: []PromotionStatementView{}, Total: total}
	limited, err := s.promotionLimitedView(actor)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		v, err := promotionStatementView(row)
		if err != nil {
			return nil, err
		}
		v.level2 = limited
		result.Items = append(result.Items, v)
	}
	return result, nil
}

func (s *Service) promotionStatementScope(actor *model.User, id string) (*model.PromotionStatement, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	if actor.Status != model.UserStatusActive {
		return nil, Forbidden("账号不可用")
	}
	row, err := s.repo.PromotionStatement(id)
	if err != nil {
		return nil, promotionStatementError(err)
	}
	if err := s.promotionReadScope(actor, row.PartnerID); err != nil {
		return nil, err
	}
	return row, nil
}

func (s *Service) PromotionStatementDetails(actor *model.User, id string, page, size int) (*PromotionSummaryPage, error) {
	row, err := s.promotionStatementScope(actor, id)
	if err != nil {
		return nil, err
	}
	if err := promotionPageValid(page, size); err != nil {
		return nil, err
	}
	result := &PromotionSummaryPage{Items: []PromotionSummaryView{}}
	limited, err := s.promotionLimitedView(actor)
	if err != nil {
		return nil, err
	}
	// Metadata and rows are read from one snapshot to prevent a daily rebuild
	// exposing a new total with old rows (or vice versa).
	err = s.repo.ReadPromotionSnapshot(func(repo *repository.Repository) error {
		current, e := repo.PromotionStatement(id)
		if e != nil {
			return e
		}
		if current.PartnerID != row.PartnerID {
			return errors.New("账单归属变化")
		}
		view, e := promotionStatementView(*current)
		if e != nil {
			return e
		}
		items, total, e := repo.PromotionSummaryPage(id, size, (page-1)*size)
		if e != nil {
			return e
		}
		view.level2 = limited
		result.Statement, result.Total = view, total
		for _, item := range items {
			value, e := promotionNumber(item.CommissionNumerator)
			if e != nil {
				return e
			}
			nominal, e := promotionNumber(item.NominalNumerator)
			if e != nil {
				return e
			}
			reduction, e := promotionNumber(item.CapReductionNumerator)
			if e != nil {
				return e
			}
			limit, e := promotionNumber(item.CapLimitNumerator)
			if e != nil {
				return e
			}
			result.Items = append(result.Items, PromotionSummaryView{PromotionSummary: item, level2: limited, CommissionYuan: value, NominalYuan: nominal, CapReductionYuan: reduction, CapLimitYuan: limit})
		}
		return nil
	})
	return result, err
}

func (s *Service) PromotionStatementRefunds(actor *model.User, id string, page, size int) (*PromotionRefundPage, error) {
	row, err := s.promotionStatementScope(actor, id)
	if err != nil {
		return nil, err
	}
	if err := promotionPageValid(page, size); err != nil {
		return nil, err
	}
	result := &PromotionRefundPage{Items: []PromotionRefundView{}}
	limited, err := s.promotionLimitedView(actor)
	if err != nil {
		return nil, err
	}
	err = s.repo.ReadPromotionSnapshot(func(repo *repository.Repository) error {
		current, e := repo.PromotionStatement(id)
		if e != nil {
			return e
		}
		items, total, e := repo.PromotionAdjustments(row.PartnerID, row.Month, size, (page-1)*size)
		if e != nil {
			return e
		}
		result.Total = total
		for _, item := range items {
			value, e := promotionNumber(item.CommissionNumerator)
			if e != nil {
				return e
			}
			included := !item.CalculationPending && item.EffectiveAt.Before(current.CutoffAt) && !item.CreatedAt.After(current.CalculatedAt)
			result.Items = append(result.Items, PromotionRefundView{PromotionRefund: item, level2: limited, CommissionYuan: value, Included: included})
		}
		return nil
	})
	return result, err
}

func (s *Service) RefreshPromotionStatement(actor *model.User, partnerID, month string) (*PromotionStatementView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	start, _, err := promotionMonthBounds(month)
	if err != nil {
		return nil, err
	}
	if start.After(time.Now()) {
		return nil, BadAuthRequest("不能生成未来月份账单")
	}
	row, err := s.repo.RefreshPromotionMonth(partnerID, month, time.Now())
	if err != nil {
		return nil, promotionStatementError(err)
	}
	view, err := promotionStatementView(*row)
	return &view, err
}

func (s *Service) ApprovePromotionMonth(actor *model.User, id string, version int64) (*PromotionStatementView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	row, err := s.repo.ApprovePromotionStatement(actor.ID, id, version, time.Now())
	if err != nil {
		return nil, promotionStatementError(err)
	}
	view, err := promotionStatementView(*row)
	return &view, err
}

const promotionProofMax = 2 * 1024 * 1024

func promotionProof(header *multipart.FileHeader) (model.PromotionProof, error) {
	if header == nil || header.Size <= 0 || header.Size > promotionProofMax {
		return model.PromotionProof{}, BadAuthRequest("凭证应为不超过2MB的PNG或JPEG图片")
	}
	file, err := header.Open()
	if err != nil {
		return model.PromotionProof{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, promotionProofMax+1))
	if err != nil {
		return model.PromotionProof{}, err
	}
	if len(data) > promotionProofMax {
		return model.PromotionProof{}, BadAuthRequest("凭证超过2MB")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 16_000_000 {
		return model.PromotionProof{}, BadAuthRequest("凭证图片无效或尺寸过大")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return model.PromotionProof{}, BadAuthRequest("凭证图片无法读取")
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		return model.PromotionProof{}, err
	}
	if encoded.Len() > 4*1024*1024 {
		return model.PromotionProof{}, BadAuthRequest("凭证图片处理后过大，请缩小图片")
	}
	hash := sha256.Sum256(encoded.Bytes())
	return model.PromotionProof{MimeType: "image/png", SHA256: hex.EncodeToString(hash[:]), Data: encoded.Bytes()}, nil
}

func (s *Service) RecordPromotionPayment(actor *model.User, id string, req PromotionPaidRequest, header *multipart.FileHeader) (*PromotionStatementView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	amount, err := strconv.ParseInt(req.AmountCents, 10, 64)
	if err != nil || amount <= 0 || req.Version < 1 {
		return nil, BadAuthRequest("实付金额或账单版本无效")
	}
	paidAt, err := time.Parse(time.RFC3339, req.PaidAt)
	if err != nil {
		return nil, BadAuthRequest("打款时间无效")
	}
	req.Method, req.Reference, req.Note = strings.TrimSpace(req.Method), strings.TrimSpace(req.Reference), strings.TrimSpace(req.Note)
	if req.Method == "" || req.Reference == "" || utf8.RuneCountInString(req.Method) > 40 || utf8.RuneCountInString(req.Reference) > 120 || utf8.RuneCountInString(req.Note) > 500 {
		return nil, BadAuthRequest("请填写支付方式和流水号；字段长度超限")
	}
	var proof model.PromotionProof
	if header != nil {
		proof, err = promotionProof(header)
		if err != nil {
			return nil, err
		}
	}
	row, err := s.repo.PayPromotionStatement(actor.ID, id, repository.PromotionPayment{PayoutAccountID: req.PayoutAccountID, Version: req.Version, AmountCents: amount, PaidAt: paidAt, Method: req.Method, Reference: req.Reference, Note: req.Note, Proof: proof}, time.Now())
	if err != nil {
		return nil, promotionStatementError(err)
	}
	view, err := promotionStatementView(*row)
	return &view, err
}

func (s *Service) ReadPromotionProof(actor *model.User, id string) (*model.PromotionProof, error) {
	row, err := s.promotionStatementScope(actor, id)
	if err != nil {
		return nil, err
	}
	if row.Status != model.PromotionPaid {
		return nil, Forbidden("此账单尚无打款凭证")
	}
	proof, err := s.repo.PromotionPaymentProof(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("此账单未上传打款凭证")
	}
	return proof, err
}

func (s *Service) RefundPromotionOrder(actor *model.User, partnerID string, req PromotionRefundRequest) (*PromotionRefundView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	req.OrderID, req.RequestID, req.Reason = strings.TrimSpace(req.OrderID), strings.TrimSpace(req.RequestID), strings.TrimSpace(req.Reason)
	amount, err := strconv.ParseInt(req.Microcredits, 10, 64)
	if err != nil || amount <= 0 || req.OrderID == "" || req.RequestID == "" || len(req.RequestID) > 80 || len(req.OrderID) > 80 || req.Reason == "" || utf8.RuneCountInString(req.Reason) > 500 {
		return nil, BadAuthRequest("退款订单、金额、原因或请求编号无效")
	}
	row, err := s.repo.RefundPromotionConsumption(actor.ID, partnerID, req.OrderID, req.RequestID, req.Reason, amount, time.Now())
	if err != nil {
		if errors.Is(err, repository.ErrPromotionRefundOwner) {
			return nil, Forbidden(err.Error())
		}
		return nil, promotionStatementError(err)
	}
	value, err := promotionNumber(row.CommissionNumerator)
	return &PromotionRefundView{PromotionRefund: *row, CommissionYuan: value}, err
}

func (s *Service) startPromotionWorker(ctx context.Context) {
	s.runWorkerLoop(func(ctx context.Context) {
		run := func() {
			operation, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if err := s.repo.WithContext(operation).RunPromotionDaily(time.Now()); err != nil && ctx.Err() == nil {
				slog.Error("promotion daily summary failed", "error", err)
			}
		}
		run()
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	})
}
