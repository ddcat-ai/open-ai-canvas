package repository

import (
	"errors"
	"fmt"
	"math"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var (
	errSupplementInsufficient = errors.New("insufficient wallet supplement")
	errReservedInconsistent   = errors.New("reserved credit balance is inconsistent")
)

// Keep both balance updates and their integer bounds in the same SQL statement.
func updateWallet(tx *gorm.DB, order model.BillingOrder, availableDelta, reservedDelta int64, allowOverdraft bool) (model.CreditAccount, error) {
	var account model.CreditAccount
	query := billingAccountQuery(tx, order)
	if availableDelta > 0 {
		query = query.Where("available_microcredits <= ?", int64(math.MaxInt64)-availableDelta)
	} else if availableDelta < 0 {
		minimum := int64(0)
		if allowOverdraft {
			minimum = math.MinInt64
		}
		query = query.Where("available_microcredits >= ?", minimum-availableDelta)
	}
	query = query.Where("reserved_microcredits BETWEEN ? AND ?", -min(reservedDelta, 0), int64(math.MaxInt64)-max(reservedDelta, 0))
	updated := query.Updates(map[string]any{
		"available_microcredits": gorm.Expr("available_microcredits + ?", availableDelta),
		"reserved_microcredits":  gorm.Expr("reserved_microcredits + ?", reservedDelta),
		"version":                gorm.Expr("version + 1"), "updated_at": time.Now(),
	})
	if updated.Error != nil {
		return account, updated.Error
	}
	if updated.RowsAffected != 1 {
		return account, ErrBillingStateConflict
	}
	err := billingAccountQuery(tx, order).First(&account).Error
	return account, err
}

func moveWalletReservation(tx *gorm.DB, order model.BillingOrder, delta int64) (model.CreditAccount, error) {
	account, err := updateWallet(tx, order, -delta, delta, false)
	if errors.Is(err, ErrBillingStateConflict) {
		if delta > 0 {
			return account, ErrInsufficientCredits
		}
		return account, errReservedInconsistent
	}
	return account, err
}

type walletSettlement struct {
	Account                                   model.CreditAccount
	OrderReserved, Actual, Refund, Supplement int64
}

func settleWallet(tx *gorm.DB, order model.BillingOrder, reserved, actual int64, allowOverdraft bool, insufficientMessage string) (walletSettlement, error) {
	result := walletSettlement{OrderReserved: reserved, Actual: actual, Refund: max(reserved-actual, 0), Supplement: max(actual-reserved, 0)}
	if !allowOverdraft && result.Supplement > 0 {
		var account model.CreditAccount
		if err := billingAccountQuery(tx, order).Clauses(clause.Locking{Strength: "UPDATE"}).First(&account).Error; err != nil {
			return result, err
		}
		if account.AvailableMicrocredits < result.Supplement {
			return result, fmt.Errorf("%w: %s", errSupplementInsufficient, insufficientMessage)
		}
	}
	var err error
	result.Account, err = updateWallet(tx, order, reserved-actual, -reserved, allowOverdraft)
	if errors.Is(err, ErrBillingStateConflict) {
		return result, errReservedInconsistent
	}
	return result, err
}
