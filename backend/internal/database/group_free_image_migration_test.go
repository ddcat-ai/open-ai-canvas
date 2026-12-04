package database

import (
	"testing"

	"gorm.io/gorm"
)

func TestGroupFreeImageMigration(t *testing.T) {
	withMigrationDatabases(t, func(t *testing.T, db *gorm.DB) {
		for _, statement := range []string{
			`CREATE TABLE user_groups(id text primary key, model_overrides_json text)`,
			`INSERT INTO user_groups VALUES ('legacy','[]')`,
			`CREATE TABLE billing_orders(id text primary key, amount_microcredits bigint)`,
			`INSERT INTO billing_orders VALUES ('paid',100),('free',0)`,
		} {
			if err := db.Exec(statement).Error; err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := db.Transaction(migrateGroupFreeImagePromotion); err != nil {
				t.Fatal(err)
			}
		}
		var groups, orders int64
		if err := db.Table("user_groups").Where("free_image_promotion_json = ? AND model_overrides_json = ?", "null", "[]").Count(&groups).Error; err != nil || groups != 1 {
			t.Fatalf("legacy group count=%d: %v", groups, err)
		}
		if err := db.Table("billing_orders").Where("group_free_image = ? AND ((id='paid' AND amount_microcredits=100) OR (id='free' AND amount_microcredits=0))", false).Count(&orders).Error; err != nil || orders != 2 {
			t.Fatalf("legacy order count=%d: %v", orders, err)
		}
	})
}
