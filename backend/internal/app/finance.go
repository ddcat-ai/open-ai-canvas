package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

const CreditScale int64 = 1_000_000

type WalletSummary struct {
	Account model.CreditAccount             `json:"account"`
	Entries []repository.WalletHistoryEntry `json:"entries"`
	Total   int64                           `json:"total"`
	Page    int                             `json:"page"`
	Limit   int                             `json:"pageSize"`
	Policy  PublicCreditPolicy              `json:"policy"`
}

type WalletHistorySummary struct {
	Account model.CreditAccount             `json:"account"`
	Entries []repository.WalletHistoryEntry `json:"entries"`
	Total   int64                           `json:"total"`
	Page    int                             `json:"page"`
	Limit   int                             `json:"pageSize"`
	Policy  PublicCreditPolicy              `json:"policy"`
}

type RedeemBatchPage struct {
	Batches   []model.RedeemBatch `json:"batches"`
	Total     int64               `json:"total"`
	Page      int                 `json:"page"`
	Limit     int                 `json:"pageSize"`
	PlanNames map[string]string   `json:"planNames,omitempty"`
}

type AdminRedeemCodeDetail struct {
	ID                  string     `json:"id"`
	Code                string     `json:"code,omitempty"`
	CodeSuffix          string     `json:"codeSuffix"`
	Status              string     `json:"status"`
	RedeemedBy          string     `json:"redeemedBy,omitempty"`
	RedeemedUsername    string     `json:"redeemedUsername,omitempty"`
	RedeemedDisplayName string     `json:"redeemedDisplayName,omitempty"`
	RedeemedAt          *time.Time `json:"redeemedAt"`
	RedeemedIP          string     `json:"redeemedIp,omitempty"`
	ExpiresAt           *time.Time `json:"expiresAt"`
	AmountMicrocredits  int64      `json:"amountMicrocredits"`
}

type AdminRedeemCodePage struct {
	Batch              model.RedeemBatch       `json:"batch"`
	Codes              []AdminRedeemCodeDetail `json:"codes"`
	PlaintextAvailable bool                    `json:"plaintextAvailable"`
	Total              int64                   `json:"total"`
	Page               int                     `json:"page"`
	Limit              int                     `json:"pageSize"`
}

type BillingOrderPage struct {
	Orders []model.BillingOrder `json:"orders"`
	Total  int64                `json:"total"`
	Page   int                  `json:"page"`
	Limit  int                  `json:"pageSize"`
}

type CreateRedeemBatchRequest struct {
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Count              int    `json:"count"`
	Note               string `json:"note"`
	OnePerUser         bool   `json:"onePerUser"`

	ExpiresAt *time.Time `json:"expiresAt"`
	PrizeType string     `json:"prizeType,omitempty"`
	PlanID    string     `json:"planId,omitempty"`
	SpecID    string     `json:"specId,omitempty"`
}

type CreateRedeemBatchResult struct {
	Batch model.RedeemBatch `json:"batch"`
	Codes []string          `json:"codes"`
}

type AdminCreditAdjustmentRequest struct {
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Note               string `json:"note"`
}

type ResolveBillingRequest struct {
	Action string `json:"action"`
	Note   string `json:"note"`
}

type ResolveBillingBatchRequest struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"`
	Note   string   `json:"note"`
}

type ResolveBillingBatchFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

type ResolveBillingBatchResult struct {
	ResolvedCount int                          `json:"resolvedCount"`
	Failed        []ResolveBillingBatchFailure `json:"failed"`
}

type tokenBillingEstimate struct {
	InputTokens  int64
	OutputTokens int64
	Video        *VideoTokenEstimate
	// ReferenceVideos 与计费方式无关地描述参考视频，按秒和 Token 都据此决定是否计入参考视频。
	ReferenceVideos referenceVideoUsage
	Err             error
}

type WalletHistoryFilter = repository.WalletHistoryFilter

func (s *Service) Wallet(user *model.User, entryType string, page int, limit int) (*WalletHistorySummary, error) {
	return s.FilteredWallet(user, entryType, page, limit, WalletHistoryFilter{})
}

func (s *Service) FilteredWallet(user *model.User, entryType string, page int, limit int, filter WalletHistoryFilter) (*WalletHistorySummary, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	if err := s.RequireFeature(FeatureCredits); err != nil {
		return nil, err
	}
	if filter.From != nil && filter.To != nil && !filter.From.Before(*filter.To) {
		return nil, BadAuthRequest("from 必须早于 to")
	}
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if _, err := s.repo.SyncExpiringCredits(user.ID, time.Now()); err != nil {
		return nil, err
	}
	account, err := s.repo.CreditAccount(user.ID)
	if err != nil {
		return nil, err
	}
	entries, total, err := s.repo.FilteredWalletHistory(user.ID, strings.TrimSpace(entryType), limit, (page-1)*limit, filter)
	if err != nil {
		return nil, err
	}
	for index := range entries {
		noteType := model.CreditLedgerType(entries[index].Type)
		if entries[index].Type == "billing" && entries[index].BillingStatus != model.BillingStatusSettled {
			noteType = model.CreditLedgerRefund
		}
		entries[index].Note = userFacingWalletNote(noteType, entries[index].Note)
		if entries[index].PaymentProviderID != "" {
			entries[index].PaymentProviderName = s.paymentProviderDisplayName(entries[index].PaymentProviderID)
		}
	}
	policy, err := s.publicCreditPolicy(user.ID)
	if err != nil {
		return nil, err
	}
	return &WalletHistorySummary{Account: *account, Entries: entries, Total: total, Page: page, Limit: limit, Policy: policy}, nil
}

func userFacingWalletNote(entryType model.CreditLedgerType, note string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return ""
	}
	if entryType == model.CreditLedgerRefund {
		return userFacingTaskError(note)
	}
	// Product names and manual adjustments can contain numbers such as 500.
	prefix, _, _ := strings.Cut(note, "；上游：")
	return strings.TrimSpace(sanitizeUserVisibleError(prefix))
}

func (s *Service) RedeemCredits(user *model.User, code string, redeemedIP string) (*RedeemOutcomeView, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	if err := s.RequireFeature(FeatureCredits); err != nil {
		return nil, err
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) != 32 {
		return nil, BadAuthRequest("兑换码无效或已使用")
	}
	outcome, err := s.repo.RedeemCode(user.ID, hashRedeemCode(code), truncateRunes(strings.TrimSpace(redeemedIP), 64))
	if errors.Is(err, repository.ErrRedeemCodeInvalid) {
		return nil, BadAuthRequest("兑换码无效或已使用")
	}
	if errors.Is(err, repository.ErrRedeemBatchAlreadyRedeemed) {
		return nil, BadAuthRequest("该批次兑换码每个账号限兑换一次，你已兑换过")
	}
	if errors.Is(err, repository.ErrRedeemPlanUnavailable) {
		return nil, BadAuthRequest("兑换码指向的套餐已下架，请联系管理员")
	}
	if err != nil {
		return nil, err
	}
	if outcome.Subscription != nil {
		s.invalidateSubscriptionBenefitsCache(user.ID)
		return &RedeemOutcomeView{
			Subscription: &SubscriptionView{
				ID: outcome.Subscription.ID, PlanID: outcome.Subscription.PlanID, PlanName: outcome.PlanName,
				Status: string(outcome.Subscription.Status), Source: string(outcome.Subscription.Source),
				StartAt: outcome.Subscription.StartAt, ExpireAt: outcome.Subscription.ExpireAt,
			},
			GrantAction: outcome.Grant.Action, PlanName: outcome.PlanName,
		}, nil
	}
	return &RedeemOutcomeView{Account: outcome.Account}, nil
}

type RedeemOutcomeView struct {
	Account      *model.CreditAccount `json:"account,omitempty"`
	Subscription *SubscriptionView    `json:"subscription,omitempty"`
	GrantAction  string               `json:"grantAction,omitempty"`
	PlanName     string               `json:"planName,omitempty"`
}

func (s *Service) AdminCreateRedeemBatch(actor *model.User, req CreateRedeemBatchRequest) (*CreateRedeemBatchResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	prizeType := model.RedeemPrizeType(strings.TrimSpace(req.PrizeType))
	if prizeType == "" {
		prizeType = model.RedeemPrizeTypeCredits
	}
	planID, specID, planSummary := "", "", ""
	amount := req.AmountMicrocredits
	switch prizeType {
	case model.RedeemPrizeTypeCredits:
		if amount <= 0 {
			return nil, BadAuthRequest("兑换码积分必须大于 0")
		}
	case model.RedeemPrizeTypePlan:
		planID, specID = strings.TrimSpace(req.PlanID), strings.TrimSpace(req.SpecID)
		if planID == "" || specID == "" {
			return nil, BadAuthRequest("套餐兑换码必须选择套餐与规格")
		}
		plan, err := s.repo.SubscriptionPlanByID(planID)
		if err != nil {
			return nil, BadAuthRequest("兑换码指向的套餐不存在")
		}
		spec, err := s.repo.SubscriptionSpecByID(specID)
		if err != nil {
			return nil, BadAuthRequest("兑换码指向的套餐规格不存在")
		}
		if spec.PlanID != plan.ID {
			return nil, BadAuthRequest("兑换码规格与套餐不匹配")
		}
		if plan.Status != SubscriptionStatusOpen || spec.Status != SubscriptionStatusOpen {
			return nil, BadAuthRequest("兑换码指向的套餐或规格已下架")
		}
		amount, planSummary = 0, plan.Name+" · "+spec.Name
	default:
		return nil, BadAuthRequest("奖品类型不合法")
	}
	if req.Count <= 0 || req.Count > 5000 {
		return nil, BadAuthRequest("单批兑换码数量需为 1-5000")
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		return nil, BadAuthRequest("兑换码过期时间必须晚于当前时间")
	}
	batch := model.RedeemBatch{
		ID: newID(), PrizeType: prizeType, AmountMicrocredits: amount, PlanID: planID, SpecID: specID,
		Count: req.Count, Note: truncateRunes(strings.TrimSpace(req.Note), 500), CreatedBy: actor.ID, ExpiresAt: req.ExpiresAt,
		OnePerUser: req.OnePerUser,
	}
	codes := make([]string, 0, req.Count)
	items := make([]model.RedeemCode, 0, req.Count)
	for range req.Count {
		plain, err := newRedeemCode()
		if err != nil {
			return nil, err
		}
		codes = append(codes, plain)
		items = append(items, model.RedeemCode{
			ID: newID(), BatchID: batch.ID, CodeHash: hashRedeemCode(plain), CodeSuffix: plain[len(plain)-4:],
			AmountMicrocredits: amount, Status: model.RedeemCodeUnused, ExpiresAt: req.ExpiresAt,
		})
	}
	encodedCodes, err := json.Marshal(codes)
	if err != nil {
		return nil, err
	}
	batch.CodesCipher, err = s.encryptSettingSecret(string(encodedCodes))
	if err != nil {
		return nil, err
	}
	// SQLite 只有一个写入器；批次生成串行进入短事务，避免并发生成占满连接池拖住全站读取。
	s.redeemBatchMu.Lock()
	defer s.redeemBatchMu.Unlock()
	if err := s.repo.CreateRedeemBatch(&batch, items); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "redeem_batch.create", "redeem_batch", batch.ID, "创建兑换码批次", map[string]any{
		"count": batch.Count, "prizeType": prizeType, "amountMicrocredits": amount, "planSummary": planSummary,
		"onePerUser": batch.OnePerUser,
	}); err != nil {
		return nil, err
	}
	return &CreateRedeemBatchResult{Batch: batch, Codes: codes}, nil
}

func (s *Service) AdminRedeemCodePage(actor *model.User, batchID string, status string, page int, limit int) (*AdminRedeemCodePage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	batch, err := s.repo.RedeemBatch(strings.TrimSpace(batchID))
	if err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	rows, total, err := s.repo.AdminRedeemCodes(batch.ID, strings.TrimSpace(status), limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	plainCodes, err := s.redeemBatchPlainCodes(batch.CodesCipher)
	if err != nil {
		return nil, err
	}
	plainByHash := make(map[string]string, len(plainCodes))
	for _, code := range plainCodes {
		plainByHash[hashRedeemCode(code)] = code
	}
	now := time.Now()
	details := make([]AdminRedeemCodeDetail, 0, len(rows))
	for _, row := range rows {
		status := string(row.Status)
		if row.Status == model.RedeemCodeUnused && row.ExpiresAt != nil && !row.ExpiresAt.After(now) {
			status = "expired"
		}
		details = append(details, AdminRedeemCodeDetail{
			ID: row.ID, Code: plainByHash[row.CodeHash], CodeSuffix: row.CodeSuffix, Status: status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	batch.CodesCipher = ""
	s.decorateRedeemBatchPlan(batch)
	return &AdminRedeemCodePage{Batch: *batch, Codes: details, PlaintextAvailable: len(plainCodes) > 0, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) redeemBatchPlainCodes(ciphertext string) ([]string, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return nil, nil
	}
	encoded, err := s.decryptSettingSecret(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("兑换码批次密文无法解密：%w", err)
	}
	var codes []string
	if err := json.Unmarshal([]byte(encoded), &codes); err != nil {
		return nil, errors.New("兑换码批次密文内容无效")
	}
	return codes, nil
}

func (s *Service) AdminRedeemBatchPage(actor *model.User, query AdminListQuery) (*RedeemBatchPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeAdminPage(query.Page, query.Limit)
	items, total, err := s.repo.AdminRedeemBatches(query.Keyword, query.Status, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	result := &RedeemBatchPage{Batches: items, Total: total, Page: page, Limit: limit, PlanNames: map[string]string{}}
	planIDs := make([]string, 0, len(items))
	for _, batch := range items {
		if batch.PrizeType == model.RedeemPrizeTypePlan && batch.PlanID != "" {
			planIDs = append(planIDs, batch.PlanID)
		}
	}
	plans, err := s.repo.SubscriptionPlansByIDs(planIDs)
	if err != nil {
		return nil, err
	}
	for index, batch := range items {
		if batch.PrizeType != model.RedeemPrizeTypePlan || batch.PlanID == "" {
			continue
		}
		name := batch.PlanID
		if plan, ok := plans[batch.PlanID]; ok {
			name = plan.Name
			result.Batches[index].PlanName = plan.Name
		}
		if batch.SpecID != "" {
			if spec, err := s.repo.SubscriptionSpecByID(batch.SpecID); err == nil {
				name += " · " + spec.Name
				result.Batches[index].SpecName = spec.Name
			}
		}
		result.PlanNames[batch.ID] = name
	}
	return result, nil
}

func (s *Service) decorateRedeemBatchPlan(batch *model.RedeemBatch) {
	if batch.PrizeType != model.RedeemPrizeTypePlan {
		return
	}
	if plan, err := s.repo.SubscriptionPlanByID(batch.PlanID); err == nil {
		batch.PlanName = plan.Name
	}
	if spec, err := s.repo.SubscriptionSpecByID(batch.SpecID); err == nil {
		batch.SpecName = spec.Name
	}
}

func (s *Service) AdminAdjustCredits(actor *model.User, userID string, req AdminCreditAdjustmentRequest) (*model.CreditAccount, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if req.AmountMicrocredits == 0 {
		return nil, BadAuthRequest("调账积分不能为 0")
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		return nil, BadAuthRequest("请填写调账原因")
	}
	if _, err := s.repo.User(userID); err != nil {
		return nil, err
	}
	account, err := s.repo.AdjustCredits(userID, actor.ID, req.AmountMicrocredits, truncateRunes(note, 500))
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return nil, BadAuthRequest("用户可用积分不足，不能执行本次扣减")
	}
	if err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "credits.adjust", "user", userID, "管理员调整用户积分", map[string]any{"amountMicrocredits": req.AmountMicrocredits, "note": truncateRunes(note, 500)}); err != nil {
		return nil, err
	}
	return account, nil
}

func (s *Service) AdminBillingOrderPage(actor *model.User, query AdminListQuery) (*BillingOrderPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeAdminPage(query.Page, query.Limit)
	items, total, err := s.repo.AdminBillingOrders(query.Status, query.Keyword, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	// 用户名随当前页按 ID 批量读取；不能依赖只含最近注册用户的 /admin/references。
	userIDs := make([]string, 0, len(items))
	for _, item := range items {
		userIDs = append(userIDs, item.UserID)
	}
	users, err := s.repo.UsersByIDs(uniqueNonEmpty(userIDs))
	if err != nil {
		return nil, err
	}
	for index := range items {
		if user, exists := users[items[index].UserID]; exists {
			items[index].UserDisplayName = user.DisplayName
			items[index].UserAccount = user.Username
		}
	}
	return &BillingOrderPage{Orders: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) ResolveBillingOrder(actor *model.User, id string, req ResolveBillingRequest) (*model.BillingOrder, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		return nil, BadAuthRequest("请填写核对依据")
	}
	action := strings.TrimSpace(req.Action)
	if action != "settle" && action != "refund" {
		return nil, BadAuthRequest("请选择结算或退款")
	}
	return s.resolveBillingOrder(actor, strings.TrimSpace(id), action, note)
}

func (s *Service) ResolveBillingOrders(actor *model.User, req ResolveBillingBatchRequest) (*ResolveBillingBatchResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		return nil, BadAuthRequest("请填写核对依据")
	}
	action := strings.TrimSpace(req.Action)
	if action != "settle" && action != "refund" {
		return nil, BadAuthRequest("请选择结算或退款")
	}
	seen := make(map[string]struct{}, len(req.IDs))
	ids := make([]string, 0, len(req.IDs))
	for _, rawID := range req.IDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return nil, BadAuthRequest("计费订单 ID 无效")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, BadAuthRequest("请选择要处理的计费订单")
	}
	if len(ids) > 100 {
		return nil, BadAuthRequest("单次最多处理 100 条计费订单")
	}

	// 批量资金操作逐单提交并明确返回失败项，避免部分成功时给出整体成功的错误反馈。
	result := &ResolveBillingBatchResult{Failed: make([]ResolveBillingBatchFailure, 0)}
	for _, id := range ids {
		if _, err := s.resolveBillingOrder(actor, id, action, note); err != nil {
			result.Failed = append(result.Failed, ResolveBillingBatchFailure{ID: id, Message: err.Error()})
			continue
		}
		result.ResolvedCount++
	}
	return result, nil
}

func (s *Service) resolveBillingOrder(actor *model.User, id string, action string, note string) (*model.BillingOrder, error) {
	order, err := s.repo.BillingOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status != model.BillingStatusUncertain && order.Status != model.BillingStatusRunning && order.Status != model.BillingStatusReserved {
		return nil, BadAuthRequest("当前订单不需要人工核对")
	}
	switch action {
	case "settle":
		if order.BillingMode == "per_second" && order.Capability == "audio" {
			if err := s.settleReviewedAudio(actor, order, truncateRunes(note, 500)); err != nil {
				return nil, err
			}
			return s.repo.BillingOrder(id)
		}
		err = s.SettleBilling(id, order.ProviderRequestID)
	case "refund":
		err = s.RefundBilling(id, note)
	}
	if err != nil {
		return nil, err
	}
	if err := s.repo.RecordBillingResolution(id, actor.ID, truncateRunes(note, 500)); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "billing.resolve", "user", order.UserID, "人工核对用户计费订单", map[string]any{"billingOrderId": id, "action": action, "note": truncateRunes(note, 500)}); err != nil {
		return nil, err
	}
	return s.repo.BillingOrder(id)
}

func (s *Service) AdminDisableRedeemBatch(actor *model.User, batchID string) (int64, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return 0, err
	}
	if _, err := s.repo.RedeemBatch(strings.TrimSpace(batchID)); err != nil {
		return 0, err
	}
	count, err := s.repo.DisableRedeemBatch(batchID, time.Now())
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, BadAuthRequest("该批次没有可禁用的兑换码")
	}
	if err := s.appendAdminAudit(actor, "redeem_batch.disable", "redeem_batch", batchID, "禁用批次内全部未使用兑换码", map[string]any{"disabledCount": count}); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Service) AdminDisableRedeemCode(actor *model.User, batchID string, codeID string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	disabled, err := s.repo.DisableRedeemCode(batchID, codeID, time.Now())
	if err != nil {
		return err
	}
	if !disabled {
		return BadAuthRequest("兑换码不存在、已使用、已禁用或已过期")
	}
	return s.appendAdminAudit(actor, "redeem_code.disable", "redeem_code", codeID, "禁用单个兑换码", map[string]any{"batchId": batchID})
}

func (s *Service) taskBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	enabled, err := s.FeatureEnabled(FeatureCredits)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	order, err := s.modelTaskBillingOrder(userID, task, input)
	if err == nil && order != nil && ecommercePackageUsesFixedRecognitionPrice(task, input) {
		setEcommercePackageRecognitionPrice(order)
	}
	return order, err
}

func (s *Service) modelTaskBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	if task.LogicalModelID != "" {
		return s.newLogicalModelBillingOrder(userID, task, input)
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return nil, nil
	}
	channelID := strings.TrimSpace(fmt.Sprint(config["channelId"]))
	if channelID == "" {
		channelID = systemChannelIDFromBaseURL(fmt.Sprint(config["baseUrl"]))
	}
	if channelID == "" {
		return nil, nil
	}
	modelKey := strings.TrimPrefix(strings.TrimSpace(fmt.Sprint(config["model"])), "models/")
	capability := normalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = capabilityFromTaskType(task.Type)
	}
	scene := firstNonEmpty(strings.TrimSpace(task.Operation), task.Type)
	intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	return s.newBillingOrderWithPriceTier(userID, task.ID, "task:"+task.ID+":"+newID(), channelID, modelKey, capability, scene, requestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
}

func (s *Service) newLogicalModelBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil || (!logicalModel.Enabled && logicalModel.ArchivedAt == nil) || logicalModel.ActiveRevisionID != task.LogicalModelRevisionID {
		return nil, BadAuthRequest("所选模型计费配置已失效，请重新选择")
	}
	route, err := s.repo.LogicalModelRoute(task.RouteID)
	if err != nil || route.LogicalModelRevisionID != task.LogicalModelRevisionID || route.ChannelModelID != task.ChannelModelID {
		return nil, BadAuthRequest("所选模型供应线路已更新，请重新选择")
	}
	channelModel, err := s.repo.ChannelModel(task.ChannelModelID)
	if err != nil {
		return nil, BadAuthRequest("所选模型供应线路已更新，请重新选择")
	}
	config, _ := input["config"].(map[string]any)
	capability := normalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = capabilityFromTaskType(task.Type)
	}
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	if err := access.requireChannel(channelModel.ChannelID); err != nil {
		return nil, err
	}
	pricedAt := time.Now()
	freeImage, _ := logicalImagePromotion(access, *logicalModel, capability, pricedAt)
	if logicalModel.PricePolicy == "channel" {
		intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
		priceTierID, _ := config["priceTierId"].(string)
		order, priceErr := s.newBillingOrderWithPriceTierAt(access, pricedAt, userID, task.ID, "task:"+task.ID+":"+newID(), channelModel.ChannelID, channelModel.ModelKey, capability, firstNonEmpty(strings.TrimSpace(task.Operation), task.Type), requestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
		if priceErr != nil {
			return nil, priceErr
		}
		// 用户账单只显示前台模型，供应线路仍保留在内部归属字段中。
		if freeImage {
			applyGroupFreeImage(order)
		}
		order.Model = logicalModel.Code
		return order, nil
	}
	if logicalModel.PricePolicy != "unified" {
		return nil, BadAuthRequest("当前模型价格策略无效")
	}
	// 统一价以积分配置，只叠加分组倍率（不叠加全局积分策略倍率，保持统一价语义）。
	pricing, err := access.pricing(model.PriceCurrencyCredits, logicalModel.Code)
	if err != nil {
		return nil, err
	}
	groupBPS := pricing.MultiplierBPS
	quantity := int64(1)
	tokenEstimate := estimateTaskBillingTokens(input, capability)
	amount := int64(0)
	switch logicalModel.BillingMode {
	case imagebilling.Mode:
		intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
		imageInputs, imageOutputs, imageErr := imageBillingReservation(intent)
		if imageErr != nil {
			return nil, imageErr
		}
		amount, err = imagebilling.Reserve(logicalModel.ImagePricing, imageInputs, imageOutputs, groupBPS)
	case "fixed_request":
		amount, err = creditAmount(logicalModel.UnitPriceMicrocredits, 1, groupBPS)
	case "per_second":
		quantity = requestedBillingQuantity(capability, config)
		if (capability != "video" && capability != "audio") || quantity <= 0 {
			return nil, BadAuthRequest("当前模型按时长计费，但请求未提供有效时长")
		}
		amount, err = creditAmount(logicalModel.UnitPriceMicrocredits, quantity, groupBPS)
	case "token":
		if channelModel.Capability != capability || !supportsTokenBilling(capability, channelModel.Protocol) {
			return nil, BadAuthRequest("当前供应线路不支持前台模型的 Token 计费方式")
		}
		if capability == "video" && (logicalModel.InputPriceMicrocredits != 0 || logicalModel.CachedPriceMicrocredits != 0 || logicalModel.CacheWritePriceMicrocredits != 0) {
			return nil, BadAuthRequest("视频 Token 仅按视频用量定价，请将输入与缓存价格设为 0")
		}
		tokenPricing := &model.ChannelModel{InputTokenPriceMicrocredits: logicalModel.InputPriceMicrocredits, OutputTokenPriceMicrocredits: logicalModel.OutputPriceMicrocredits, CachedTokenPriceMicrocredits: logicalModel.CachedPriceMicrocredits, CacheWriteTokenPriceMicrocredits: logicalModel.CacheWritePriceMicrocredits}
		amount, err = tokenEstimateAmount(tokenPricing, tokenEstimate, groupBPS)
		quantity = tokenEstimate.InputTokens + tokenEstimate.OutputTokens
	default:
		return nil, BadAuthRequest("当前模型计费方式暂不支持")
	}
	if err != nil {
		return nil, err
	}
	if amount < 0 {
		return nil, BadAuthRequest("当前模型尚未配置有效的用户价格")
	}
	revision, err := s.repo.LogicalModelRevision(task.LogicalModelRevisionID)
	if err != nil {
		return nil, err
	}
	var videoFormulaTokens int64
	if logicalModel.BillingMode == "token" && tokenEstimate.Video != nil {
		videoFormulaTokens = tokenEstimate.Video.FormulaTokens
	}
	order := &model.BillingOrder{
		ID: newID(), UserID: userID, IdempotencyKey: "task:" + task.ID + ":" + newID(), TaskID: task.ID,
		ChannelID: channelModel.ChannelID, ChannelModelID: channelModel.ID, Model: logicalModel.Code, Capability: capability,
		Scene: truncateRunes(firstNonEmpty(strings.TrimSpace(task.Operation), task.Type), 80), BillingMode: logicalModel.BillingMode, PriceVersion: int64(revision.Version),
		UnitPriceMicrocredits: logicalModel.UnitPriceMicrocredits, MultiplierBasisPoints: groupBPS, Quantity: quantity, AmountMicrocredits: amount,
		UserGroup: pricing.GroupCode, PriceCurrency: pricing.Currency, CurrencyRateMicrocredits: pricing.RateMicrocredits,
		ReservedAmountMicrocredits: amount, InputTokenPriceMicrocredits: logicalModel.InputPriceMicrocredits,
		OutputTokenPriceMicrocredits: logicalModel.OutputPriceMicrocredits, CachedTokenPriceMicrocredits: logicalModel.CachedPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: logicalModel.CacheWritePriceMicrocredits,
		VideoFormulaTokens:               videoFormulaTokens,
		Status:                           model.BillingStatusReserved,
	}
	if logicalModel.BillingMode == imagebilling.Mode {
		order.ImagePricing = logicalModel.ImagePricing
		order.ImageInputImages, order.ImageMaxOutputImages, err = imageBillingReservation(ModelRequestIntentFromTaskInput(input, task.Type, task.Operation))
		if err != nil {
			return nil, err
		}
		order.Quantity = order.ImageMaxOutputImages
	}
	intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	costTier, err := s.channelModelPriceTierForBilling(*channelModel, priceTierID, capability, intent)
	if err != nil {
		return nil, err
	}
	snapshotCreditCost(order, costTier, requestedBillingQuantity(capability, config), tokenEstimate)
	if order.CostBillingMode == imagebilling.Mode && order.BillingMode != imagebilling.Mode {
		order.ImageInputImages, order.ImageMaxOutputImages, err = imageBillingReservation(intent)
		if err != nil {
			return nil, err
		}
	}
	if freeImage {
		applyGroupFreeImage(order)
	}
	return order, nil
}

func (s *Service) ReserveProxyBilling(userID string, channelID string, modelKey string, capability string, scene string, idempotencyKey string, quantity int64) (*model.BillingOrder, error) {
	return s.ReserveProxyBillingWithBody(userID, channelID, modelKey, capability, scene, idempotencyKey, quantity, nil)
}

func (s *Service) ReserveProxyBillingWithBody(userID string, channelID string, modelKey string, capability string, scene string, idempotencyKey string, quantity int64, requestBody []byte) (*model.BillingOrder, error) {
	enabled, err := s.FeatureEnabled(FeatureCredits)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		idempotencyKey = newID()
	}
	var intents []ModelRequestIntent
	if capability == "image" && json.Valid(requestBody) {
		intent, parseErr := imageProxyIntent(requestBody)
		if parseErr != nil {
			return nil, BadAuthRequest("无法解析图片计费请求")
		}
		intents = append(intents, intent)
	}
	order, err := s.newBillingOrderWithPriceTier(userID, "", "proxy:"+idempotencyKey, channelID, modelKey, capability, firstNonEmpty(strings.TrimSpace(scene), "system_proxy"), quantity, estimateProxyTokens(requestBody), "", intents...)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReserveBillingOrder(order); err != nil {
		if errors.Is(err, repository.ErrInsufficientCredits) {
			return nil, BadAuthRequest("积分不足，请先使用兑换码充值")
		}
		return nil, err
	}
	return order, nil
}

func (s *Service) newBillingOrder(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTier(userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, "")
}

func (s *Service) newBillingOrderWithPriceTier(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate, priceTierID string, intents ...ModelRequestIntent) (*model.BillingOrder, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	pricedAt := time.Now()
	order, err := s.newBillingOrderWithPriceTierAt(access, pricedAt, userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, priceTierID, intents...)
	if err != nil {
		return nil, err
	}
	if active, _ := channelImagePromotion(access, order.Capability, order.ChannelModelID, pricedAt); active {
		applyGroupFreeImage(order)
	}
	return order, nil
}

// newBillingOrderWithPriceTierAt 用 pricedAt 判定分时 Token 规则的时段；新订单传当前时间，
// 同一任务换供应线路时传原订单的创建时间，保证时段在任务创建时锁定。
func (s *Service) newBillingOrderWithPriceTierAt(access *userGroupAccess, pricedAt time.Time, userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate, priceTierID string, intents ...ModelRequestIntent) (*model.BillingOrder, error) {
	item, err := s.repo.ChannelModelByKey(channelID, modelKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("当前模型暂时不可用，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	if capability == "image" && item.Capability != capability {
		return nil, BadAuthRequest("模型能力与计费请求不一致")
	}
	tier, err := s.channelModelPriceTierForBilling(*item, priceTierID, capability, intents...)
	if err != nil {
		return nil, err
	}
	if tier == nil {
		return nil, BadAuthRequest("当前模型尚未配置所选规格的用户积分价格")
	}
	quantity := int64(1)
	amount := int64(0)
	// 视频 Token 的成本用量按上游公式（含参考视频）计算，不受用户侧参考视频计费开关影响；
	// 按秒成本数量与售价数量一致（见 snapshotCreditCost）。
	costEstimate := tokenEstimate
	references := referenceVideoUsage{}
	if capability == "video" && item.Capability == "video" {
		references = tokenEstimate.ReferenceVideos
		tokenEstimate = referenceVideoBillingEstimate(item, capability, tokenEstimate)
	}
	referenceBilled := references.Count > 0 && item.ReferenceVideoBilling && (tier.BillingMode == "per_second" || tier.BillingMode == "token")
	referenceMillis := int64(0)
	if references.RecordedKnown {
		referenceMillis = references.RecordedMillis
	}
	switch tier.BillingMode {
	case imagebilling.Mode:
		if capability != "image" || item.Capability != "image" || len(intents) == 0 {
			return nil, BadAuthRequest("图片用量计费缺少图片请求规格")
		}
	case "fixed_request":
	case "per_second":
		if (item.Capability != "video" && item.Capability != "audio") || capability != item.Capability {
			return nil, BadAuthRequest("按秒计费仅适用于视频或音频生成")
		}
		if requestedQuantity <= 0 {
			return nil, BadAuthRequest("生成时长无效，无法按秒计费")
		}
		quantity = requestedQuantity
		if referenceBilled {
			millis, _, measureErr := references.perSecondMillis()
			if measureErr != nil {
				return nil, measureErr
			}
			referenceSeconds := (millis + 999) / 1000
			if referenceSeconds > math.MaxInt64-quantity {
				return nil, BadAuthRequest("参考视频总时长超出计费范围")
			}
			quantity += referenceSeconds
			referenceMillis = millis
		}
	case "token":
		if tokenEstimate.Err != nil {
			return nil, tokenEstimate.Err
		}
		if !supportsTokenBilling(item.Capability, item.Protocol) || item.Capability != capability {
			return nil, BadAuthRequest("Token 计费仅支持文本和视频生成")
		}
		if capability == "text" && (tokenEstimate.InputTokens <= 0 || tokenEstimate.OutputTokens <= 0) {
			return nil, BadAuthRequest("无法估算文本 Token 用量")
		}
		if capability == "video" && tokenEstimate.OutputTokens <= 0 {
			return nil, BadAuthRequest("无法计算视频 Token 用量，请检查时长与尺寸")
		}
		if capability == "video" && (tier.InputTokenPriceMicrocredits != 0 || tier.CachedTokenPriceMicrocredits != 0 || tier.CacheWriteTokenPriceMicrocredits != 0) {
			return nil, BadAuthRequest("视频 Token 仅按视频用量定价，请将输入与缓存价格设为 0")
		}
		quantity = tokenEstimate.InputTokens + tokenEstimate.OutputTokens
	default:
		return nil, BadAuthRequest("当前模型计费方式暂不支持")
	}
	// 分组是账单的强校验边界：目录隐藏的渠道即使被客户端直接提交，也不能预留积分。
	if err := access.requireChannel(channelID); err != nil {
		return nil, err
	}
	pricedTier := tier
	if referenceBilled {
		if pricedTier, err = referenceVideoPricedTier(tier); err != nil {
			return nil, err
		}
		// 时长未知时公式按 15 秒上限预估；预估值不写进账单快照，流水只记参考视频个数。
		if tier.BillingMode == "token" && tokenEstimate.Video != nil && !tokenEstimate.Video.ReferenceDurationEstimated {
			referenceMillis = int64(math.Round(tokenEstimate.Video.ReferenceSeconds * 1000))
		}
	}
	pricing, prices, err := s.groupTierPrices(access, item, pricedTier, modelKey)
	if err != nil {
		return nil, err
	}
	multiplierBPS := pricing.MultiplierBPS
	var imagePricing *model.ImagePricing
	var imageInputs, imageOutputs int64
	var tokenRules []model.BillingTokenPriceRule
	if tier.BillingMode == imagebilling.Mode {
		imagePricing, err = imagePricingSnapshot(tier.ImagePricing, pricing)
		if err == nil {
			imageInputs, imageOutputs, err = imageBillingReservation(intents[0])
		}
		if err == nil {
			amount, err = imagebilling.Reserve(imagePricing, imageInputs, imageOutputs, multiplierBPS)
		}
		quantity = imageOutputs
	} else if tier.BillingMode == "token" {
		// 时段在此锁定：pricedAt 的东八区时间决定哪些规则可用，结算只再按真实输入 Token 选档。
		tokenRules, err = tokenPriceRuleSnapshot(pricing, item.Capability, tier, pricedAt)
		if err != nil {
			return nil, err
		}
		holdPrices := prices
		if rule, ok := model.MatchBillingTokenPriceRule(tokenRules, tokenEstimate.InputTokens); ok {
			holdPrices = tierCreditPrices{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}
		}
		amount, err = tokenEstimateAmount(&model.ChannelModel{InputTokenPriceMicrocredits: holdPrices.Input, OutputTokenPriceMicrocredits: holdPrices.Output, CachedTokenPriceMicrocredits: holdPrices.Cached, CacheWriteTokenPriceMicrocredits: holdPrices.CacheWrite}, tokenEstimate, multiplierBPS)
	} else {
		amount, err = creditAmount(prices.Unit, quantity, multiplierBPS)
	}
	if err != nil {
		return nil, err
	}
	var videoFormulaTokens int64
	if tier.BillingMode == "token" && tokenEstimate.Video != nil {
		videoFormulaTokens = tokenEstimate.Video.FormulaTokens
	}
	order := &model.BillingOrder{
		ID: newID(), UserID: userID, IdempotencyKey: idempotencyKey, TaskID: taskID,
		ImagePricing: imagePricing, ImageInputImages: imageInputs, ImageMaxOutputImages: imageOutputs,
		ChannelID: channelID, ChannelModelID: item.ID, PriceTierID: tier.ID, PriceTierVersion: tier.PriceVersion, PriceSelectorJSON: tier.SelectorJSON, Model: modelKey, Capability: capability,
		Scene: truncateRunes(scene, 80), BillingMode: tier.BillingMode, PriceVersion: item.PriceVersion,
		UnitPriceMicrocredits: prices.Unit, MultiplierBasisPoints: multiplierBPS, Quantity: quantity, AmountMicrocredits: amount,
		ReservedAmountMicrocredits: amount, InputTokenPriceMicrocredits: prices.Input,
		OutputTokenPriceMicrocredits: prices.Output, CachedTokenPriceMicrocredits: prices.Cached, CacheWriteTokenPriceMicrocredits: prices.CacheWrite,
		UserGroup: pricing.GroupCode, PriceCurrency: pricing.Currency, CurrencyRateMicrocredits: pricing.RateMicrocredits,
		VideoFormulaTokens:   videoFormulaTokens,
		ReferenceVideoCount:  references.Count,
		ReferenceVideoMillis: referenceMillis,
		ReferenceVideoBilled: referenceBilled,
		Status:               model.BillingStatusReserved,
	}
	if order.TokenPriceRulesJSON, err = model.EncodeBillingTokenPriceRules(tokenRules); err != nil {
		return nil, err
	}
	snapshotCreditCost(order, tier, requestedQuantity, costEstimate)
	if order.CostBillingMode == imagebilling.Mode && order.BillingMode != imagebilling.Mode {
		if len(intents) == 0 {
			return nil, BadAuthRequest("图片用量成本缺少实际请求规格")
		}
		order.ImageInputImages, order.ImageMaxOutputImages, err = imageBillingReservation(intents[0])
		if err != nil {
			return nil, err
		}
	}
	return order, nil
}

// tokenPriceRuleSnapshot 选出 at 所在东八区时段内启用的分时与上下文规则，并按与基础价相同的
// 分组货币换算转成微积分，作为订单结算候选。只有文本 Token 档会产生候选。
func tokenPriceRuleSnapshot(pricing groupPricing, capability string, tier *model.ChannelModelPriceTier, at time.Time) ([]model.BillingTokenPriceRule, error) {
	if tier == nil || capability != "text" || tier.BillingMode != "token" || !tier.TokenPriceRulesEnabled {
		return nil, nil
	}
	var result []model.BillingTokenPriceRule
	for index, rule := range tier.TokenPriceRules {
		if !rule.Enabled || !rule.MatchesTime(at) {
			continue
		}
		candidate := model.BillingTokenPriceRule{Rule: index + 1, MinInputTokens: rule.MinInputTokens, MaxInputTokens: rule.MaxInputTokens}
		for _, pair := range []struct {
			source int64
			target *int64
		}{
			{rule.InputTokenPriceMicrocredits, &candidate.Input},
			{rule.OutputTokenPriceMicrocredits, &candidate.Output},
			{rule.CachedTokenPriceMicrocredits, &candidate.Cached},
			{rule.CacheWriteTokenPriceMicrocredits, &candidate.CacheWrite},
		} {
			converted, err := pricing.convertPrice(pair.source)
			if err != nil {
				return nil, err
			}
			*pair.target = converted
		}
		result = append(result, candidate)
	}
	return result, nil
}

// tierCreditPrices 是换算为微积分后的价格档单价。
type tierCreditPrices struct {
	Unit, Input, Output, Cached, CacheWrite int64
}

// groupTierPrices 把价格档按模型计价货币和用户分组换算成微积分，并合成全局积分策略倍率与分组倍率。
// 目录展示和账单共用这一函数，保证用户看到的单价与实际预留一致。
func (s *Service) groupTierPrices(access *userGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	policy, err := s.creditPolicy()
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	return groupTierPricesWithPolicy(policy, access, item, tier, modelKey)
}

func groupTierPricesWithPolicy(policy CreditPolicy, access *userGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	pricing, err := access.pricing(item.PriceCurrency, modelKey)
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	policyBPS := policy.DefaultMultiplierBPS
	if configured := policy.ModelMultiplierBPS[modelKey]; configured > 0 {
		policyBPS = configured
	}
	pricing.MultiplierBPS = combineMultiplierBPS(policyBPS, pricing.MultiplierBPS)
	var prices tierCreditPrices
	for _, pair := range []struct {
		source int64
		target *int64
	}{
		{tier.UnitPriceMicrocredits, &prices.Unit},
		{tier.InputTokenPriceMicrocredits, &prices.Input},
		{tier.OutputTokenPriceMicrocredits, &prices.Output},
		{tier.CachedTokenPriceMicrocredits, &prices.Cached},
		{tier.CacheWriteTokenPriceMicrocredits, &prices.CacheWrite},
	} {
		converted, convertErr := pricing.convertPrice(pair.source)
		if convertErr != nil {
			return groupPricing{}, tierCreditPrices{}, convertErr
		}
		*pair.target = converted
	}
	return pricing, prices, nil
}

func (s *Service) channelModelPriceTierForBilling(channelModel model.ChannelModel, priceTierID string, capability string, intents ...ModelRequestIntent) (*model.ChannelModelPriceTier, error) {
	intent := ModelRequestIntent{Capability: capability, Options: map[string]any{}}
	if len(intents) > 0 {
		intent = intents[0]
		if normalizeCapability(intent.Capability) == "" {
			intent.Capability = capability
		}
	}
	var specs []CapabilitySpec
	if normalizeCapability(capability) == "image" && strings.TrimSpace(channelModel.CapabilityConfigJSON) != "" {
		spec, err := channelModelCapabilitySpec(channelModel, s.protocolRegistry())
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
		intent = normalizeImageSizeIntent(spec, intent)
	}
	if priceTierID != "" {
		for index := range channelModel.PriceTiers {
			tier := &channelModel.PriceTiers[index]
			if tier.ID == priceTierID && tier.Enabled && tier.PriceConfigured {
				if len(specs) > 0 && specs[0].ImageParameters != nil {
					selector := model.DecodeSKUSelector(tier.SelectorJSON)
					if err := validateImageParameterPriceSelector(specs[0].ImageParameters, selector); err != nil {
						return nil, err
					}
					if matched, _ := matchSKUSelector(selector, imagePriceSelectorForParameters(specs[0].ImageParameters, intent)); !matched {
						return nil, BadAuthRequest("价格档与实际图片参数不一致")
					}
				}
				return tier, nil
			}
		}
		return nil, nil
	}
	return channelModelPriceTierForIntent(channelModel, intent, specs...), nil
}

func estimateTaskTokens(input map[string]any) tokenBillingEstimate {
	encoded, _ := json.Marshal(input)
	return tokenBillingEstimate{InputTokens: estimatedTokens(encoded), OutputTokens: maxOutputTokens(input)}
}

func estimateTaskBillingTokens(input map[string]any, capability string) tokenBillingEstimate {
	if capability == "video" {
		estimate := estimateArkVideoTokens(input)
		estimate.ReferenceVideos = referenceVideoUsageFromInput(input)
		return estimate
	}
	if capability == "audio" {
		// Qwen TTS settles from provider usage. Reserve conservatively from the
		// spoken text so an audio task does not inherit the text model's fixed
		// 4096 output-token estimate regardless of its length.
		chars := int64(utf8.RuneCountInString(stringValue(input["prompt"])))
		return tokenBillingEstimate{InputTokens: max(1, (chars*6+4)/5), OutputTokens: max(64, chars*6)}
	}
	return estimateTaskTokens(input)
}

func estimateProxyTokens(body []byte) tokenBillingEstimate {
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	return tokenBillingEstimate{InputTokens: estimatedTokens(body), OutputTokens: maxOutputTokens(payload)}
}

func estimatedTokens(value []byte) int64 {
	count := int64((len([]rune(string(value))) + 3) / 4)
	if count < 1 {
		return 1
	}
	return count
}

func maxOutputTokens(payload map[string]any) int64 {
	for _, key := range []string{"max_output_tokens", "max_tokens", "maxOutputTokens"} {
		value, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(payload[key])), 10, 64)
		if err == nil && value > 0 {
			if value > 131072 {
				return 131072
			}
			return value
		}
	}
	if config, ok := payload["config"].(map[string]any); ok {
		return maxOutputTokens(config)
	}
	return 4096
}

// Token 单价按每百万 Token 配置；预授权按输入价与缓存写入价中较高者估算全部输入 Token，
// 缓存写入通常贵于普通输入，避免写入缓存后实际费用超出预留。真实结算再按 usage 拆分。
func tokenEstimateAmount(item *model.ChannelModel, estimate tokenBillingEstimate, multiplierBPS int64) (int64, error) {
	if estimate.Err != nil {
		return 0, estimate.Err
	}
	if item == nil || estimate.InputTokens < 0 || estimate.OutputTokens <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("Token 计费参数无效")
	}
	amount, err := kernel.TokenBillingAmount(multiplierBPS,
		kernel.TokenBillingTerm{Tokens: estimate.InputTokens, PriceMicrocredits: max(item.InputTokenPriceMicrocredits, item.CacheWriteTokenPriceMicrocredits)},
		kernel.TokenBillingTerm{Tokens: estimate.OutputTokens, PriceMicrocredits: item.OutputTokenPriceMicrocredits},
	)
	if errors.Is(err, kernel.ErrTokenBillingOverflow) {
		return 0, errors.New("Token 计费金额溢出")
	}
	if err != nil {
		return 0, errors.New("Token 计费参数无效")
	}
	return amount, nil
}

func billingQuantity(capability string, value any) int64 {
	if capability != "video" && capability != "audio" {
		return 1
	}
	quantity, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	if err != nil || quantity <= 0 {
		return 0
	}
	return quantity
}

// requestedBillingQuantity is the quantity reserved before a provider has
// returned the generated media. Audio output length is not known at request
// time, so an audio per-second order uses one second as the minimum
// preauthorization unless the caller explicitly supplied audioSeconds.
// Settlement must replace this estimate with the measured output duration.
func requestedBillingQuantity(capability string, config map[string]any) int64 {
	if capability == "audio" {
		if config == nil {
			return 1
		}
		value, present := config["audioSeconds"]
		if !present || strings.TrimSpace(fmt.Sprint(value)) == "" {
			return 1
		}
		return billingQuantity(capability, value)
	}
	if config == nil {
		return billingQuantity(capability, nil)
	}
	return billingQuantity(capability, config["videoSeconds"])
}

func (s *Service) MarkBillingRunning(orderID string) error {
	return s.taskBilling().MarkBillingRunning(orderID)
}

func (s *Service) SettleBilling(orderID string, providerRequestID string) error {
	return s.taskBilling().SettleBilling(orderID, providerRequestID)
}

func (s *Service) RefundBilling(orderID string, errorText string) error {
	return s.taskBilling().RefundBilling(orderID, errorText)
}

func (s *Service) MarkBillingUncertain(orderID string, errorText string) error {
	return s.taskBilling().MarkBillingUncertain(orderID, errorText)
}

func (s *Service) BillingFailureRequiresReview(orderID string, taskID string, err error) bool {
	return s.taskBilling().BillingFailureRequiresReview(orderID, taskID, err)
}

func newRedeemCode() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return hex.EncodeToString(raw[:]), nil
}

func hashRedeemCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}
