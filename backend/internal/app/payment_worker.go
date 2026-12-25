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
	orders, err := s.repo.ClaimExpiredPaymentOrders(32)
	if err != nil {
		log.Printf("expired payment order claim failed: %v", err)
		return
	}
	for index := range orders {
		order := &orders[index]
		operationContext, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := s.closePaymentOrder(operationContext, order)
		cancel()
		if err != nil {
			if restoreErr := s.repo.RestoreClosingPaymentOrder(order.ID, safePaymentError(err)); restoreErr != nil {
				log.Printf("payment order restore closing failed: order_id=%s provider=%s error_type=%T", order.ID, order.ProviderID, restoreErr)
			}
		}
	}
}

func (s *Service) queryPendingPaymentOrders(ctx context.Context) {
	orders, err := s.repo.PaymentOrdersNeedingQuery(time.Now().Add(-30*time.Second), 32)
	if err != nil {
		log.Printf("pending payment order query failed: %v", err)
		return
	}
	for index := range orders {
		operationContext, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := s.queryPaymentOrder(operationContext, &orders[index])
		cancel()
		if err != nil {
			log.Printf("payment order compensation query failed: order=%s error_type=%T reason=%s", orders[index].ID, err, paymentSafeDiagnostic(err))
		}
	}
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
	var providerErr *payment.ProviderError
	if errors.As(err, &providerErr) && providerErr.Code != "" {
		return truncateRunes(providerErr.Code, 1000)
	}
	return truncateRunes(fmt.Sprintf("%T", err), 1000)
}
