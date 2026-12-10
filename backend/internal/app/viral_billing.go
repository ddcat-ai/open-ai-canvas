package app

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 爆款策划的识别与脚本费用：后台「爆款复刻」设置里按次配置（识别每次、脚本每条），0 表示免费。
// 提交分析前先冻结积分（预扣），分析成功结算、失败退回；进程中途退出留下的预扣由定时恢复退回。

const (
	BillingSceneViralPlan   = "viral_plan"
	viralFeeMaxCredits      = 10000
	viralFeeRecoveryAfter   = videoReplicationAnalysisTimeout + 10*time.Minute
	viralFeeIdempotencyBase = "viral-plan:"
)

func validViralFee(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= viralFeeMaxCredits
}

func viralFeeMicro(credits float64) int64 {
	if !validViralFee(credits) {
		return 0
	}
	return int64(math.Round(credits * float64(CreditScale)))
}

// viralStageFee 返回本次分析应收的积分（微积分）与账单说明。
func viralStageFee(setting VideoReplicationSetting, options *ViralPlanOptions) (int64, string) {
	return viralStageFeeWithReuse(setting, options, false)
}

func viralStageFeeWithReuse(setting VideoReplicationSetting, options *ViralPlanOptions, analysisReused bool) (int64, string) {
	if options == nil {
		return 0, ""
	}
	if options.Mode == "direct" && options.Stage == "recognize" {
		recognition := int64(0)
		if !analysisReused {
			recognition = viralFeeMicro(setting.ViralRecognizeCredits)
		}
		return recognition + viralFeeMicro(setting.ViralScriptCredits), "剧本创作 · 素材识别与脚本"
	}
	if options.Stage == "script" {
		count := max(1, options.Count)
		return viralFeeMicro(setting.ViralScriptCredits) * int64(count), fmt.Sprintf("爆款策划 · 生成 %d 条脚本", count)
	}
	if analysisReused {
		return 0, "爆款策划 · 复用商品识别"
	}
	return viralFeeMicro(setting.ViralRecognizeCredits), "爆款策划 · 商品识别"
}

// reserveViralFee 冻结本次识别 / 脚本费用；免费时返回 nil。
func (s *Service) reserveViralFee(userID, projectID string, options *ViralPlanOptions, analysisReused bool) (*model.BillingOrder, error) {
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return nil, err
	}
	amount, label := viralStageFeeWithReuse(setting, options, analysisReused)
	if amount <= 0 {
		return nil, nil
	}
	quantity := int64(1)
	if options.Stage == "script" {
		quantity = int64(max(1, options.Count))
	}
	order := &model.BillingOrder{
		ID: newID(), UserID: userID, IdempotencyKey: viralFeeIdempotencyBase + projectID + ":" + newID(),
		Model: label, Capability: "text", Scene: BillingSceneViralPlan,
		BillingMode: "fixed_request", UnitPriceMicrocredits: amount / quantity, MultiplierBasisPoints: 10000, Quantity: quantity,
		AmountMicrocredits: amount, ReservedAmountMicrocredits: amount, ChargeLimitSet: true, ChargeLimitMicrocredits: amount, Status: model.BillingStatusReserved,
	}
	if err := s.repo.ReserveBillingOrder(order); err != nil {
		if errors.Is(err, repository.ErrInsufficientCredits) {
			return nil, BadAuthRequest(fmt.Sprintf("积分不足：%s需要 %s 积分，请充值后重试", label, formatCreditAmount(amount)))
		}
		return nil, err
	}
	return order, nil
}

// finishViralFee 在分析结束时结算或退回冻结的费用。
func (s *Service) finishViralFee(order *model.BillingOrder, failure error) {
	if order == nil {
		return
	}
	var err error
	if failure != nil {
		err = s.repo.RefundBillingOrder(order.ID, "爆款策划失败，积分已退回："+clipText(failure.Error(), 200))
	} else {
		err = s.repo.SettleBillingOrder(order.ID, "")
	}
	if err != nil {
		slog.Warn("viral plan fee settlement failed", "orderId", order.ID, "failed", failure != nil, "error", err)
	}
}

// recoverViralFees 退回进程中途退出留下的预扣（正常结束的分析都会立即结算或退回）。
func (s *Service) recoverViralFees(now time.Time) {
	orders, err := s.repo.StaleVideoReplicationCostOrders(BillingSceneViralPlan, now.Add(-viralFeeRecoveryAfter), 200)
	if err != nil {
		slog.Warn("viral plan fee recovery query failed", "error", err)
		return
	}
	for _, order := range orders {
		if err := s.repo.RefundBillingOrder(order.ID, "分析中断，冻结积分已退回"); err != nil {
			slog.Warn("viral plan fee recovery failed", "orderId", order.ID, "error", err)
		}
	}
}
