package app

import (
	"errors"
	"gorm.io/gorm"
	"mime/multipart"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionPayoutRequest struct {
	Version                       int64
	Method, Holder, Account, Bank string
}

func (s *Service) requirePromotionPartner(actor *model.User) error {
	allowed, err := s.PromotionAccess(actor)
	if err != nil {
		return err
	}
	if !allowed {
		return Forbidden("尚未开通推广资格")
	}
	return nil
}

func (s *Service) ReadPromotionPayout(actor *model.User, partner, id string, image bool) (*model.PromotionPayoutAccount, error) {
	if err := s.promotionReadScope(actor, partner); err != nil {
		return nil, err
	}
	row, err := s.repo.PromotionPayoutAccount(partner, id, image)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if id == "" && !image {
			return nil, nil
		}
		return nil, NotFound("收款资料不存在")
	}
	if err == nil && image && !row.HasImage {
		return nil, NotFound("未上传收款码")
	}
	return row, err
}

func (s *Service) SubmitPromotionPayout(actor *model.User, req PromotionPayoutRequest, file *multipart.FileHeader) (*model.PromotionPayoutAccount, error) {
	if err := s.requirePromotionPartner(actor); err != nil {
		return nil, err
	}
	req.Holder, req.Account, req.Bank = strings.TrimSpace(req.Holder), strings.TrimSpace(req.Account), strings.TrimSpace(req.Bank)
	if req.Version < 0 || req.Holder == "" || utf8.RuneCountInString(req.Holder) > 120 || utf8.RuneCountInString(req.Account) > 120 || utf8.RuneCountInString(req.Bank) > 120 {
		return nil, BadAuthRequest("请填写有效的收款人信息，每项不超过120字")
	}
	switch req.Method {
	case "alipay", "wechat":
		req.Bank = ""
		if req.Account == "" && file == nil {
			return nil, BadAuthRequest("请填写收款账号或上传收款二维码")
		}
	case "bank":
		if req.Bank == "" || len(req.Account) < 8 || len(req.Account) > 40 {
			return nil, BadAuthRequest("请填写开户银行及8至40位银行卡号或转账账户")
		}
		for _, ch := range req.Account {
			if ch < '0' || ch > '9' {
				return nil, BadAuthRequest("银行卡号或银行转账账户应仅包含数字")
			}
		}
		if file != nil {
			return nil, BadAuthRequest("银行转账无需上传收款码")
		}
	default:
		return nil, BadAuthRequest("请选择支付宝、微信或银行转账")
	}
	row := model.PromotionPayoutAccount{Method: req.Method, Holder: req.Holder, Account: req.Account, Bank: req.Bank}
	if file != nil {
		image, err := promotionProof(file)
		if err != nil {
			return nil, err
		}
		row.ImageData, row.HasImage = image.Data, true
	}
	result, err := s.repo.SubmitPromotionPayout(actor.ID, req.Version, row)
	return result, promotionStatementError(err)
}

func (s *Service) ReviewPromotionPayout(actor *model.User, partner, id, status, note string) (*model.PromotionPayoutAccount, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	if id == "" || (status != "approved" && status != "rejected") || utf8.RuneCountInString(note) > 500 || (status == "rejected" && note == "") {
		return nil, BadAuthRequest("请选择审核结果，退回时必须填写原因（最多500字）")
	}
	row, err := s.repo.ReviewPromotionPayout(actor.ID, partner, id, status, note)
	return row, promotionStatementError(err)
}

func (s *Service) ReadPromotionNotice(actor *model.User) (*repository.PromotionNotice, error) {
	if err := s.requirePromotionPartner(actor); err != nil {
		return nil, err
	}
	return s.repo.PromotionNotice(actor.ID)
}
func (s *Service) AcceptPromotionNotice(actor *model.User, token string, confirmed bool) (*repository.PromotionNotice, error) {
	if err := s.requirePromotionPartner(actor); err != nil {
		return nil, err
	}
	if !confirmed || token == "" || len(token) > 100 {
		return nil, BadAuthRequest("请勾选并确认推广收益规则告知书")
	}
	n, err := s.repo.AcceptPromotionNotice(actor.ID, token)
	return n, promotionStatementError(err)
}
