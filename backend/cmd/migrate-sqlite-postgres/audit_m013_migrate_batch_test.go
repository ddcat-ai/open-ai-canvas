package main

import (
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// Paged verification must not accept a target that has one extra row after
// the last source page; otherwise a truncated final page could hide drift.
func TestMigrateTableBatchesVerificationDetectsExtraTargetRows(t *testing.T) {
	previousBatchSize := migrationBatchSize
	migrationBatchSize = 2
	t.Cleanup(func() { migrationBatchSize = previousBatchSize })

	source, target := migrationTestDatabases(t, "sqlite")
	for _, db := range []*gorm.DB{source, target} {
		if err := db.AutoMigrate(&model.IDSequence{}); err != nil {
			t.Fatal(err)
		}
	}
	sourceRows := []model.IDSequence{{Name: "id:1"}, {Name: "id:2"}, {Name: "id:3"}}
	if err := source.Create(&sourceRows).Error; err != nil {
		t.Fatal(err)
	}
	targetRows := append(append([]model.IDSequence{}, sourceRows...), model.IDSequence{Name: "id:9"})
	if err := target.Create(&targetRows).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := migrateTable[model.IDSequence]("id_sequences").run(source, target, false); err == nil {
		t.Fatal("paged verification accepted an extra target row")
	}
}
