package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestM053SaveWorkbenchToolWithPresetsRejectsStaleVersion(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	now := time.Now().UTC()
	tool := model.WorkbenchTool{ID: "m053-tool", Kind: model.WorkbenchKindImage, Name: "初始", Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}
	first := tool
	first.Name, first.Version, first.UpdatedAt = "第一次", 2, now
	if err := repo.SaveWorkbenchToolWithPresets(&first, nil, false); err != nil {
		t.Fatalf("first update err = %v", err)
	}
	stale := tool
	stale.Name, stale.Version, stale.UpdatedAt = "陈旧的覆盖", 2, now.Add(time.Second)
	err := repo.SaveWorkbenchToolWithPresets(&stale, nil, false)
	if !errors.Is(err, ErrWorkbenchToolVersionConflict) {
		t.Fatalf("stale update err = %v, want ErrWorkbenchToolVersionConflict", err)
	}
	var stored model.WorkbenchTool
	if err := db.First(&stored, "id = ?", tool.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Name != "第一次" || stored.Version != 2 {
		t.Fatalf("stored name=%q version=%d, want 第一次 / 2", stored.Name, stored.Version)
	}
}

func TestM053SaveWorkbenchToolWithPresetsSerializesConcurrentUpdates(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	now := time.Now().UTC()
	tool := model.WorkbenchTool{ID: "m053-race-tool", Kind: model.WorkbenchKindImage, Name: "初始", Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for index := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			item := tool
			item.Name = []string{"并发甲", "并发乙"}[index]
			item.Version, item.UpdatedAt = 2, now
			<-start
			errs[index] = repo.SaveWorkbenchToolWithPresets(&item, nil, false)
		}(index)
	}
	close(start)
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("succeeded=%d errors=%v, want exactly one success", succeeded, errs)
	}
	var stored model.WorkbenchTool
	if err := db.First(&stored, "id = ?", tool.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Version != 2 {
		t.Fatalf("stored version=%d, want 2", stored.Version)
	}
}
