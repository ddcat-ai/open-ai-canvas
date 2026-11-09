package repository

import (
	"time"

	"yingce/backend/internal/model"
)

type WalletHistoryEntry struct {
	ID                         string                 `json:"id"`
	UserID                     string                 `json:"userId"`
	Type                       model.CreditLedgerType `json:"type"`
	AmountMicrocredits         int64                  `json:"amountMicrocredits"`
	PlanAmountMicrocredits     int64                  `json:"planAmountMicrocredits"`
	AccountAmountMicrocredits  int64                  `json:"accountAmountMicrocredits"`
	AvailableAfterMicrocredits *int64                 `json:"availableAfterMicrocredits"`
	ReservedAfterMicrocredits  *int64                 `json:"reservedAfterMicrocredits"`
	BillingOrderID             string                 `json:"billingOrderId,omitempty"`
	TaskID                     string                 `json:"taskId,omitempty"`
	PaymentOrderID             string                 `json:"paymentOrderId,omitempty"`
	Model                      string                 `json:"model,omitempty"`
	ChannelID                  string                 `json:"channelId,omitempty"`
	Scene                      string                 `json:"scene,omitempty"`
	Note                       string                 `json:"note,omitempty"`
	CreatedAt                  time.Time              `json:"createdAt"`
}

const walletHistorySources = `
	SELECT l.id, l.user_id, l.type, l.amount_microcredits,
		0 AS plan_amount_microcredits,
		CASE WHEN l.type = 'consume' THEN -l.amount_microcredits ELSE 0 END AS account_amount_microcredits,
		l.available_after_microcredits, l.reserved_after_microcredits,
		l.billing_order_id, COALESCE(b.task_id, '') AS task_id, l.payment_order_id, l.model, l.channel_id, l.scene, l.note, l.created_at
	FROM credit_ledger_entries AS l
	LEFT JOIN billing_orders AS b ON b.id = l.billing_order_id
	WHERE l.user_id = ? AND l.type <> 'reserve'
		AND NOT (l.type = 'consume' AND EXISTS (
			SELECT 1 FROM billing_orders AS settled
			WHERE settled.id = l.billing_order_id AND settled.user_id = l.user_id
				AND settled.status = 'settled' AND settled.plan_consumed_microcredits > 0))
	UNION ALL
	SELECT 'plan:' || b.id AS id, b.user_id, 'consume' AS type,
		-b.actual_amount_microcredits AS amount_microcredits,
		b.plan_consumed_microcredits AS plan_amount_microcredits,
		b.actual_amount_microcredits - b.plan_consumed_microcredits AS account_amount_microcredits,
		NULL AS available_after_microcredits, NULL AS reserved_after_microcredits,
		b.id AS billing_order_id, COALESCE(b.task_id, '') AS task_id, '' AS payment_order_id,
		b.model, b.channel_id, b.scene, '' AS note, b.settled_at AS created_at
	FROM billing_orders AS b
	WHERE b.user_id = ? AND b.status = 'settled' AND b.plan_consumed_microcredits > 0 AND b.settled_at IS NOT NULL
	UNION ALL
	SELECT 'plan:' || b.id AS id, b.user_id, 'consume' AS type,
		-b.actual_amount_microcredits AS amount_microcredits,
		b.plan_consumed_microcredits AS plan_amount_microcredits,
		b.actual_amount_microcredits - b.plan_consumed_microcredits AS account_amount_microcredits,
		NULL AS available_after_microcredits, NULL AS reserved_after_microcredits,
		b.id AS billing_order_id, COALESCE(b.task_id, '') AS task_id, '' AS payment_order_id,
		b.model, b.channel_id, b.scene, '' AS note, b.created_at AS created_at
	FROM billing_orders AS b
	WHERE b.user_id = ? AND b.status = 'settled' AND b.plan_consumed_microcredits > 0 AND b.settled_at IS NULL`

func walletHistoryFilter(entryType string) string {
	switch entryType {
	case "income":
		return " WHERE type IN ('redeem', 'admin_grant', 'admin_adjustment', 'signup_bonus', 'checkin_bonus', 'payment_topup', 'plan_compensation', 'invite_transfer')"
	case "consume":
		return " WHERE type = 'consume'"
	case "refund":
		return " WHERE type = 'refund'"
	default:
		return ""
	}
}

func (r *Repository) WalletHistory(userID string, entryType string, limit int, offset int) ([]WalletHistoryEntry, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	source := "(" + walletHistorySources + ") AS history"
	filter := walletHistoryFilter(entryType)
	var total int64
	if err := r.db.Raw("SELECT COUNT(*) FROM "+source+filter, userID, userID, userID).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var entries []WalletHistoryEntry
	if err := r.db.Raw("SELECT * FROM "+source+filter+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", userID, userID, userID, limit, offset).
		Scan(&entries).Error; err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}
