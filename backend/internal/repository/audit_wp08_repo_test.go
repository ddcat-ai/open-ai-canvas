package repository

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func auditWP08Repo(t *testing.T, models ...any) *Repository {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestAuditWP08ScheduledAgentMemorySettingsNullFirst(t *testing.T) {
	r := auditWP08Repo(t, &model.AgentMemorySetting{})
	now := time.Now().UTC()
	rows := []model.AgentMemorySetting{
		{UserID: "u-compacted-1", CompactInterval: model.AgentMemoryCompactIntervalDaily, LastCompactAt: &now},
		{UserID: "u-compacted-2", CompactInterval: model.AgentMemoryCompactIntervalDaily, LastCompactAt: &now},
		{UserID: "u-never-compacted", CompactInterval: model.AgentMemoryCompactIntervalDaily, LastCompactAt: nil},
	}
	for i := range rows {
		if err := r.db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.ScheduledAgentMemorySettings(1)
	if err != nil || len(got) != 1 {
		t.Fatalf("query failed: %+v err=%v", got, err)
	}
	if got[0].UserID != "u-never-compacted" {
		t.Fatalf("NULL last_compact_at row must sort first, got %s", got[0].UserID)
	}
}

func TestAuditWP08SameJSONDocumentDistinguishesNumberAndString(t *testing.T) {
	if sameJSONDocument(`{"v":1}`, `{"v":"1"}`) {
		t.Fatal("numeric 1 and string \"1\" must not compare equal")
	}
	if !sameJSONDocument(`{"v":1}`, `{"v":1.0}`) {
		t.Fatal("1 and 1.0 should remain numerically equivalent")
	}
	if !sameJSONDocument(`{"v":4140.7990379296753}`, `{"v":4140.799037929675}`) {
		t.Fatal("equivalent float64 spellings should remain equal")
	}
}

func TestAuditWP08TasksForUserIDsBatch(t *testing.T) {
	r := auditWP08Repo(t, &model.Task{})
	for _, task := range []model.Task{
		{ID: "t1", UserID: "user"},
		{ID: "t2", UserID: "user"},
		{ID: "t3", UserID: "other"},
	} {
		if err := r.db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.TasksForUserIDs("user", []string{"t1", "t2", "t3", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["t1"] == nil || got["t2"] == nil {
		t.Fatalf("expected only caller's t1 and t2, got %+v", got)
	}
}

func TestAuditWP08UserAgentLessonsPageKeysetAndByteLengthSQL(t *testing.T) {
	r := auditWP08Repo(t, &model.AgentLesson{})
	for i := 0; i < 530; i++ {
		lesson := model.AgentLesson{ID: fmt.Sprintf("lesson-%04d", i), AuthorUserID: "user", Status: model.AgentLessonStatusApproved, Topic: "t"}
		if err := r.db.Create(&lesson).Error; err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	afterID := ""
	for {
		page, err := r.UserAgentLessonsPage("user", afterID, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page {
			if seen[item.ID] {
				t.Fatalf("duplicate row in keyset pages: %s", item.ID)
			}
			seen[item.ID] = true
		}
		if len(page) < 500 {
			break
		}
		afterID = page[len(page)-1].ID
	}
	if len(seen) != 530 {
		t.Fatalf("expected all 530 lessons across pages, got %d", len(seen))
	}
	if got := byteLengthSQL("postgres", "col"); got != "octet_length(COALESCE(col, ''))" {
		t.Fatalf("unexpected postgres byteLengthSQL: %s", got)
	}
	if got := byteLengthSQL("sqlite", "col"); got != "length(CAST(COALESCE(col, '') AS BLOB))" {
		t.Fatalf("unexpected sqlite byteLengthSQL: %s", got)
	}
}

func TestAuditWP08CloudAgentRootsAfterCursorPagesPastStuckHead(t *testing.T) {
	r := auditWP08Repo(t, &model.Task{}, &model.CloudAgentExecution{})
	for i := 0; i < 125; i++ {
		task := model.Task{ID: fmt.Sprintf("root-%04d", i), UserID: "user", Operation: "cloud_agent", Status: model.TaskStatusQueued}
		if err := r.db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		if err := r.db.Model(&model.Task{}).Where("id = ?", task.ID).Update("agent_execution_ready", false).Error; err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		roots, err := r.CloudAgentRootsAfter(cursor)
		if err != nil {
			t.Fatal(err)
		}
		if len(roots) == 0 {
			break
		}
		pages++
		for _, root := range roots {
			if seen[root.ID] {
				t.Fatalf("duplicate root in cursor walk: %s", root.ID)
			}
			seen[root.ID] = true
		}
		cursor = roots[len(roots)-1].ID
	}
	if len(seen) != 125 || pages < 3 {
		t.Fatalf("cursor must traverse all 125 stuck roots without blocking on first 50: seen=%d pages=%d", len(seen), pages)
	}
}
