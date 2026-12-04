package database

import (
	"gorm.io/gorm"
	"testing"
)

func TestUniversalCreditMigration(t *testing.T) {
	withMigrationDatabases(t, func(t *testing.T, db *gorm.DB) {
		for _, statement := range []string{
			`CREATE TABLE credit_accounts (id text primary key, available_microcredits bigint, reserved_microcredits bigint, image_available_microcredits bigint, video_available_microcredits bigint, video_reserved_microcredits bigint)`,
			`INSERT INTO credit_accounts VALUES ('personal:p', -5, 10, 20, 15, 25), ('team:t', 100, 0, NULL, 7, 0), ('member:m', 0, 9223372036854775807, NULL, NULL, 1)`,
			`CREATE TABLE billing_orders (id text primary key, billing_account_id text, status text, reserved_amount_microcredits bigint, plan_reserved_microcredits bigint, video_reserved_microcredits bigint, actual_amount_microcredits bigint, image_actual_microcredits bigint)`,
			`INSERT INTO billing_orders VALUES ('progress','personal:p','running',40,5,25,0,0), ('settled','team:t','settled',15,0,2,10,3)`,
			`CREATE TABLE redeem_batches (id text primary key, allowed_capability text)`,
			`INSERT INTO redeem_batches VALUES ('legacy','image')`,
		} {
			if err := db.Exec(statement).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Transaction(migrateUniversalCredits); err == nil {
			t.Fatal("expected overflow to abort migration")
		}
		var value int64
		if err := db.Raw(`SELECT available_microcredits FROM credit_accounts WHERE id='personal:p' AND image_available_microcredits=20`).Scan(&value).Error; err != nil || value != -5 {
			t.Fatalf("partial merge survived rollback: available=%d err=%v", value, err)
		}
		if err := db.Exec(`UPDATE credit_accounts SET reserved_microcredits=4 WHERE id='member:m'`).Error; err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := db.Transaction(migrateUniversalCredits); err != nil {
				t.Fatal(err)
			}
		}
		for _, w := range []struct {
			id                  string
			available, reserved int64
		}{{"personal:p", 30, 35}, {"team:t", 107, 0}, {"member:m", 0, 5}} {
			var count int64
			if err := db.Table("credit_accounts").Where("id=? AND available_microcredits=? AND reserved_microcredits=?", w.id, w.available, w.reserved).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("wallet %+v: count=%d err=%v", w, count, err)
			}
		}
		for _, c := range []struct{ table, column string }{{"credit_accounts", "image_available_microcredits"}, {"credit_accounts", "video_reserved_microcredits"}, {"billing_orders", "video_reserved_microcredits"}, {"billing_orders", "image_actual_microcredits"}, {"redeem_batches", "allowed_capability"}} {
			if db.Migrator().HasColumn(c.table, c.column) {
				t.Fatalf("retained %s.%s", c.table, c.column)
			}
		}
		var count int64
		if err := db.Raw(`SELECT COUNT(*) FROM billing_orders WHERE (id='progress' AND billing_account_id='personal:p' AND status='running' AND reserved_amount_microcredits-plan_reserved_microcredits=35) OR (id='settled' AND actual_amount_microcredits=10)`).Scan(&count).Error; err != nil || count != 2 {
			t.Fatalf("order snapshots changed: count=%d err=%v", count, err)
		}
	})
}
