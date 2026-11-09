package app

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const billingCopySettingKey = "billing.copy"

// BillingCopy 是积分中心/订阅套餐的可编辑文案。空字符串或空列表回退默认值。
type BillingCopy struct {
	WalletTitle               string   `json:"walletTitle"`
	WalletSubtitle            string   `json:"walletSubtitle"`
	PlansTitle                string   `json:"plansTitle"`
	PlansSubtitle             string   `json:"plansSubtitle"`
	TopupTitle                string   `json:"topupTitle"`
	TopupSubtitle             string   `json:"topupSubtitle"`
	PlanFeatures              []string `json:"planFeatures"`
	NoteLines                 []string `json:"noteLines"`
	SummarySelected           string   `json:"summarySelected"`
	SummaryOriginal           string   `json:"summaryOriginal"`
	SummaryDiscount           string   `json:"summaryDiscount"`
	SummaryCredits            string   `json:"summaryCredits"`
	SummaryValidity           string   `json:"summaryValidity"`
	SummaryPayable            string   `json:"summaryPayable"`
	PayButton                 string   `json:"payButton"`
	SecurityNote              string   `json:"securityNote"`
	HighlightNote             string   `json:"highlightNote"`
	FooterNotes               []string `json:"footerNotes"`
	CreditsMarketBadgeEnabled bool     `json:"creditsMarketBadgeEnabled"`
}

func DefaultBillingCopy() BillingCopy {
	return BillingCopy{
		WalletTitle:               "充值、兑换与消费记录",
		WalletSubtitle:            "订阅套餐、按需充值与积分明细都在这里",
		PlansTitle:                "订阅套餐",
		PlansSubtitle:             "选择适合你的套餐，支付前会确认金额、到账积分与有效期",
		TopupTitle:                "在线充值",
		TopupSubtitle:             "选择积分套餐和支付方式，到账后 365 天有效",
		PlanFeatures:              []string{"到账后 365 天有效", "全部图像与视频模型通用", "可用于画布全部付费能力", "支付前会确认金额与到账积分"},
		NoteLines:                 []string{"订阅套餐到期后未用完的限时积分清零；按需购买的积分 365 天内有效，可跨模型使用。", "支付前会再次确认金额、到账积分与有效期。"},
		SummarySelected:           "已选套餐",
		SummaryOriginal:           "套餐价格",
		SummaryDiscount:           "首充立享",
		SummaryCredits:            "到账积分",
		SummaryValidity:           "有效期",
		SummaryPayable:            "应付",
		PayButton:                 "确认支付",
		SecurityNote:              "微信 / 支付宝安全支付",
		HighlightNote:             "开通后并发生成不限（限时）",
		FooterNotes:               []string{"套餐价格以支付页为准", "可开具发票", "兑换码可在「兑换」页使用"},
		CreditsMarketBadgeEnabled: true,
	}
}

func normalizeBillingCopy(copy BillingCopy) BillingCopy {
	defaults := DefaultBillingCopy()
	mergeText := func(value, fallback string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return fallback
		}
		return value
	}
	copy.WalletTitle = mergeText(copy.WalletTitle, defaults.WalletTitle)
	copy.WalletSubtitle = mergeText(copy.WalletSubtitle, defaults.WalletSubtitle)
	copy.PlansTitle = mergeText(copy.PlansTitle, defaults.PlansTitle)
	copy.PlansSubtitle = mergeText(copy.PlansSubtitle, defaults.PlansSubtitle)
	copy.TopupTitle = mergeText(copy.TopupTitle, defaults.TopupTitle)
	copy.TopupSubtitle = mergeText(copy.TopupSubtitle, defaults.TopupSubtitle)
	copy.SummarySelected = mergeText(copy.SummarySelected, defaults.SummarySelected)
	copy.SummaryOriginal = mergeText(copy.SummaryOriginal, defaults.SummaryOriginal)
	copy.SummaryDiscount = mergeText(copy.SummaryDiscount, defaults.SummaryDiscount)
	copy.SummaryCredits = mergeText(copy.SummaryCredits, defaults.SummaryCredits)
	copy.SummaryValidity = mergeText(copy.SummaryValidity, defaults.SummaryValidity)
	copy.SummaryPayable = mergeText(copy.SummaryPayable, defaults.SummaryPayable)
	copy.PayButton = mergeText(copy.PayButton, defaults.PayButton)
	copy.SecurityNote = mergeText(copy.SecurityNote, defaults.SecurityNote)
	copy.HighlightNote = mergeText(copy.HighlightNote, defaults.HighlightNote)
	if len(copy.PlanFeatures) == 0 {
		copy.PlanFeatures = defaults.PlanFeatures
	}
	if len(copy.NoteLines) == 0 {
		copy.NoteLines = defaults.NoteLines
	}
	if len(copy.FooterNotes) == 0 {
		copy.FooterNotes = defaults.FooterNotes
	}
	return copy
}

func (s *Service) BillingCopy() (BillingCopy, error) {
	setting, err := s.repo.SystemSettingOptional(billingCopySettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) || setting == nil {
		return DefaultBillingCopy(), nil
	}
	if err != nil {
		return BillingCopy{}, err
	}
	var value BillingCopy
	if strings.TrimSpace(setting.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
			return DefaultBillingCopy(), nil
		}
	}
	return normalizeBillingCopy(value), nil
}

func (s *Service) AdminBillingCopy(actor *model.User) (BillingCopy, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return BillingCopy{}, err
	}
	return s.BillingCopy()
}

func validateBillingCopy(value BillingCopy) error {
	check := func(name, text string, limit int) error {
		if len([]rune(strings.TrimSpace(text))) > limit {
			return kernel.BadAuthRequest(name + "过长")
		}
		return nil
	}
	for name, text := range map[string]string{
		"钱包标题": value.WalletTitle, "钱包说明": value.WalletSubtitle,
		"订阅标题": value.PlansTitle, "订阅说明": value.PlansSubtitle,
		"充值标题": value.TopupTitle, "充值说明": value.TopupSubtitle,
		"结算标题": value.SummarySelected, "原价标签": value.SummaryOriginal,
		"优惠标签": value.SummaryDiscount, "积分标签": value.SummaryCredits,
		"有效期标签": value.SummaryValidity, "应付标签": value.SummaryPayable,
		"支付按钮": value.PayButton, "安全说明": value.SecurityNote, "高亮说明": value.HighlightNote,
	} {
		if err := check(name, text, 220); err != nil {
			return err
		}
	}
	if len(value.PlanFeatures) > 8 || len(value.NoteLines) > 5 || len(value.FooterNotes) > 5 {
		return kernel.BadAuthRequest("权益或说明条目过多")
	}
	for _, line := range value.PlanFeatures {
		if err := check("套餐权益", line, 120); err != nil {
			return err
		}
	}
	for _, line := range value.NoteLines {
		if err := check("说明", line, 300); err != nil {
			return err
		}
	}
	for _, line := range value.FooterNotes {
		if err := check("页脚说明", line, 160); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) UpdateBillingCopy(actor *model.User, value BillingCopy) (BillingCopy, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return BillingCopy{}, err
	}
	if err := validateBillingCopy(value); err != nil {
		return BillingCopy{}, err
	}
	value = normalizeBillingCopy(value)
	encoded, err := json.Marshal(value)
	if err != nil {
		return BillingCopy{}, err
	}
	setting := &model.SystemSetting{Key: billingCopySettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if err := s.repo.SaveSystemSetting(setting); err != nil {
		return BillingCopy{}, err
	}
	if err := s.appendAdminAudit(actor, "billing_copy.update", "system_setting", billingCopySettingKey, "更新积分中心文案", nil); err != nil {
		return BillingCopy{}, err
	}
	return value, nil
}
