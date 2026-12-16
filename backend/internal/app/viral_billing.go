package app

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// 爆款策划的识别与脚本费用：后台「爆款复刻」设置里按次配置（识别每次、脚本每条），0 表示免费。
// 提交前冻结积分。中途退出留下的预扣由定时任务核对，已交付的补结算，未交付的退回。

const (
	BillingSceneViralPlan   = "viral_plan"
	sceneHotAnalysis        = "douyin_analysis"
	sceneRemixAgent         = "replication_agent"
	viralFeeMaxCredits      = 10000
	viralFeeRecoveryAfter   = videoReplicationAnalysisTimeout + 10*time.Minute
	viralFeeIdempotencyBase = "viral-plan:"
)

func validViralFee(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= viralFeeMaxCredits
}

func validHotAnalysisCredits(value float64) bool {
	return validViralFee(value) && math.Round(value*float64(CreditScale))/float64(CreditScale) == value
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
		return viralFeeMicro(setting.ViralRecognizeCredits), "视频复刻 · Agent 分析"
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
	if options.Stage == "story" {
		// The intermediate story is part of the studio script workflow.
		return 0, "剧本创作 · 写剧情"
	}
	if analysisReused {
		return 0, "爆款策划 · 复用商品识别"
	}
	return viralFeeMicro(setting.ViralRecognizeCredits), "爆款策划 · 商品识别"
}

// reserveViralFee 冻结本次识别 / 脚本费用；免费时返回 nil。
func (s *Service) reserveViralFee(userID, projectID string, options *ViralPlanOptions, analysisReused bool, maxAnalysisMicrocredits int64) (*model.BillingOrder, error) {
	if maxAnalysisMicrocredits < 0 {
		return nil, BadAuthRequest("确认的分析费用无效")
	}
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return nil, err
	}
	amount, label := viralStageFeeWithReuse(setting, options, analysisReused)
	// 未确认只允许免费分析。复用素材或降价时按本次实际金额冻结。
	if amount > maxAnalysisMicrocredits {
		return nil, &AppError{Status: 409, Code: 409, Reason: "analysis_price_changed", Message: "分析或脚本费用已更新，请确认当前积分后重新提交。本次未扣积分。"}
	}
	if amount <= 0 {
		return nil, nil
	}
	quantity := int64(1)
	if options != nil && options.Stage == "script" {
		quantity = int64(max(1, options.Count))
	}
	scene := BillingSceneViralPlan
	if options == nil {
		scene = sceneRemixAgent
	}
	return s.reserveAnalysisOrder(userID, scene, viralFeeIdempotencyBase+projectID+":"+newID(), label, amount, quantity)
}

func (s *Service) reserveAnalysisOrder(userID, scene, key, label string, amount, quantity int64) (*model.BillingOrder, error) {
	order := &model.BillingOrder{
		ID: newID(), UserID: userID, IdempotencyKey: key,
		Model: label, Capability: "text", Scene: scene,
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

// settleDeliveredViralFee 在分析结果已经落盘交付后，先写交付标记再带重试结算，避免瞬时错误触发误退款。
func (s *Service) settleDeliveredViralFee(order *model.BillingOrder) {
	if order == nil {
		return
	}
	if err := s.repo.MarkBillingOrderDelivered(order.ID); err != nil {
		slog.Warn("viral plan fee delivery mark failed", "orderId", order.ID, "error", err)
	}
	if err := s.settleBillingOrderWithRetry(order.ID); err != nil {
		slog.Warn("viral plan fee settlement failed after delivery", "orderId", order.ID, "error", err)
	}
}

func (s *Service) settleBillingOrderWithRetry(orderID string) error {
	var err error
	for attempt, wait := range []time.Duration{0, 150 * time.Millisecond, 400 * time.Millisecond} {
		if attempt > 0 {
			time.Sleep(wait)
		}
		err = s.repo.SettleBillingOrder(orderID, "")
		if err == nil {
			return nil
		}
	}
	return err
}

// finishViralFee 在分析结束时结算或退回冻结的费用。
func (s *Service) finishViralFee(order *model.BillingOrder, failure error) {
	if order == nil {
		return
	}
	var err error
	if failure != nil {
		err = s.repo.RefundBillingOrder(order.ID, "分析未完成，积分已退回")
	} else {
		if markErr := s.repo.MarkBillingOrderDelivered(order.ID); markErr != nil {
			slog.Warn("viral plan fee delivery mark failed", "orderId", order.ID, "error", markErr)
		}
		err = s.settleBillingOrderWithRetry(order.ID)
	}
	if err != nil {
		slog.Warn("viral plan fee settlement failed", "orderId", order.ID, "failed", failure != nil, "error", err)
	}
}

// recoverViralFees 恢复进程中途退出或瞬时结算失败留下的预扣：已确认交付的幂等补结算，明确失败/未交付的退回，状态未知时暂留待核对。
func (s *Service) recoverViralFees(now time.Time) {
	for _, scene := range []string{BillingSceneViralPlan, sceneRemixAgent, sceneHotAnalysis} {
		s.recoverAnalysisScene(scene, now)
	}
}

func viralFeeOrderProjectID(order model.BillingOrder) string {
	if !strings.HasPrefix(order.IdempotencyKey, viralFeeIdempotencyBase) {
		return ""
	}
	rest := strings.TrimPrefix(order.IdempotencyKey, viralFeeIdempotencyBase)
	projectID, _, ok := strings.Cut(rest, ":")
	if !ok {
		return ""
	}
	return strings.TrimSpace(projectID)
}

func (s *Service) recoverAnalysisScene(scene string, now time.Time) {
	orders, err := s.repo.StaleVideoReplicationCostOrders(scene, now.Add(-viralFeeRecoveryAfter), 200)
	if err != nil {
		slog.Warn("viral plan fee recovery query failed", "error", err)
		return
	}
	for _, order := range orders {
		if order.UsageSource == "delivered" {
			if err := s.repo.SettleBillingOrder(order.ID, ""); err != nil {
				slog.Warn("viral plan fee recovery settle failed", "orderId", order.ID, "error", err)
			}
			continue
		}
		if projectID := viralFeeOrderProjectID(order); projectID != "" {
			project, lookupErr := s.repo.VideoReplicationProjectByID(projectID)
			if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
				// 无法确认交付状态时保留记录等待下一轮核对，避免误退款。
				slog.Warn("viral plan fee recovery project check failed", "orderId", order.ID, "projectId", projectID, "error", lookupErr)
				continue
			}
			if lookupErr == nil && project != nil &&
				project.Status != model.VideoReplicationStatusDraft &&
				project.Status != model.VideoReplicationStatusAnalyzing &&
				project.Status != model.VideoReplicationStatusFailed &&
				strings.TrimSpace(project.AnalysisJSON) != "" &&
				!project.UpdatedAt.Before(order.CreatedAt) {
				if err := s.repo.SettleBillingOrder(order.ID, ""); err != nil {
					slog.Warn("viral plan fee recovery settle delivered project failed", "orderId", order.ID, "projectId", projectID, "error", err)
				}
				continue
			}
		}
		if err := s.repo.RefundBillingOrder(order.ID, "分析中断，冻结积分已退回"); err != nil {
			slog.Warn("viral plan fee recovery failed", "orderId", order.ID, "error", err)
		}
	}
}
