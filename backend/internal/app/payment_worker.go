// 支付后台 worker：消费异步通知、关闭过期订单、补查待支付订单。
//
// 通知与补查走同一条 applyPaymentResult 幂等入账路径，重复通知不会重复加积分。

package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/payment"
)

func (s *Service) startPaymentWorker(ctx context.Context) {
	s.runWorkerLoop(func(ctx context.Context) {
		s.drainPaymentNotifications()
		notificationTicker := time.NewTicker(15 * time.Second)
		defer notificationTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-notificationTicker.C:
				s.drainPaymentNotifications()
			}
		}
	})
	s.runWorkerLoop(func(ctx context.Context) {
		s.reconcileExpiredPaymentOrders(ctx)
		orderTicker := time.NewTicker(15 * time.Second)
		defer orderTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-orderTicker.C:
				s.reconcileExpiredPaymentOrders(ctx)
				s.queryPendingPaymentOrders(ctx)
			}
		}
	})
	s.runWorkerLoop(func(ctx context.Context) {
		s.maybeRunDailyPaymentReconciliation(ctx)
		reconciliationTicker := time.NewTicker(30 * time.Minute)
		defer reconciliationTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-reconciliationTicker.C:
				s.maybeRunDailyPaymentReconciliation(ctx)
			}
		}
	})
}

func (s *Service) drainPaymentNotifications() {
	items, err := s.repo.PendingPaymentNotifications(32)
	if err != nil {
		log.Printf("payment notification query failed: %v", err)
		return
	}
	for index := range items {
		item := &items[index]
		if err := s.processPaymentNotification(item); err != nil {
			delay := time.Duration(math.Pow(2, math.Min(float64(item.Attempts), 8))) * 5 * time.Second
			if retryErr := s.repo.RetryPaymentNotification(item.ID, safePaymentError(err), time.Now().Add(delay)); retryErr != nil {
				log.Printf("payment notification retry write failed: notification_id=%s provider=%s error_type=%T", item.ID, item.ProviderID, retryErr)
			}
			if item.Attempts+1 >= maxPaymentNotificationAttempts {
				log.Printf("payment notification retry limit reached: notification_id=%s provider=%s order_id=%s attempts=%d reason=%s", item.ID, item.ProviderID, item.PaymentOrderID, item.Attempts+1, paymentSafeDiagnostic(err))
			}
		}
	}
}

const maxPaymentNotificationAttempts = 20

func (s *Service) reconcileExpiredPaymentOrders(ctx context.Context) {
	if s.coordinator != nil {
		release, acquired, err := s.coordinator.Acquire(ctx, "payment-worker:expire-orders", 1, 60*time.Second)
		if err != nil {
			log.Printf("expired payment order lock failed: %v", err)
			return
		}
		if !acquired {
			return
		}
		defer release()
	}
	skipProviders := s.coolingDownPaymentProviders(time.Now())
	claims, err := s.repo.ClaimExpiredPaymentOrders(32, paymentExpiredRetryCooldown, skipProviders)
	if err != nil {
		log.Printf("expired payment order claim failed: %v", err)
		return
	}
	tickBlocked := make(map[string]bool)
	for index := range claims {
		claim := &claims[index]
		order := &claim.Order
		if tickBlocked[order.ProviderID] || s.paymentProviderCoolingDown(order.ProviderID, time.Now()) {
			if restoreErr := s.repo.RestoreClosingPaymentOrder(order.ID, claim.PreviousStatus, order.LastError, false); restoreErr != nil {
				log.Printf("payment order restore closing failed: order_id=%s provider=%s error_type=%T", order.ID, order.ProviderID, restoreErr)
			}
			continue
		}
		operationContext, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := s.closePaymentOrder(operationContext, order)
		cancel()
		if err != nil {
			code := safePaymentError(err)
			if restoreErr := s.repo.RestoreClosingPaymentOrder(order.ID, claim.PreviousStatus, code, isPaymentProviderError(err)); restoreErr != nil {
				log.Printf("payment order restore closing failed: order_id=%s provider=%s error_type=%T", order.ID, order.ProviderID, restoreErr)
			}
			if backoff := s.recordPaymentProviderFailure(order.ProviderID, err, time.Now()); backoff > 0 {
				tickBlocked[order.ProviderID] = true
				log.Printf("expired payment order close failed: order=%s provider=%s code=%s backoff=%s", order.ID, order.ProviderID, code, backoff)
			}
		} else {
			s.recordPaymentProviderSuccess(order.ProviderID)
		}
	}
}

func (s *Service) queryPendingPaymentOrders(ctx context.Context) {
	if s.coordinator != nil {
		release, acquired, err := s.coordinator.Acquire(ctx, "payment-worker:pending-orders", 1, 60*time.Second)
		if err != nil {
			log.Printf("pending payment order lock failed: %v", err)
			return
		}
		if !acquired {
			return
		}
		defer release()
	}
	now := time.Now()
	orders, err := s.repo.PaymentOrdersNeedingQuery(now.Add(-paymentPendingQueryInterval), 32, s.coolingDownPaymentProviders(now))
	if err != nil {
		log.Printf("pending payment order query failed: %v", err)
		return
	}
	tickBlocked := make(map[string]bool)
	for index := range orders {
		order := &orders[index]
		if tickBlocked[order.ProviderID] || s.paymentProviderCoolingDown(order.ProviderID, time.Now()) {
			continue
		}
		operationContext, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := s.queryPaymentOrder(operationContext, order)
		cancel()
		if err != nil {
			code := safePaymentError(err)
			if backoff := s.recordPaymentProviderFailure(order.ProviderID, err, time.Now()); backoff > 0 {
				tickBlocked[order.ProviderID] = true
				log.Printf("payment order compensation query failed: order=%s provider=%s code=%s backoff=%s", order.ID, order.ProviderID, code, backoff)
			} else {
				log.Printf("payment order compensation query failed: order=%s error_type=%T reason=%s", order.ID, err, paymentSafeDiagnostic(err))
			}
		}
	}
}

func isPaymentProviderError(err error) bool {
	var providerErr *payment.ProviderError
	return errors.As(err, &providerErr)
}

func isPaymentWAFOrRateLimitCode(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	return strings.HasSuffix(code, "_403") || strings.HasSuffix(code, "_429") || code == "xunhupay_http_error"
}

func (s *Service) paymentProviderCoolingDown(providerID string, now time.Time) bool {
	if providerID == "" {
		return false
	}
	s.paymentBackoffMu.Lock()
	defer s.paymentBackoffMu.Unlock()
	entry, ok := s.paymentBackoffs[providerID]
	return ok && now.Before(entry.until)
}

func (s *Service) coolingDownPaymentProviders(now time.Time) []string {
	s.paymentBackoffMu.Lock()
	defer s.paymentBackoffMu.Unlock()
	if len(s.paymentBackoffs) == 0 {
		return nil
	}
	providers := make([]string, 0, len(s.paymentBackoffs))
	for id, entry := range s.paymentBackoffs {
		if now.Before(entry.until) {
			providers = append(providers, id)
		}
	}
	return providers
}

func (s *Service) recordPaymentProviderSuccess(providerID string) {
	if providerID == "" {
		return
	}
	s.paymentBackoffMu.Lock()
	delete(s.paymentBackoffs, providerID)
	s.paymentBackoffMu.Unlock()
}

func (s *Service) recordPaymentProviderFailure(providerID string, err error, now time.Time) time.Duration {
	if providerID == "" || err == nil {
		return 0
	}
	var providerErr *payment.ProviderError
	if !errors.As(err, &providerErr) {
		return 0
	}
	base := paymentProviderBackoffBase
	if isPaymentWAFOrRateLimitCode(providerErr.Code) {
		base = paymentProviderWAFBackoffBase
	}
	s.paymentBackoffMu.Lock()
	defer s.paymentBackoffMu.Unlock()
	if s.paymentBackoffs == nil {
		s.paymentBackoffs = make(map[string]paymentProviderBackoff)
	}
	entry := s.paymentBackoffs[providerID]
	entry.failures++
	shift := min(entry.failures-1, 5)
	backoff := base << shift
	if backoff > paymentProviderBackoffMax {
		backoff = paymentProviderBackoffMax
	}
	entry.until = now.Add(backoff)
	s.paymentBackoffs[providerID] = entry
	return backoff
}

// PaymentProviderErrorCode 提取支付渠道错误中的安全错误码，避免把上游正文或密钥写入日志。
func PaymentProviderErrorCode(err error) string {
	var providerErr *payment.ProviderError
	if errors.As(err, &providerErr) && strings.TrimSpace(providerErr.Code) != "" {
		return truncateRunes(strings.TrimSpace(providerErr.Code), 120)
	}
	return ""
}

var paymentLogSensitiveParam = regexp.MustCompile(`(?i)([?&](?:key|sign|secret|token|appsecret)=)[^&\s]+`)

// paymentSafeDiagnostic returns a concise, secret-safe reason for logs and alerts.
// It never unwraps ProviderError.Cause (which can contain URLs with merchant keys).
func paymentSafeDiagnostic(err error) string {
	if err == nil {
		return ""
	}
	text := ""
	var providerErr *payment.ProviderError
	if errors.As(err, &providerErr) {
		code := strings.TrimSpace(providerErr.Code)
		msg := strings.TrimSpace(providerErr.Message)
		switch {
		case code != "" && msg != "" && code != msg:
			text = code + ": " + msg
		case msg != "":
			text = msg
		default:
			text = code
		}
	} else {
		text = err.Error()
	}
	text = paymentLogSensitiveParam.ReplaceAllString(text, "$1[redacted]")
	text = strings.Join(strings.Fields(text), " ")
	return truncateRunes(text, 400)
}

func safePaymentError(err error) string {
	if err == nil {
		return ""
	}
	if code := PaymentProviderErrorCode(err); code != "" {
		return code
	}
	return truncateRunes(fmt.Sprintf("%T", err), 1000)
}
