package repository

import (
	"time"

	"yingce/backend/internal/model"
)

// WalletHistoryEntry is a read projection: one billing order or one standalone credit entry.
type WalletHistoryEntry struct {
	PlanAmountMicrocredits    int64               `json:"planAmountMicrocredits"`
	AccountAmountMicrocredits int64               `json:"accountAmountMicrocredits"`
	TaskID                    string              `json:"taskId,omitempty"`
	ChannelID                 string              `json:"channelId,omitempty"`
	ID                        string              `json:"id"`
	Type                      string              `json:"type"`
	AmountMicrocredits        int64               `json:"amountMicrocredits"`
	Model                     string              `json:"model,omitempty"`
	ModelDisplayName          string              `json:"modelDisplayName,omitempty"`
	Scene                     string              `json:"scene,omitempty"`
	Note                      string              `json:"note,omitempty"`
	CreatedAt                 time.Time           `json:"createdAt"`
	BillingOrderID            string              `json:"billingOrderId,omitempty"`
	BillingStatus             model.BillingStatus `json:"billingStatus,omitempty"`
	ReservedMicrocredits      int64               `json:"reservedMicrocredits"`
	ChargedMicrocredits       int64               `json:"chargedMicrocredits"`
	RefundedMicrocredits      int64               `json:"refundedMicrocredits"`
	PaymentProviderID         string              `json:"paymentProviderId,omitempty"`
	PaymentProviderName       string              `json:"paymentProviderName,omitempty" gorm:"-"`
}

type WalletHistoryFilter struct {
	From  *time.Time
	To    *time.Time
	Model string
}

func (r *Repository) WalletHistory(userID string, entryType string, limit int, offset int) ([]WalletHistoryEntry, int64, error) {
	return r.FilteredWalletHistory(userID, entryType, limit, offset, WalletHistoryFilter{})
}

func (r *Repository) FilteredWalletHistory(userID string, entryType string, limit int, offset int, filter WalletHistoryFilter) ([]WalletHistoryEntry, int64, error) {
	ledger := r.db.Model(&model.CreditLedgerEntry{}).
		Select(`credit_ledger_entries.id, credit_ledger_entries.type, amount_microcredits, model, scene, note, credit_ledger_entries.created_at,
			'' AS billing_order_id, '' AS billing_status, 0 AS reserved_microcredits,
			0 AS charged_microcredits, 0 AS refunded_microcredits, COALESCE(payment_orders.provider_id, '') AS payment_provider_id,
            0 AS plan_amount_microcredits, CASE WHEN type = 'consume' THEN -amount_microcredits ELSE 0 END AS account_amount_microcredits, '' AS order_task_id, channel_id, '' AS channel_model_id`).
		Joins("LEFT JOIN payment_orders ON payment_orders.id = credit_ledger_entries.payment_order_id AND payment_orders.user_id = credit_ledger_entries.user_id").
		Where("credit_ledger_entries.account_id = ? AND billing_order_id = ? AND type <> ?", model.PersonalCreditAccountID(userID), "", model.CreditLedgerReserve)
	orders := r.db.Model(&model.BillingOrder{}).
		Select(`id, 'billing' AS type, 0 AS amount_microcredits, model, scene,
			CASE WHEN status = 'settled' THEN COALESCE((
				SELECT note FROM credit_ledger_entries
				WHERE billing_order_id = billing_orders.id AND user_id = billing_orders.user_id AND type = 'consume'
				ORDER BY created_at DESC, id DESC LIMIT 1
			), '') ELSE error END AS note,
			created_at, id AS billing_order_id, status AS billing_status,
			reserved_amount_microcredits AS reserved_microcredits,
			actual_amount_microcredits AS charged_microcredits,
			refunded_amount_microcredits AS refunded_microcredits, '' AS payment_provider_id,
			plan_consumed_microcredits AS plan_amount_microcredits,
			actual_amount_microcredits - plan_consumed_microcredits AS account_amount_microcredits, task_id AS order_task_id, channel_id, channel_model_id`).
		Where("billing_account_id = ?", model.PersonalCreditAccountID(userID))
	switch entryType {
	case "income":
		ledger = ledger.Where("(type IN ? OR (type = ? AND amount_microcredits > 0))", []model.CreditLedgerType{
			model.CreditLedgerRedeem, model.CreditLedgerPaymentTopup, model.CreditLedgerMembershipBonus, model.CreditLedgerAdminGrant,
			model.CreditLedgerAdminAdjust, model.CreditLedgerSignupBonus, model.CreditLedgerCheckinBonus, model.CreditLedgerReferral,
			model.CreditLedgerPlanCompensation, model.CreditLedgerInviteTransfer,
		}, model.CreditLedgerTeamTransfer)
		orders = orders.Where("1 = 0")
	case "expenses":
		ledger = ledger.Where("(type IN ? OR (type = ? AND amount_microcredits < 0))", []model.CreditLedgerType{model.CreditLedgerConsume, model.CreditLedgerRefund, model.CreditLedgerCheckinExpire}, model.CreditLedgerTeamTransfer)
	case "consume":
		ledger = ledger.Where("type = ?", model.CreditLedgerConsume)
		orders = orders.Where("status = ?", model.BillingStatusSettled)
	case "refund":
		ledger = ledger.Where("type = ?", model.CreditLedgerRefund)
		orders = orders.Where("status = ?", model.BillingStatusRefunded)
	}
	// Paginate the order projection, not raw ledger rows: a release must never land on another page.
	query := r.db.Table("(? UNION ALL ?) AS wallet_history", ledger, orders)
	createdAt := "created_at"
	bound := func(t time.Time) any {
		// PostgreSQL stores whole microseconds. Both >= and < need the next
		// representable instant when the requested boundary falls between two.
		return t.UTC().Add(time.Microsecond - time.Nanosecond).Truncate(time.Microsecond)
	}
	if (filter.From != nil || filter.To != nil) && r.db.Dialector.Name() == "sqlite" {
		// SQLite stores timestamps as text with the writer's offset. Normalize the
		// whole second separately because datetime() rounds fractional seconds.
		createdAt = `(datetime(substr(created_at, 1, 19) || CASE WHEN substr(created_at, -6, 1) IN ('+', '-')
			THEN substr(created_at, -6) ELSE '' END) || substr(printf('%.9f', CAST('0' || substr(created_at, 20) AS REAL)), 2))`
		bound = func(t time.Time) any { return t.UTC().Format("2006-01-02 15:04:05.000000000") }
	}
	if filter.From != nil {
		query = query.Where(createdAt+" >= ?", bound(*filter.From))
	}
	if filter.To != nil {
		query = query.Where(createdAt+" < ?", bound(*filter.To))
	}
	if filter.Model != "" {
		query = query.Where("model = ?", filter.Model)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]WalletHistoryEntry, 0)
	page := query.Select("wallet_history.*, " + createdAt + " AS sort_time").Order(createdAt + " DESC, id DESC").Limit(limit).Offset(offset)
	// Resolve names after pagination. A legacy key can identify a model only when
	// it has a single owner within the recorded channel, including retired rows.
	err := r.db.Table("(?) AS h", page).
		Select(`h.*, COALESCE(NULLIF(h.order_task_id, ''), t.id, '') AS task_id,
			COALESCE(NULLIF(TRIM(lm.name), ''), NULLIF(TRIM(cm.display_name), ''),
			CASE WHEN COALESCE(h.channel_model_id, '') = '' AND h.channel_id <> '' AND h.model <> '' THEN
				(SELECT MIN(TRIM(display_name)) FROM channel_models WHERE channel_id = h.channel_id AND model_key = h.model HAVING COUNT(*) = 1)
			END, '') AS model_display_name`).
		Joins(`LEFT JOIN tasks t ON h.type = 'billing' AND t.user_id = ? AND t.id = COALESCE(NULLIF(h.order_task_id, ''),
			(SELECT MIN(id) FROM tasks WHERE billing_order_id = h.billing_order_id AND user_id = ? HAVING COUNT(*) = 1))`, userID, userID).
		Joins("LEFT JOIN logical_models lm ON lm.id = t.logical_model_id").
		Joins("LEFT JOIN channel_models cm ON cm.id = COALESCE(NULLIF(h.channel_model_id, ''), t.channel_model_id)").
		Order("h.sort_time DESC, h.id DESC").Find(&items).Error
	return items, total, err
}
