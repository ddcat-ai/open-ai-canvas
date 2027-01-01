package database

import (
	"path/filepath"
	"testing"
	"yingce/backend/internal/model"
)

func TestPromotionMigrationPreservesHistoricalSpec(t *testing.T) {
	db, e := Open(Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "test.db")})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.BillingOrder{}); e != nil {
		t.Fatal(e)
	}
	for _, c := range []struct{ id, spec, want string }{{"retain", `{"duration":5}`, `{"duration":5}`}, {"fill", "{}", `{"duration":"8"}`}} {
		if e = db.Exec(`INSERT INTO billing_orders(id,user_id,idempotency_key,usage_spec_json,price_selector_json) VALUES(?,?,?,?,?)`, c.id, "u", c.id, c.spec, `{"duration":8}`).Error; e != nil {
			t.Fatal(e)
		}
		for range 2 {
			if e = migratePromotionSettlement(db); e != nil {
				t.Fatal(e)
			}
			var v string
			if e = db.Raw("SELECT usage_spec_json FROM billing_orders WHERE id=?", c.id).Scan(&v).Error; e != nil || v != c.want {
				t.Fatalf("%s got %s want %s: %v", c.id, v, c.want, e)
			}
		}
	}
}
