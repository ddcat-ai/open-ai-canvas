package database

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// MigrateSchema runs both the balance conversion and its version marker in one transaction.
func migrateUniversalCredits(tx *gorm.DB) error {
	if err := mergeLegacyWalletBalances(tx); err != nil {
		return err
	}
	for table, obsolete := range map[string][]string{
		"redeem_batches": {"allowed_capability"},
		// Order totals already include every allocation and any plan hold.
		"billing_orders": {"image_reserved_microcredits", "video_reserved_microcredits", "image_actual_microcredits", "video_actual_microcredits"},
	} {
		columns, err := legacyTableColumns(tx, table)
		if err != nil {
			return err
		}
		for _, column := range obsolete {
			if columns[column] {
				if err := tx.Exec("ALTER TABLE " + table + " DROP COLUMN " + column).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Read the physical column names. GORM's SQLite HasColumn matches patterns in
// CREATE TABLE text, which can mistake similarly named columns for one another.
func legacyTableColumns(tx *gorm.DB, table string) (map[string]bool, error) {
	var names []string
	var err error
	if tx.Dialector.Name() == "postgres" {
		err = tx.Raw("SELECT attname FROM pg_attribute WHERE attrelid = to_regclass(?) AND attnum > 0 AND NOT attisdropped", table).Scan(&names).Error
	} else {
		err = tx.Raw("SELECT name FROM pragma_table_info(?)", table).Scan(&names).Error
	}
	if err != nil {
		return nil, err
	}
	cols := make(map[string]bool, len(names))
	for _, name := range names {
		cols[name] = true
	}
	return cols, nil
}

func mergeLegacyWalletBalances(tx *gorm.DB) error {
	const table = "credit_accounts"
	columns, err := legacyTableColumns(tx, table)
	if err != nil || len(columns) == 0 {
		return err
	}
	if tx.Dialector.Name() == "postgres" {
		if err := tx.Exec("LOCK TABLE credit_accounts IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return err
		}
	}
	for _, balance := range []string{"available_microcredits", "reserved_microcredits"} {
		parts := []string{"COALESCE(" + balance + ", 0)"}
		var legacy []string
		for _, prefix := range []string{"image_", "video_"} {
			column := prefix + balance
			if columns[column] {
				parts = append(parts, "COALESCE("+column+", 0)")
				legacy = append(legacy, column)
			}
		}
		if len(legacy) == 0 {
			continue
		}
		if !columns[balance] {
			if err := tx.Exec("ALTER TABLE credit_accounts ADD COLUMN " + balance + " bigint DEFAULT 0").Error; err != nil {
				return err
			}
		}
		sum := strings.Join(parts, " + ")
		if tx.Dialector.Name() == "sqlite" {
			// SQLite silently promotes an overflowing sum to REAL. Reject the complete
			// migration instead of storing a rounded value in a monetary column.
			var bad int64
			if err := tx.Raw("SELECT COUNT(*) FROM credit_accounts WHERE typeof(" + sum + ") <> 'integer'").Scan(&bad).Error; err != nil {
				return err
			}
			if bad != 0 {
				return fmt.Errorf("cannot merge %s for %d accounts without losing precision", balance, bad)
			}
		}
		if err := tx.Exec("UPDATE credit_accounts SET " + balance + " = " + sum).Error; err != nil {
			return err
		}
		for _, column := range legacy {
			if err := tx.Exec("ALTER TABLE credit_accounts DROP COLUMN " + column).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
