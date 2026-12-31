package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	feishuintegration "yingce/backend/internal/integrations/feishu"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

var paymentBillLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

type RunPaymentReconciliationRequest struct {
	ProviderID string `json:"providerId"`
	BillDate   string `json:"billDate"`
}

type AdminPaymentReconciliationPage struct {
	Runs  []model.PaymentReconciliationRun `json:"runs"`
	Total int64                            `json:"total"`
	Page  int                              `json:"page"`
	Limit int                              `json:"pageSize"`
}

type AdminPaymentReconciliationItemPage struct {
	Run   model.PaymentReconciliationRun    `json:"run"`
	Items []model.PaymentReconciliationItem `json:"items"`
	Total int64                             `json:"total"`
	Page  int                               `json:"page"`
	Limit int                               `json:"pageSize"`
}

func (s *Service) RunPaymentReconciliation(ctx context.Context, actor *model.User, request RunPaymentReconciliationRequest) (*model.PaymentReconciliationRun, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.runPaymentReconciliation(ctx, actor, strings.TrimSpace(request.ProviderID), strings.TrimSpace(request.BillDate))
}

func (s *Service) runPaymentReconciliation(ctx context.Context, actor *model.User, providerID, billDateValue string) (*model.PaymentReconciliationRun, error) {
	provider, ok := s.paymentRegistry.Get(providerID)
	if !ok {
		return nil, BadAuthRequest("未知支付渠道")
	}
	billDate, err := parsePaymentBillDate(billDateValue)
	if err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	config, err := s.repo.LatestPaymentProviderConfig(providerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("支付渠道尚未配置")
	}
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	repo := s.repo.WithContext(ctx)
	startedBy := "system"
	if actor != nil {
		startedBy = actor.ID
	}
	run, started, err := repo.BeginPaymentReconciliation(&model.PaymentReconciliationRun{
		ID: newID(), ProviderID: providerID, ConfigID: config.ID, BillDate: billDateValue,
		StartedBy: startedBy,
	})
	if err != nil || !started {
		return run, err
	}
	if actor != nil {
		if err := s.appendAdminAudit(actor, "payment_reconciliation.run", "payment_provider", providerID, "执行支付渠道对账", map[string]any{"billDate": billDateValue, "runId": run.ID}); err != nil {
			return s.failPaymentReconciliation(run, err)
		}
	}

	if run.BillImportedAt == nil {
		values, err := s.decryptPaymentConfig(config)
		if err != nil {
			return s.failPaymentReconciliation(run, err)
		}
		if err := provider.ValidateConfig(values); err != nil {
			return s.failPaymentReconciliation(run, err)
		}
		if err := s.importPaymentReconciliationBill(ctx, repo, provider, values, run, billDate); err != nil {
			return s.failPaymentReconciliation(run, err)
		}
	}
	items, err := repo.UncheckedPaymentReconciliationItems(run.ID)
	if err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	for i := range items {
		item := &items[i]
		if err := s.checkPaymentReconciliationItem(ctx, repo, item); err != nil {
			return s.failPaymentReconciliation(run, err)
		}
		item.Detail = truncateRunes(item.Detail, 1000)
		if err := repo.SavePaymentReconciliationItem(run, item); err != nil {
			return s.failPaymentReconciliation(run, err)
		}
	}
	if err := repo.FinishPaymentReconciliation(run, ""); err != nil {
		return s.failPaymentReconciliation(run, err)
	}
	run, err = repo.PaymentReconciliationRun(run.ID)
	if err == nil && run.Status == model.PaymentReconciliationFailed {
		return run, NewAppError(http.StatusBadGateway, run.Error)
	}
	return run, err
}

func (s *Service) importPaymentReconciliationBill(ctx context.Context, repo *repository.Repository, provider payment.Provider, values payment.Config, run *model.PaymentReconciliationRun, billDate time.Time) error {
	end := billDate.AddDate(0, 0, 1)
	localCredited, err := repo.CreditedPaymentOrdersBetween(run.ProviderID, billDate, end)
	if err != nil {
		return err
	}
	records, err := provider.DownloadTradeBill(ctx, values, billDate)
	// A missing Alipay statement cannot prove that no provider-side transaction exists.
	if errors.Is(err, payment.ErrTradeBillNotFound) && run.ProviderID != PaymentProviderAlipay && len(localCredited) == 0 {
		candidateCount, countErr := repo.UnresolvedPaymentOrderCandidateCountOverlapping(run.ProviderID, billDate, end)
		if countErr != nil {
			return countErr
		}
		if candidateCount == 0 {
			err = nil
		}
	}
	if err != nil {
		return err
	}
	return repo.ImportPaymentReconciliationBill(run, paymentReconciliationBillItems(run, records, localCredited))
}

func paymentReconciliationBillItems(run *model.PaymentReconciliationRun, records []payment.BillRecord, localCredited []model.PaymentOrder) []model.PaymentReconciliationItem {
	items := make([]model.PaymentReconciliationItem, 0, len(records)+len(localCredited))
	firstByOrder := make(map[string]int, len(records))
	firstByTrade := make(map[string]int, len(records))
	seen := make(map[payment.BillRecord]struct{}, len(records))
	for _, record := range records {
		record.MerchantOrderNo = strings.TrimSpace(record.MerchantOrderNo)
		record.ProviderTradeNo = strings.TrimSpace(record.ProviderTradeNo)
		record.PaidAt = record.PaidAt.UTC()
		if _, duplicate := seen[record]; duplicate {
			continue
		}
		seen[record] = struct{}{}
		item := model.PaymentReconciliationItem{
			ID: newID(), RunID: run.ID, ProviderID: run.ProviderID, Result: model.PaymentReconciliationUnchecked,
			MerchantOrderNo: record.MerchantOrderNo, ProviderTradeNo: record.ProviderTradeNo,
			AmountFen: record.AmountFen, Currency: record.Currency, CreatedAt: time.Now(),
		}
		if !record.PaidAt.IsZero() {
			item.ProviderPaidAt = &record.PaidAt
		}
		switch {
		case record.InvalidReason != "":
			item.Result, item.Detail = model.PaymentReconciliationInvalidBillRecord, truncateRunes(record.InvalidReason, 1000)
		case item.MerchantOrderNo == "" || item.ProviderTradeNo == "" || item.AmountFen <= 0 || item.Currency == "":
			item.Result, item.Detail = model.PaymentReconciliationInvalidBillRecord, "账单记录缺少有效的订单号、交易号、金额或币种"
		}
		for _, value := range []*string{&item.MerchantOrderNo, &item.ProviderTradeNo, &item.Currency, &item.Detail} {
			if strings.ContainsRune(*value, 0) {
				*value = strings.ReplaceAll(*value, "\x00", "\\x00")
				item.Result, item.Detail = model.PaymentReconciliationInvalidBillRecord, "账单记录包含空字符"
			}
		}
		if record.MerchantOrderNo != "" {
			if first, exists := firstByOrder[record.MerchantOrderNo]; exists {
				items[first].Result, items[first].Detail = model.PaymentReconciliationInvalidBillRecord, "账单中同一商户订单号出现不一致的明细"
				item.Result, item.Detail = items[first].Result, items[first].Detail
			} else {
				firstByOrder[record.MerchantOrderNo] = len(items)
			}
		}
		if record.ProviderTradeNo != "" {
			if first, exists := firstByTrade[record.ProviderTradeNo]; exists {
				if items[first].MerchantOrderNo != record.MerchantOrderNo {
					items[first].Result, items[first].Detail = model.PaymentReconciliationInvalidBillRecord, "账单中同一渠道交易号对应不同商户订单号"
					item.Result, item.Detail = items[first].Result, items[first].Detail
				}
			} else {
				firstByTrade[record.ProviderTradeNo] = len(items)
			}
		}
		items = append(items, item)
	}
	for _, order := range localCredited {
		if _, ok := firstByOrder[order.MerchantOrderNo]; ok {
			continue
		}
		item := model.PaymentReconciliationItem{
			ID: newID(), RunID: run.ID, ProviderID: run.ProviderID, PaymentOrderID: order.ID,
			MerchantOrderNo: order.MerchantOrderNo, AmountFen: order.ChargeAmountFen, Currency: order.ChargeCurrency,
			Result: model.PaymentReconciliationProviderRecordMissing,
			Detail: "本地订单已入账，但渠道成功交易账单中未找到对应记录", CreatedAt: time.Now(),
		}
		if order.ProviderTradeNo != nil {
			item.ProviderTradeNo = *order.ProviderTradeNo
		}
		items = append(items, item)
	}
	return items
}

func (s *Service) checkPaymentReconciliationItem(ctx context.Context, repo *repository.Repository, item *model.PaymentReconciliationItem) error {
	order, err := repo.PaymentOrderByMerchant(item.ProviderID, item.MerchantOrderNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item.Result, item.Detail = model.PaymentReconciliationLocalOrderNotFound, "渠道账单存在成功交易，但该支付渠道下未找到本地订单"
		return nil
	}
	if err != nil {
		return err
	}
	item.PaymentOrderID, item.Detail = order.ID, ""
	switch {
	case item.AmountFen != order.ChargeAmountFen || item.Currency != order.ChargeCurrency:
		item.Result = model.PaymentReconciliationAmountMismatch
		item.Detail = fmt.Sprintf("渠道金额 %d %s，本地实收金额 %d %s", item.AmountFen, item.Currency, order.ChargeAmountFen, order.ChargeCurrency)
		return nil
	case order.ProviderTradeNo != nil && *order.ProviderTradeNo != "" && *order.ProviderTradeNo != item.ProviderTradeNo:
		item.Result, item.Detail = model.PaymentReconciliationTradeNoMismatch, "渠道账单交易号与本地已记录交易号不一致"
		return nil
	case order.Status == model.PaymentOrderCredited:
		// 已入账订单也补查返佣（唯一约束去重），此前失败或漏发的返佣在这里补偿。
		if err := s.tryGrantReferralCommission(order); err != nil {
			// 返回错误让该明细保持 unchecked，run 失败后会重试补发。
			return err
		}
		item.Result, item.Resolved = model.PaymentReconciliationMatched, true
		return nil
	}

	// Only the signed order query may authorize an entitlement grant.
	provider, _, values, err := s.paymentRuntimeForOrder(order)
	if err != nil {
		item.Detail = "无法加载订单绑定的支付配置：" + safePaymentError(err)
		return nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	confirmed, err := provider.QueryOrder(queryCtx, values, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	cancel()
	if err != nil {
		if errors.Is(err, payment.ErrOrderNotFound) || errors.Is(err, payment.ErrOrderNotPaid) {
			item.Result = model.PaymentReconciliationCreditFailed
		}
		item.Detail = "签名查单未确认支付：" + safePaymentReconciliationError(err)
		return nil
	}
	switch {
	case strings.TrimSpace(confirmed.MerchantOrderNo) != order.MerchantOrderNo || !confirmed.Paid:
		item.Result, item.Detail = model.PaymentReconciliationCreditFailed, "签名查单未确认该订单已支付"
		return nil
	case confirmed.AmountFen != order.ChargeAmountFen || confirmed.Currency != order.ChargeCurrency:
		item.Result = model.PaymentReconciliationAmountMismatch
		item.Detail = fmt.Sprintf("签名查单金额 %d %s，本地实收金额 %d %s", confirmed.AmountFen, confirmed.Currency, order.ChargeAmountFen, order.ChargeCurrency)
		return nil
	case strings.TrimSpace(confirmed.ProviderTradeNo) != item.ProviderTradeNo:
		item.Result, item.Detail = model.PaymentReconciliationTradeNoMismatch, "渠道账单交易号与签名查单交易号不一致"
		return nil
	}
	paidAt := confirmed.PaidAt
	if paidAt.IsZero() && item.ProviderPaidAt != nil {
		paidAt = *item.ProviderPaidAt
	}
	if paidAt.IsZero() {
		item.Result, item.Detail = model.PaymentReconciliationCreditFailed, "渠道账单和签名查单均缺少支付时间"
		return nil
	}
	recovered, granted, err := repo.CompletePaymentOrder(order.ProviderID, order.MerchantOrderNo, repository.PaymentEvidence{
		ProviderTradeNo: confirmed.ProviderTradeNo, ProviderStatus: confirmed.ProviderStatus,
		AmountFen: confirmed.AmountFen, Currency: confirmed.Currency, PaidAt: paidAt,
	})
	if err != nil {
		if errors.Is(err, repository.ErrPaymentOrderStateConflict) || errors.Is(err, repository.ErrPaymentEvidenceMismatch) ||
			errors.Is(err, repository.ErrPaymentTradeNoConflict) || errors.Is(err, repository.ErrPaymentCreditOverflow) {
			item.Result = model.PaymentReconciliationCreditFailed
		}
		item.Detail = "渠道确认已支付，但补发权益失败：" + safePaymentError(err)
		return nil
	}
	if granted {
		s.afterStorageOrderGranted(recovered)
		item.Result, item.Detail = model.PaymentReconciliationRecovered, "已根据渠道账单自动补发订单权益"
	} else {
		item.Result = model.PaymentReconciliationMatched
	}
	if err := s.tryGrantReferralCommission(recovered); err != nil {
		return err
	}
	item.Resolved = true
	return nil
}

func (s *Service) failPaymentReconciliation(run *model.PaymentReconciliationRun, cause error) (*model.PaymentReconciliationRun, error) {
	if run != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		repo := s.repo.WithContext(ctx)
		if err := repo.FinishPaymentReconciliation(run, safePaymentReconciliationError(cause)); err != nil {
			cause = errors.Join(cause, err)
		} else if latest, err := repo.PaymentReconciliationRun(run.ID); err == nil {
			run = latest
		}
	}
	return run, WrapAppError(http.StatusBadGateway, "支付渠道对账失败，请稍后重试", cause)
}

func safePaymentReconciliationError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, payment.ErrTradeBillNotFound) {
		return "TRADE_BILL_NOT_FOUND"
	}
	var providerErr *payment.ProviderError
	if errors.As(err, &providerErr) && strings.TrimSpace(providerErr.Code) != "" {
		return truncateRunes(providerErr.Code, 1000)
	}
	// Reconciliation runs are admin-only diagnostics. Parser and persistence
	// errors contain no provider credentials and are more actionable than only
	// storing their Go concrete type.
	return truncateRunes(strings.TrimSpace(err.Error()), 1000)
}

func (s *Service) AdminPaymentReconciliationPage(actor *model.User, query PaymentReconciliationQuery, page, limit int) (*AdminPaymentReconciliationPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	runs, total, err := s.repo.AdminPaymentReconciliationRuns(filter, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &AdminPaymentReconciliationPage{Runs: runs, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminPaymentReconciliationItems(actor *model.User, runID, result string, page, limit int) (*AdminPaymentReconciliationItemPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	if err := validatePaymentResult(result); err != nil {
		return nil, err
	}
	run, err := s.repo.PaymentReconciliationRun(runID)
	if err != nil {
		return nil, err
	}
	items, total, err := s.repo.PaymentReconciliationItems(run.ID, result, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &AdminPaymentReconciliationItemPage{Run: *run, Items: items, Total: total, Page: page, Limit: limit}, nil
}

func parsePaymentBillDate(value string) (time.Time, error) {
	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(value), paymentBillLocation)
	if err != nil {
		return time.Time{}, errors.New("账单日期格式必须为 YYYY-MM-DD")
	}
	today := time.Now().In(paymentBillLocation)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, paymentBillLocation)
	if !parsed.Before(today) {
		return time.Time{}, errors.New("只能对账昨天及更早的账单")
	}
	if parsed.Before(today.AddDate(0, -3, 0)) {
		return time.Time{}, errors.New("首期仅支持最近三个月的账单对账")
	}
	return parsed, nil
}

var (
	paymentReconciliationNow                = time.Now
	maxPaymentReconciliationAutoRetryWindow = 24 * time.Hour
)

func (s *Service) maybeRunDailyPaymentReconciliation(ctx context.Context) {
	now := paymentReconciliationNow().In(paymentBillLocation)
	if now.Hour() < 10 || (now.Hour() == 10 && now.Minute() < 15) {
		return
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, paymentBillLocation)
	yesterday := today.AddDate(0, 0, -1)
	for _, descriptor := range s.paymentRegistry.Descriptors() {
		firstConfig, err := s.repo.WithContext(ctx).FirstPaymentProviderConfig(descriptor.ID)
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("payment reconciliation config lookup failed: provider=%s error=%s", descriptor.ID, paymentSafeDiagnostic(err))
			}
			continue
		}
		// Some other plugin providers have no bill API. Keep the existing daily scope for them.
		oldest, from := yesterday, yesterday
		if descriptor.ID == PaymentProviderAlipay {
			oldest = today.AddDate(0, -3, 0)
			from = oldest
			configured := firstConfig.CreatedAt.In(paymentBillLocation)
			configured = time.Date(configured.Year(), configured.Month(), configured.Day(), 0, 0, 0, 0, paymentBillLocation)
			if configured.After(from) {
				from = configured
			}
		}
		runs, err := s.repo.WithContext(ctx).PaymentReconciliationRunsBetween(descriptor.ID, oldest.Format(time.DateOnly), yesterday.Format(time.DateOnly))
		if err != nil {
			log.Printf("payment reconciliation schedule lookup failed: provider=%s error=%s", descriptor.ID, paymentSafeDiagnostic(err))
			continue
		}
		dates := paymentReconciliationDates(from, yesterday, now.Add(-30*time.Minute), runs)
		for _, date := range dates {
			run, err := s.runPaymentReconciliation(ctx, nil, descriptor.ID, date)
			switch {
			case err != nil && run != nil:
				reason := strings.TrimSpace(run.Error)
				if reason == "" {
					reason = safePaymentReconciliationError(err)
				}
				detail := paymentSafeDiagnostic(err)
				log.Printf("payment reconciliation incomplete: provider=%s bill_date=%s run_id=%s reason=%s detail=%s", descriptor.ID, date, run.ID, reason, detail)
				s.recordPaymentReconciliationAlert(descriptor.ID, date, run.ID, reason, detail)
			case err != nil:
				detail := paymentSafeDiagnostic(err)
				log.Printf("payment reconciliation start failed: provider=%s bill_date=%s error=%s", descriptor.ID, date, detail)
				s.recordPaymentReconciliationAlert(descriptor.ID, date, "", safePaymentReconciliationError(err), detail)
			case err == nil && run != nil && run.Status == model.PaymentReconciliationCompleted && run.ErrorItems > 0:
				log.Printf("payment reconciliation discrepancies: provider=%s bill_date=%s run_id=%s items=%d", descriptor.ID, date, run.ID, run.ErrorItems)
			}
		}
	}
}

// recordPaymentReconciliationAlert 持久化管理员告警（同一 provider+日期只告警一次）并按既有飞书配置推送。
func (s *Service) recordPaymentReconciliationAlert(providerID, billDate, runID, reason, detail string) {
	alertCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := s.repo.WithContext(alertCtx)
	targetType := "payment_reconciliation_alert"
	targetID := providerID + ":" + billDate
	if existing, _, err := repo.AdminAuditEvents(targetType, targetID, 1, 0); err == nil && len(existing) > 0 {
		return
	}
	sum := sha256.Sum256([]byte("payment-reconciliation-alert:" + targetID))
	event := &model.AdminAuditEvent{
		ID:          hex.EncodeToString(sum[:])[:36],
		ActorUserID: "system",
		Action:      "payment.reconciliation.alert",
		TargetType:  targetType,
		TargetID:    targetID,
		Summary:     truncateRunes("支付渠道每日对账失败："+providerID+" "+billDate, 500),
	}
	metadata, err := json.Marshal(map[string]any{
		"providerId": providerID, "billDate": billDate, "runId": runID,
		"reason": truncateRunes(reason, 200), "detail": truncateRunes(detail, 400),
	})
	if err != nil {
		return
	}
	event.MetadataJSON = string(metadata)
	event.CreatedAt = time.Now()
	if err := repo.AppendAdminAudit(event); err != nil {
		// 并发实例唯一键冲突同样说明告警已写入；只记录错误类型不重复推送。
		log.Printf("payment reconciliation alert persist failed: provider=%s bill_date=%s error_type=%T", providerID, billDate, err)
		return
	}
	log.Printf("payment reconciliation ALERT: provider=%s bill_date=%s run_id=%s reason=%s detail=%s", providerID, billDate, runID, reason, detail)

	feishuConfig, cfgErr := s.readFeishuFeedbackConfig()
	if cfgErr != nil || !feishuConfig.Enabled || feishuConfig.AppID == "" || feishuConfig.AppSecret == "" || feishuConfig.AdminChatID == "" {
		return
	}
	sendCtx, sendCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sendCancel()
	client := feishuintegration.NewClient(feishuintegration.Config{AppID: feishuConfig.AppID, AppSecret: feishuConfig.AppSecret, BaseURL: feishuConfig.BaseURL}, nil)
	message := fmt.Sprintf("【影策对账告警】渠道 %s 账单日期 %s 对账失败。\n原因：%s\n详情：%s\n请前往后台对账页核查。", providerID, billDate, reason, detail)
	if err := client.SendText(sendCtx, feishuConfig.AdminChatID, message); err != nil {
		log.Printf("payment reconciliation feishu alert send failed: provider=%s bill_date=%s error_type=%T", providerID, billDate, err)
	}
}

func paymentReconciliationDates(from, yesterday, retryBefore time.Time, runs []model.PaymentReconciliationRun) []string {
	byDate := make(map[string]model.PaymentReconciliationRun, len(runs))
	yesterdayKey := yesterday.Format(time.DateOnly)
	var retry model.PaymentReconciliationRun
	now := retryBefore.Add(30 * time.Minute)
	autoRetryDue := func(run model.PaymentReconciliationRun) bool {
		if run.UpdatedAt.After(retryBefore) {
			return false
		}
		// 持续失败超过窗口后停止自动重试，保留 failed 状态由管理员人工处理。
		if run.Status == model.PaymentReconciliationFailed && !run.CreatedAt.IsZero() && now.Sub(run.CreatedAt) > maxPaymentReconciliationAutoRetryWindow {
			return false
		}
		return true
	}
	for _, run := range runs {
		byDate[run.BillDate] = run
		if run.BillDate != yesterdayKey && run.Status != model.PaymentReconciliationCompleted && autoRetryDue(run) &&
			(retry.BillDate == "" || run.UpdatedAt.Before(retry.UpdatedAt) || (run.UpdatedAt.Equal(retry.UpdatedAt) && run.BillDate < retry.BillDate)) {
			retry = run
		}
	}
	dates := make([]string, 0, 3)
	if run, ok := byDate[yesterdayKey]; !ok || (run.Status != model.PaymentReconciliationCompleted && autoRetryDue(run)) {
		dates = append(dates, yesterdayKey)
	}
	if retry.BillDate != "" {
		dates = append(dates, retry.BillDate)
	}
	for day := from; day.Before(yesterday); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		if _, exists := byDate[key]; !exists {
			return append(dates, key)
		}
	}
	return dates
}
