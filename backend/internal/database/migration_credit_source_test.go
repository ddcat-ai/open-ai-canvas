package database

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestMigrateCreditSourceBucketsPreservesLegacyTotals(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) {
		db, err := Open(Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "v130.db")})
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		verifyCreditSourceBucketMigration(t, db)
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
		if dsn == "" {
			t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
		}
		base, err := Open(Config{Driver: "postgres", DSN: dsn})
		if err != nil {
			t.Fatal(err)
		}
		baseConn, err := base.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = baseConn.Close() })
		schema := fmt.Sprintf("credit_source_migration_%d", time.Now().UnixNano())
		if err := base.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := base.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
				t.Error(err)
			}
		})
		scopedDSN, err := postgresDSNWithSearchPath(dsn, schema)
		if err != nil {
			t.Fatal(err)
		}
		db, err := Open(Config{Driver: "postgres", DSN: scopedDSN})
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		verifyCreditSourceBucketMigration(t, db)
	})
}

func verifyCreditSourceBucketMigration(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, sql := range []string{
		`CREATE TABLE credit_accounts (id varchar(80) PRIMARY KEY, kind varchar(24), user_id varchar(36), team_id varchar(36), membership_id varchar(36), available_microcredits bigint, reserved_microcredits bigint, version bigint, created_at timestamp, updated_at timestamp)`,
		`INSERT INTO credit_accounts (id, kind, user_id, team_id, available_microcredits, reserved_microcredits, version) VALUES
			('personal:old', 'personal', 'old', '', 130, 50, 2),
			('team_pool:t1', 'team_pool', '', 't1', 70, 20, 1),
			('personal:zero', 'personal', 'zero', '', 0, 0, 1)`,
		`CREATE TABLE billing_orders (id varchar(36) PRIMARY KEY, user_id varchar(36), status varchar(24), amount_microcredits bigint, reserved_amount_microcredits bigint, image_reserved_microcredits bigint, video_reserved_microcredits bigint)`,
		`INSERT INTO billing_orders (id, user_id, status, amount_microcredits, reserved_amount_microcredits, image_reserved_microcredits, video_reserved_microcredits) VALUES
			('old-reserved', 'old', 'reserved', 150, 150, 100, 0),
			('old-running', 'old', 'running', 80, 0, 10, 20),
			('old-uncertain', 'old', 'uncertain', 40, 40, 60, 0),
			('old-settled', 'old', 'settled', 90, 90, 90, 0),
			('old-refunded', 'old', 'refunded', 70, 70, 0, 0)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}

	type accountRow struct {
		ID                          string
		AvailableMicrocredits       int64
		ReservedMicrocredits        int64
		GiftAvailableMicrocredits   int64
		TopupAvailableMicrocredits  int64
		LegacyAvailableMicrocredits int64
		GiftReservedMicrocredits    int64
		TopupReservedMicrocredits   int64
		LegacyReservedMicrocredits  int64
	}
	readAccounts := func() []accountRow {
		var rows []accountRow
		if err := db.Raw(`SELECT id, available_microcredits, reserved_microcredits,
			gift_available_microcredits, topup_available_microcredits, legacy_available_microcredits,
			gift_reserved_microcredits, topup_reserved_microcredits, legacy_reserved_microcredits
			FROM credit_accounts ORDER BY id`).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}
	var beforeTotal struct {
		Available int64
		Reserved  int64
	}
	if err := db.Raw(`SELECT COALESCE(SUM(available_microcredits), 0) AS available, COALESCE(SUM(reserved_microcredits), 0) AS reserved FROM credit_accounts`).Scan(&beforeTotal).Error; err != nil {
		t.Fatal(err)
	}
	beforeAvailable, beforeReserved := beforeTotal.Available, beforeTotal.Reserved

	type orderRow struct {
		ID                         string
		GiftReservedMicrocredits   int64
		TopupReservedMicrocredits  int64
		LegacyReservedMicrocredits int64
	}
	readOrders := func() []orderRow {
		var rows []orderRow
		if err := db.Raw(`SELECT id, gift_reserved_microcredits, topup_reserved_microcredits, legacy_reserved_microcredits
			FROM billing_orders ORDER BY id`).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}

	if err := db.Transaction(migrateCreditSourceBuckets); err != nil {
		t.Fatalf("migrateCreditSourceBuckets() error = %v", err)
	}
	afterAccounts := readAccounts()
	var afterAvailable, afterReserved int64
	wantLegacy := map[string]struct{ available, reserved int64 }{
		"personal:old":  {130, 50},
		"personal:zero": {0, 0},
		"team_pool:t1":  {70, 20},
	}
	for _, row := range afterAccounts {
		afterAvailable += row.AvailableMicrocredits
		afterReserved += row.ReservedMicrocredits
		want := wantLegacy[row.ID]
		if row.GiftAvailableMicrocredits != 0 || row.TopupAvailableMicrocredits != 0 || row.GiftReservedMicrocredits != 0 || row.TopupReservedMicrocredits != 0 {
			t.Fatalf("legacy account %s fabricated confirmed source bucket: %+v", row.ID, row)
		}
		if row.LegacyAvailableMicrocredits != want.available || row.LegacyReservedMicrocredits != want.reserved {
			t.Fatalf("legacy account %s = %+v, want legacy available=%d reserved=%d", row.ID, row, want.available, want.reserved)
		}
		if row.GiftAvailableMicrocredits+row.TopupAvailableMicrocredits+row.LegacyAvailableMicrocredits != row.AvailableMicrocredits {
			t.Fatalf("legacy account %s available buckets do not sum: %+v", row.ID, row)
		}
		if row.GiftReservedMicrocredits+row.TopupReservedMicrocredits+row.LegacyReservedMicrocredits != row.ReservedMicrocredits {
			t.Fatalf("legacy account %s reserved buckets do not sum: %+v", row.ID, row)
		}
	}
	if beforeAvailable != afterAvailable || beforeReserved != afterReserved {
		t.Fatalf("credit account totals changed across migration: before available=%d reserved=%d, after available=%d reserved=%d",
			beforeAvailable, beforeReserved, afterAvailable, afterReserved)
	}

	wantOrderLegacy := map[string]int64{
		"old-reserved":  50,
		"old-running":   50,
		"old-uncertain": 0,
		"old-settled":   0,
		"old-refunded":  0,
	}
	for _, row := range readOrders() {
		if row.GiftReservedMicrocredits != 0 || row.TopupReservedMicrocredits != 0 {
			t.Fatalf("order %s fabricated confirmed source reservation: %+v", row.ID, row)
		}
		if row.LegacyReservedMicrocredits != wantOrderLegacy[row.ID] {
			t.Fatalf("order %s legacy reserved = %d, want %d", row.ID, row.LegacyReservedMicrocredits, wantOrderLegacy[row.ID])
		}
	}

	// 再次执行迁移不能覆盖已经写入的分桶。
	if err := db.Exec(`UPDATE credit_accounts SET gift_available_microcredits = 20, legacy_available_microcredits = available_microcredits - 20 WHERE id = 'personal:old'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE billing_orders SET gift_reserved_microcredits = 30, legacy_reserved_microcredits = legacy_reserved_microcredits - 30 WHERE id = 'old-reserved'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(migrateCreditSourceBuckets); err != nil {
		t.Fatalf("rerun migrateCreditSourceBuckets() error = %v", err)
	}
	rerunAccounts := readAccounts()
	var rerunAvailable, rerunReserved int64
	for _, row := range rerunAccounts {
		rerunAvailable += row.AvailableMicrocredits
		rerunReserved += row.ReservedMicrocredits
		if row.ID == "personal:old" && (row.GiftAvailableMicrocredits != 20 || row.LegacyAvailableMicrocredits != 110) {
			t.Fatalf("rerun overwrote existing account buckets: %+v", row)
		}
	}
	if rerunAvailable != afterAvailable || rerunReserved != afterReserved {
		t.Fatalf("rerun changed totals: available=%d reserved=%d", rerunAvailable, rerunReserved)
	}
	for _, row := range readOrders() {
		if row.ID == "old-reserved" && (row.GiftReservedMicrocredits != 30 || row.LegacyReservedMicrocredits != 20) {
			t.Fatalf("rerun overwrote existing order buckets: %+v", row)
		}
	}
}
