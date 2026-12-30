package main

import (
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func TestMigrateTableBatchesPaginates(t *testing.T) {
	source, target := migrationTestDatabases(t, "sqlite")
	for _, db := range []*gorm.DB{source, target} {
		if err := db.AutoMigrate(&model.IDSequence{}); err != nil {
			t.Fatal(err)
		}
	}
	const total = 2500
	rows := make([]model.IDSequence, 0, total)
	for index := 0; index < total; index++ {
		rows = append(rows, model.IDSequence{Name: fmt.Sprintf("id:%05d", index), Value: int64(index)})
	}
	if err := source.CreateInBatches(&rows, 500).Error; err != nil {
		t.Fatal(err)
	}

	previousBatchSize := migrationBatchSize
	migrationBatchSize = 500
	t.Cleanup(func() { migrationBatchSize = previousBatchSize })

	pageQueries := 0
	if err := source.Callback().Query().After("gorm:query").Register("audit_wp05_count_pages", func(tx *gorm.DB) {
		if strings.Contains(strings.ToLower(tx.Statement.SQL.String()), "limit 500") {
			pageQueries++
		}
	}); err != nil {
		t.Fatal(err)
	}

	count, err := migrateTable[model.IDSequence]("id_sequences").run(source, target, true)
	if err != nil || count != total {
		t.Fatalf("migration count = %d, err = %v; want %d", count, err, total)
	}
	var targetCount int64
	if err := target.Model(&model.IDSequence{}).Count(&targetCount).Error; err != nil {
		t.Fatal(err)
	}
	if targetCount != total {
		t.Fatalf("target row count = %d, want %d", targetCount, total)
	}
	if pageQueries < 10 {
		t.Fatalf("expected paged reads (limit 500), observed %d queries", pageQueries)
	}
}

func TestMigrateTableBatchesPaginatesCompositeKey(t *testing.T) {
	source, target := migrationTestDatabases(t, "sqlite")
	for _, db := range []*gorm.DB{source, target} {
		if err := db.AutoMigrate(&model.Resource{}, &model.CanvasSnapshotResource{}); err != nil {
			t.Fatal(err)
		}
	}
	rows := []model.CanvasSnapshotResource{
		{SnapshotID: "a", ResourceID: "r1"},
		{SnapshotID: "a", ResourceID: "r2"},
		{SnapshotID: "b", ResourceID: "r1"},
	}
	if err := source.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	previousBatchSize := migrationBatchSize
	migrationBatchSize = 1
	t.Cleanup(func() { migrationBatchSize = previousBatchSize })

	count, err := migrateTable[model.CanvasSnapshotResource]("canvas_snapshot_resources").run(source, target, true)
	if err != nil || count != len(rows) {
		t.Fatalf("composite key migration count = %d, err = %v; want %d", count, err, len(rows))
	}
}
