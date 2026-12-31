package database

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func prefixedIDTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "ids.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.ModelChannel{}, &model.IDSequence{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAllocatePrefixedIDReservesDeletedAndExistingIDs(t *testing.T) {
	db := prefixedIDTestDB(t)
	for _, id := range []string{"CHANNEL_000012", "CHANNEL_000030", "CHANNEL_bad", "OTHER_999999", "CHANNEL_999999999999999999999999"} {
		if err := db.Create(&model.ModelChannel{ID: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Delete(&model.ModelChannel{}, "id = ?", "CHANNEL_000030").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.IDSequence{Name: "id:CHANNEL", Value: 2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := ReconcilePrefixedIDSequences(db); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CHANNEL_000031", "CHANNEL_000032"} {
		got, err := AllocatePrefixedID(db, " channel ")
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
}

func TestReconcilePrefixedIDSequencesNeverRegresses(t *testing.T) {
	db := prefixedIDTestDB(t)
	if err := db.Create(&model.ModelChannel{ID: "CHANNEL_000030"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{30, 30, 100, 100} {
		if want == 100 {
			if err := db.Model(&model.IDSequence{}).Where("name = ?", "id:CHANNEL").Update("value", want).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := ReconcilePrefixedIDSequences(db); err != nil {
			t.Fatal(err)
		}
		var sequence model.IDSequence
		if err := db.First(&sequence, "name = ?", "id:CHANNEL").Error; err != nil {
			t.Fatal(err)
		}
		if sequence.Value != want {
			t.Fatalf("got %d; want %d", sequence.Value, want)
		}
	}
}

func TestAllocatePrefixedIDRejectsOverflowWithoutMutation(t *testing.T) {
	db := prefixedIDTestDB(t)
	if err := db.Create(&model.IDSequence{Name: "id:CHANNEL", Value: math.MaxInt64}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := AllocatePrefixedID(db, "CHANNEL")
	if err == nil || got != "" {
		t.Fatalf("expected no ID and overflow error, got %q, %v", got, err)
	}
	var sequence model.IDSequence
	if err := db.First(&sequence, "name = ?", "id:CHANNEL").Error; err != nil {
		t.Fatal(err)
	}
	if sequence.Value != math.MaxInt64 {
		t.Fatalf("overflow mutated sequence: %d", sequence.Value)
	}
}

func TestAllocatePrefixedIDDoesNotScanBusinessTable(t *testing.T) {
	db := prefixedIDTestDB(t)
	if err := db.Create(&model.IDSequence{Name: "id:CHANNEL", Value: 100}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ModelChannel{ID: "CHANNEL_000100"}).Error; err != nil {
		t.Fatal(err)
	}
	scans := 0
	if err := db.Callback().Query().After("gorm:query").Register("audit_wp05_business_id_scan", func(tx *gorm.DB) {
		sql := strings.ToLower(strings.TrimSpace(tx.Statement.SQL.String()))
		if strings.HasPrefix(sql, "select `id` from") || strings.HasPrefix(sql, "select id from") {
			scans++
		}
	}); err != nil {
		t.Fatal(err)
	}
	// 先直接调用一次 MAX 查询，确认回调确实能观察到整表 ID 扫描。
	definition, ok := prefixedIDDefinitionFor("CHANNEL")
	if !ok {
		t.Fatal("CHANNEL prefix is not registered")
	}
	if _, err := maxPrefixedBusinessID(db, definition); err != nil {
		t.Fatal(err)
	}
	if scans == 0 {
		t.Fatal("test callback did not observe the business ID scan")
	}
	scans = 0
	for index := 0; index < 100; index++ {
		if _, err := AllocatePrefixedID(db, "CHANNEL"); err != nil {
			t.Fatal(err)
		}
	}
	if scans != 0 {
		t.Fatalf("allocation scanned the business table %d times", scans)
	}
}

func TestAllocatePrefixedIDCatchesUpAfterCollision(t *testing.T) {
	db := prefixedIDTestDB(t)
	if err := db.Create(&model.IDSequence{Name: "id:CHANNEL", Value: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"CHANNEL_000002", "CHANNEL_000004"} {
		if err := db.Create(&model.ModelChannel{ID: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := AllocatePrefixedID(db, "CHANNEL")
	if err != nil || got != "CHANNEL_000005" {
		t.Fatalf("got %q, %v; want CHANNEL_000005 after collision catch-up", got, err)
	}
}
