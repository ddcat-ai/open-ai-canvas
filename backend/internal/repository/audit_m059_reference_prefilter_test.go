package repository

import (
	"fmt"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
)

func auditM059TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "m059.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close reference test database: %v", err)
		}
	})
	if err := db.AutoMigrate(&model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func auditM059Log(id, userID, content string) model.ApiCallLog {
	return model.ApiCallLog{
		ID:                    id,
		UserID:                userID,
		Capability:            "video",
		RequestKind:           "create",
		GenerationContentJSON: content,
	}
}

func TestAuditM059ResourceReferencesPrefiltersLargeLogTable(t *testing.T) {
	db := auditM059TestDB(t)
	repo := New(db)
	const total = 10000
	logs := make([]model.ApiCallLog, 0, total)
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("log-%05d", i)
		content := `{"version":1,"references":[{"resourceId":"unrelated"}]}`
		if i == 10 {
			content = `{"version":1,"references":[{"resourceId":"res-target-1"},{"resourceId":"unrelated"}]}`
		}
		if i == 5555 {
			content = `{"version":1,"references":[{"resourceId":"res-target-2"},{"resourceId":"res-target-1"}]}`
		}
		logs = append(logs, auditM059Log(id, fmt.Sprintf("user-%d", i%7), content))
	}
	if err := db.CreateInBatches(&logs, 500).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.APICallLogResourceReferences("", []string{"res-target-1", "res-target-2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 3 {
		t.Fatalf("expected 3 references, got %d: %+v", len(refs), refs)
	}
	got := map[string]bool{}
	for _, ref := range refs {
		got[ref.ID+"|"+ref.ResourceID] = true
		if ref.Kind != APICallLogResourceReferenceKind {
			t.Fatalf("unexpected kind %q", ref.Kind)
		}
	}
	for _, key := range []string{"log-00010|res-target-1", "log-05555|res-target-2", "log-05555|res-target-1"} {
		if !got[key] {
			t.Fatalf("missing reference %s in %+v", key, refs)
		}
	}
}

func TestAuditM059ResourceReferencesEscapesLikeMetacharacters(t *testing.T) {
	db := auditM059TestDB(t)
	repo := New(db)
	logs := []model.ApiCallLog{
		auditM059Log("log-match", "user-1", `{"version":1,"references":[{"resourceId":"res%_1"}]}`),
		auditM059Log("log-wildcard", "user-1", `{"version":1,"references":[{"resourceId":"resXX1"}]}`),
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.APICallLogResourceReferences("", []string{"res%_1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "log-match" || refs[0].ResourceID != "res%_1" {
		t.Fatalf("unexpected references: %+v", refs)
	}
}

func TestAuditM059ResourceReferencesScopesByUser(t *testing.T) {
	db := auditM059TestDB(t)
	repo := New(db)
	logs := []model.ApiCallLog{
		auditM059Log("log-a", "user-a", `{"version":1,"references":[{"resourceId":"res-1"}]}`),
		auditM059Log("log-b", "user-b", `{"version":1,"references":[{"resourceId":"res-1"}]}`),
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.APICallLogResourceReferences("user-a", []string{"res-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "log-a" {
		t.Fatalf("unexpected references: %+v", refs)
	}
}
