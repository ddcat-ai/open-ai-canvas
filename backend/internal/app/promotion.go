package app

import (
	"errors"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionPartnerRequest struct {
	UserID          string `json:"userId"`
	Enabled         bool   `json:"enabled"`
	RateBasisPoints int64  `json:"rateBasisPoints"`
	Version         int64  `json:"version"`
}
type PromotionBindingRequest struct {
	CompanyID     string `json:"companyId"`
	PartnerID     string `json:"partnerId"`
	UserID        string `json:"userId"`
	CustomerLabel string `json:"customerLabel"`
}
type PromotionPreview struct {
	Month                   string                 `json:"month"`
	Timezone                string                 `json:"timezone"`
	CalculatedAt            time.Time              `json:"calculatedAt"`
	Status                  string                 `json:"status"`
	Payable                 bool                   `json:"payable"`
	ConsumptionMicrocredits string                 `json:"consumptionMicrocredits"`
	CommissionYuan          string                 `json:"commissionYuan"`
	Items                   []PromotionPreviewItem `json:"items"`
}
type PromotionPreviewItem struct {
	CustomerLabel   string `json:"customerLabel"`
	RateBasisPoints int64  `json:"rateBasisPoints"`
	Microcredits    string `json:"microcredits"`
	OrderCount      int64  `json:"orderCount"`
	CommissionYuan  string `json:"commissionYuan"`
}

func (s *Service) PromotionAccess(user *model.User) (bool, error) {
	if user == nil {
		return false, Unauthorized("请先登录")
	}
	if user.Status != model.UserStatusActive {
		return false, Forbidden("账号不可用")
	}
	partner, err := s.repo.PromotionPartner(user.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return partner.Enabled, nil
}

// AdminPromotionPartner exposes hierarchy only on the administrator list.
type AdminPromotionPartner struct {
	model.PromotionPartner
	Level           int     `json:"level"`
	ParentPartnerID *string `json:"parentPartnerId"`
}

func (s *Service) AdminPromotionPartners(actor *model.User) ([]AdminPromotionPartner, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	partners, err := s.repo.PromotionPartners()
	if err != nil {
		return nil, err
	}
	items := make([]AdminPromotionPartner, 0, len(partners))
	for _, partner := range partners {
		items = append(items, AdminPromotionPartner{PromotionPartner: partner, Level: partner.Level, ParentPartnerID: partner.ParentPartnerID})
	}
	return items, nil
}

func (s *Service) ConfigurePromotionPartner(actor *model.User, req PromotionPartnerRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	req.UserID = strings.TrimSpace(req.UserID)
	if req.UserID == "" || req.RateBasisPoints < 0 || req.RateBasisPoints > 10000 || req.Version < 0 {
		return BadAuthRequest("用户、比例或版本无效")
	}
	return promotionWriteError(s.repo.SavePromotionPartner(actor.ID, req.UserID, req.Enabled, req.RateBasisPoints, req.Version))
}

func (s *Service) BindPromotionCustomer(actor *model.User, req PromotionBindingRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	req.UserID, req.PartnerID, req.CustomerLabel = strings.TrimSpace(req.UserID), strings.TrimSpace(req.PartnerID), strings.TrimSpace(req.CustomerLabel)
	req.CompanyID = strings.TrimSpace(req.CompanyID)
	if strings.HasPrefix(req.PartnerID, "co:") {
		return BadAuthRequest("推广人必须是个人账号")
	}
	if req.CompanyID != "" {
		if err := requireActiveUser(actor); err != nil {
			return err
		}
		if req.UserID != "" || model.PromotionCompanyKey(req.CompanyID) == "" || req.PartnerID == "" {
			return BadAuthRequest("请选择一个公司和归属推广人，不可同时选择个人客户")
		}
		return promotionWriteError(s.repo.BindPromotionCompany(actor.ID, req.PartnerID, req.CompanyID))
	}
	if req.UserID == "" || strings.HasPrefix(req.UserID, "co:") || req.PartnerID == "" || req.CustomerLabel == "" || utf8.RuneCountInString(req.CustomerLabel) > 120 {
		return BadAuthRequest("请选择客户和推广人，并填写不超过120字的客户名称")
	}
	return promotionWriteError(s.repo.BindPromotionCustomer(actor.ID, req.PartnerID, req.UserID, req.CustomerLabel))
}

func promotionWriteError(err error) error {
	if isPromotionLockConflict(err) {
		return kernel.NewAppError(kernel.CodeConflict, "操作冲突，请重试")
	}
	if errors.Is(err, repository.ErrPromotionBinding) || errors.Is(err, repository.ErrPromotionConflict) {
		return BadAuthRequest(err.Error())
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BadAuthRequest("用户不存在或推广资格未开启")
	}
	var rule *repository.PromotionRuleError
	if errors.As(err, &rule) {
		return BadAuthRequest(rule.Message)
	}
	return err
}

func (s *Service) promotionReadScope(actor *model.User, partnerID string) error {
	if actor == nil {
		return Unauthorized("请先登录")
	}
	if actor.Status != model.UserStatusActive {
		return Forbidden("账号不可用")
	}
	if actor.Role == model.UserRoleAdmin {
		return nil
	}
	if actor.ID != partnerID {
		return Forbidden("无权查看其他推广人的数据")
	}
	allowed, err := s.PromotionAccess(actor)
	if err != nil {
		return err
	}
	if !allowed {
		return Forbidden("尚未开通推广资格")
	}
	return nil
}

func (s *Service) PromotionCustomers(actor *model.User, partnerID string) ([]repository.PromotionAdminCustomer, error) {
	// Raw bindings contain account and operator IDs. Partners receive only the
	// customer labels and aggregates exposed by PromotionMonthPreview.
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if err := s.promotionReadScope(actor, partnerID); err != nil {
		return nil, err
	}
	return s.repo.PromotionAdminCustomers(partnerID)
}

func (s *Service) PromotionMonthPreview(actor *model.User, partnerID, month string) (*PromotionPreview, error) {
	if err := s.promotionReadScope(actor, partnerID); err != nil {
		return nil, err
	}
	start, end, err := promotionMonthBounds(month)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.PromotionConsumption(partnerID, start, end)
	if err != nil {
		return nil, err
	}
	result, err := buildPromotionPreview(month, items)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func promotionMonthBounds(month string) (time.Time, time.Time, error) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	start, err := time.ParseInLocation("2006-01", month, zone)
	if err != nil || start.Format("2006-01") != month || start.Year() < 2020 || start.Year() > time.Now().In(zone).Year()+1 {
		return time.Time{}, time.Time{}, BadAuthRequest("月份格式应为 YYYY-MM")
	}
	return start.UTC(), start.AddDate(0, 1, 0).UTC(), nil
}

// 1 yuan = 10 * 1,000,000 microcredits; rates use 1/10,000.
// Accumulate integer numerators without per-call rounding or float conversion.
func promotionYuan(numerator *big.Int) string {
	return new(big.Rat).SetFrac(numerator, big.NewInt(100_000_000_000)).FloatString(11)
}

func buildPromotionPreview(month string, rows []repository.PromotionConsumption) (*PromotionPreview, error) {
	result := &PromotionPreview{Month: month, Timezone: "Asia/Shanghai", CalculatedAt: time.Now().UTC(), Status: "preview", Payable: false, Items: []PromotionPreviewItem{}}
	consumption, total := new(big.Int), new(big.Int)
	for _, row := range rows {
		if row.Microcredits < 0 || row.RateBasisPoints < 0 || row.RateBasisPoints > 10000 {
			return nil, errors.New("推广核算数据异常")
		}
		base := big.NewInt(row.Microcredits)
		amount := new(big.Int).Mul(base, big.NewInt(row.RateBasisPoints))
		consumption.Add(consumption, base)
		total.Add(total, amount)
		result.Items = append(result.Items, PromotionPreviewItem{CustomerLabel: row.CustomerLabel, RateBasisPoints: row.RateBasisPoints, Microcredits: base.String(), OrderCount: row.OrderCount, CommissionYuan: promotionYuan(amount)})
	}
	result.ConsumptionMicrocredits, result.CommissionYuan = consumption.String(), promotionYuan(total)
	return result, nil
}
