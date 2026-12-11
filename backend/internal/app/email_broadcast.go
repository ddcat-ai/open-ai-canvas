package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/emailtpl"
	"yingce/backend/internal/model"
)

const emailBatchRecipientLimit = 10000

type CreateEmailBatchRequest struct {
	Mode           string   `json:"mode"`
	Emails         string   `json:"emails"`
	UserIDs        []string `json:"userIds"`
	Subject        string   `json:"subject"`
	Content        string   `json:"content"`
	IdempotencyKey string   `json:"idempotencyKey"`
}

type EmailBatchSummary struct {
	ID          string           `json:"id"`
	ActorID     string           `json:"actorId"`
	Mode        string           `json:"mode"`
	Subject     string           `json:"subject"`
	Content     string           `json:"content"`
	Skipped     int              `json:"skipped"`
	CreatedAt   time.Time        `json:"createdAt"`
	CompletedAt *time.Time       `json:"completedAt,omitempty"`
	Counts      map[string]int64 `json:"counts"`
	Total       int64            `json:"total"`
}

type EmailBatchPage struct {
	Batches  []EmailBatchSummary `json:"batches"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
}

type EmailBatchDetail struct {
	Batch      EmailBatchSummary           `json:"batch"`
	Recipients []model.EmailBatchRecipient `json:"recipients"`
	Total      int64                       `json:"total"`
	Page       int                         `json:"page"`
	PageSize   int                         `json:"pageSize"`
}

func (s *Service) CreateEmailBatch(actor *model.User, req CreateEmailBatchRequest) (*EmailBatchSummary, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if strings.IndexFunc(req.Subject, unicode.IsControl) >= 0 {
		return nil, BadAuthRequest("邮件主题不能包含换行或控制字符")
	}
	req.Subject = strings.TrimSpace(req.Subject)
	req.Content = strings.TrimSpace(strings.ReplaceAll(req.Content, "\r\n", "\n"))
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if req.Subject == "" || utf8.RuneCountInString(req.Subject) > 200 || req.Content == "" || utf8.RuneCountInString(req.Content) > 20000 {
		return nil, BadAuthRequest("请填写邮件主题和内容，主题最多 200 字，内容最多 20000 字")
	}
	if req.IdempotencyKey == "" || len(req.IdempotencyKey) > 128 || strings.IndexFunc(req.IdempotencyKey, unicode.IsControl) >= 0 {
		return nil, BadAuthRequest("发送请求标识无效，请重新打开群发窗口")
	}
	emails := []string{}
	userIDs := []string{}
	seen := map[string]bool{}
	switch req.Mode {
	case "all":
	case "emails":
		count := 0
		for index, line := range strings.Split(req.Emails, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			count++
			if count > emailBatchRecipientLimit {
				return nil, BadAuthRequest("每次最多填写 10000 个收件邮箱")
			}
			email, valid := emailBatchAddress(line)
			if !valid {
				return nil, BadAuthRequest(fmt.Sprintf("第 %d 行邮箱格式不正确，请每行填写一个邮箱", index+1))
			}
			if !seen[email] {
				seen[email] = true
				emails = append(emails, email)
			}
		}
		if len(emails) == 0 || len(emails) > emailBatchRecipientLimit {
			return nil, BadAuthRequest("请填写 1 至 10000 个收件邮箱")
		}
		sort.Strings(emails)
	case "users":
		if len(req.UserIDs) == 0 || len(req.UserIDs) > emailBatchRecipientLimit {
			return nil, BadAuthRequest("请选择 1 至 10000 位用户")
		}
		for _, rawID := range req.UserIDs {
			id := strings.TrimSpace(rawID)
			if id == "" {
				return nil, BadAuthRequest("所选用户无效，请重新选择")
			}
			if !seen[id] {
				seen[id] = true
				userIDs = append(userIDs, id)
			}
		}
		sort.Strings(userIDs)
	default:
		return nil, BadAuthRequest("请选择有效的收件人范围")
	}
	// Hash the requested audience, not today's user snapshot, so a transport retry
	// returns the original batch even if user addresses changed in the meantime.
	req.Emails, req.UserIDs = strings.Join(emails, "\n"), userIDs
	hashInput := req
	hashInput.IdempotencyKey = ""
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return nil, err
	}
	requestHash := hashToken(string(raw))
	previous, err := s.repo.EmailBatchByKey(actor.ID, req.IdempotencyKey)
	if err == nil {
		if previous.RequestHash != requestHash {
			return nil, NewAppError(409, "这次发送请求的内容已变化，请重新提交")
		}
		return s.emailBatchSummary(previous)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	enabled, err := s.authDomain().EmailEnabled()
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, BadAuthRequest("请先配置并开启邮件服务")
	}
	batch := &model.EmailBatch{ID: newID(), ActorID: actor.ID, IdempotencyKey: req.IdempotencyKey, RequestHash: requestHash, Mode: req.Mode, Subject: req.Subject, Content: req.Content, CreatedAt: time.Now().UTC()}
	recipients := []model.EmailBatchRecipient{}
	seen = map[string]bool{}
	add := func(userID, email string) {
		if !seen[email] {
			seen[email] = true
			recipients = append(recipients, model.EmailBatchRecipient{ID: newID(), BatchID: batch.ID, UserID: userID, Email: email})
		}
	}
	if req.Mode == "emails" {
		for _, email := range emails {
			add("", email)
		}
	} else {
		users, err := s.repo.EmailRecipientUsers(userIDs)
		if err != nil {
			return nil, err
		}
		if req.Mode == "users" && len(users) != len(userIDs) {
			return nil, BadAuthRequest("部分所选用户已不存在，请重新选择")
		}
		for _, user := range users {
			email, valid := emailBatchAddress(user.Email)
			if !valid {
				batch.Skipped++
				continue
			}
			add(user.ID, email)
		}
	}
	if len(recipients) == 0 {
		batch.CompletedAt = &batch.CreatedAt
	}
	stored, _, err := s.repo.CreateEmailBatch(batch, recipients)
	if err != nil {
		return nil, err
	}
	if stored.RequestHash != requestHash {
		return nil, NewAppError(409, "这次发送请求的内容已变化，请重新提交")
	}
	return s.emailBatchSummary(stored)
}

func emailBatchAddress(raw string) (string, bool) {
	email := normalizeEmail(raw)
	parsed, err := mail.ParseAddress(email)
	return email, err == nil && parsed.Address == email && len(email) <= 160 && strings.IndexFunc(email, unicode.IsControl) < 0
}

func summarizeEmailBatch(batch model.EmailBatch, counts map[string]int64) EmailBatchSummary {
	result := EmailBatchSummary{ID: batch.ID, ActorID: batch.ActorID, Mode: batch.Mode, Subject: batch.Subject, Content: batch.Content, Skipped: batch.Skipped, CreatedAt: batch.CreatedAt, CompletedAt: batch.CompletedAt, Counts: map[string]int64{}}
	for _, status := range []string{"pending", "sending", "sent", "failed", "unknown"} {
		result.Counts[status] = counts[status]
		result.Total += counts[status]
	}
	return result
}

func (s *Service) emailBatchSummary(batch *model.EmailBatch) (*EmailBatchSummary, error) {
	counts, err := s.repo.EmailBatchCounts([]string{batch.ID})
	if err != nil {
		return nil, err
	}
	result := summarizeEmailBatch(*batch, counts[batch.ID])
	return &result, nil
}

func (s *Service) AdminEmailBatches(actor *model.User, page, pageSize int) (*EmailBatchPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, pageSize = normalizeAdminPage(page, pageSize)
	rows, total, err := s.repo.EmailBatches(pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	counts, err := s.repo.EmailBatchCounts(ids)
	if err != nil {
		return nil, err
	}
	result := &EmailBatchPage{Batches: []EmailBatchSummary{}, Total: total, Page: page, PageSize: pageSize}
	for _, row := range rows {
		result.Batches = append(result.Batches, summarizeEmailBatch(row, counts[row.ID]))
	}
	return result, nil
}

func (s *Service) AdminEmailBatch(actor *model.User, id string, page, pageSize int) (*EmailBatchDetail, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	batch, err := s.repo.EmailBatch(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("群发记录不存在")
	}
	if err != nil {
		return nil, err
	}
	summary, err := s.emailBatchSummary(batch)
	if err != nil {
		return nil, err
	}
	page, pageSize = normalizeAdminPage(page, pageSize)
	recipients, total, err := s.repo.EmailBatchRecipients(id, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	return &EmailBatchDetail{Batch: *summary, Recipients: recipients, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Service) startEmailBatchWorker() {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			if err := s.runEmailBatchTick(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				slog.Warn("email batch worker failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func (s *Service) runEmailBatchTick(ctx context.Context, now time.Time) error {
	if s.IsDraining() || ctx.Err() != nil {
		return nil
	}
	lease, acquired, err := s.coordinator.AcquireLease(ctx, "admin-email-batch", 1, 90*time.Second)
	if err != nil || !acquired {
		return err
	}
	defer lease.Release()
	if err := s.repo.RecoverEmailBatchRecipients(now.Add(-2*time.Minute), now); err != nil {
		return err
	}
	if err := s.repo.CompleteFinishedEmailBatches(now); err != nil {
		return err
	}
	enabled, err := s.authDomain().EmailEnabled()
	if err != nil || !enabled {
		return err
	}
	rows, err := s.repo.PendingEmailBatchRecipients(1)
	if err != nil || len(rows) == 0 {
		return err
	}
	allowed, err := s.coordinator.Allow(ctx, "admin-email-batch-send", 1, time.Second)
	if err != nil || !allowed {
		return err
	}
	recipient := rows[0]
	batch, err := s.repo.EmailBatch(recipient.BatchID)
	if err != nil {
		return err
	}
	rendered, err := emailtpl.RenderNotice(emailtpl.NoticeEmail{Brand: s.authDomain().EmailBrandName(), Subject: batch.Subject, Heading: batch.Subject, Lines: strings.Split(batch.Content, "\n")})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	claimed, err := s.repo.ClaimEmailBatchRecipient(recipient.ID, time.Now().UTC())
	if err != nil || !claimed {
		return err
	}
	deliveryErr := s.authDomain().SendSystemEmail(auth.EmailDelivery{Purpose: auth.EmailPurposeAdminBroadcast, UserID: recipient.UserID, Recipient: recipient.Email, Mail: auth.OutgoingMail{Subject: rendered.Subject, Text: rendered.Text, HTML: rendered.HTML}})
	status, reason := "sent", ""
	if deliveryErr != nil {
		status, reason = "failed", "邮件发送失败，详情请查看邮件发送记录"
		if auth.EmailDeliveryUncertain(deliveryErr) {
			status, reason = "unknown", "发送结果不确定，请核对收件箱后再决定是否重发"
		}
	}
	// Persist the SMTP outcome even when shutdown canceled the worker context.
	if err := s.repo.FinishEmailBatchRecipient(recipient.ID, status, reason, time.Now().UTC()); err != nil {
		return err
	}
	return s.repo.CompleteFinishedEmailBatches(time.Now().UTC())
}
