package database

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/backup"
	"yingce/backend/internal/model"

	"filippo.io/age"
	"gorm.io/gorm/schema"
)

func TestEncryptedSQLiteBackupPreservesConcurrentSnapshot(t *testing.T) {
	directory := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(directory, "source.sqlite")+"?_journal_mode=WAL&_busy_timeout=1000")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE backup_probe (id INTEGER PRIMARY KEY, generation INTEGER NOT NULL, payload BLOB)"); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "requires cgo") {
			t.Skip("SQLite online backup requires the production CGO build")
		}
		t.Fatal(err)
	}
	if _, err := db.Exec("WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n<512) INSERT INTO backup_probe SELECT n,0,zeroblob(4096) FROM ids"); err != nil {
		t.Fatal(err)
	}
	settingsKey := bytes.Repeat([]byte{0x42}, 32)
	if err := os.WriteFile(filepath.Join(directory, ".settings-key"), settingsKey, 0o600); err != nil {
		t.Fatal(err)
	}
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".database-backup-key"), []byte(identity.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	writes := make(chan error, 1)
	go func() {
		for generation := 1; generation <= 5; generation++ {
			if _, err := db.ExecContext(ctx, "UPDATE backup_probe SET generation = ?", generation); err != nil {
				writes <- err
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		writes <- nil
	}()
	options := backup.Options{ID: "concurrent", Directory: filepath.Join(directory, "database-backups"), Recipient: identity.Recipient().String(), MaxBytesPerSecond: 8 << 20, Timeout: 10 * time.Second}
	artifact, err := backup.Create(ctx, backup.Source{Driver: "sqlite", DB: db, DataDir: directory}, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-writes; err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(encrypted)
	if artifact.SHA256 != hex.EncodeToString(hash[:]) || artifact.Size != int64(len(encrypted)) || bytes.Contains(encrypted, settingsKey) {
		t.Fatal("artifact integrity or encryption mismatch")
	}
	plaintext, err := age.Decrypt(bytes.NewReader(encrypted), identity)
	if err != nil {
		t.Fatal(err)
	}
	archiveBytes, err := io.ReadAll(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 3 {
		t.Fatalf("unexpected archive entries: %d", len(archive.File))
	}
	restoredPath := filepath.Join(directory, "restored.sqlite")
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		switch entry.Name {
		case "metadata.json":
		case ".settings-key":
			if !bytes.Equal(body, settingsKey) {
				t.Fatal("settings encryption key not preserved")
			}
		case "database.sqlite":
			if err := os.WriteFile(restoredPath, body, 0o600); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("unexpected private file in backup: %s", entry.Name)
		}
	}
	restored, err := sql.Open("sqlite3", restoredPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var integrity string
	if err := restored.QueryRow("PRAGMA quick_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored integrity=%q err=%v", integrity, err)
	}
	var count, first, last int
	if err := restored.QueryRow("SELECT count(*), min(generation), max(generation) FROM backup_probe").Scan(&count, &first, &last); err != nil || count != 512 || first != last {
		t.Fatalf("snapshot is not transactionally consistent: count=%d generation=%d..%d err=%v", count, first, last, err)
	}
	if _, err := backup.Create(ctx, backup.Source{Driver: "sqlite", DB: db, DataDir: directory}, options); err == nil {
		t.Fatal("duplicate backup overwrote an existing artifact")
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	options.ID = "cancelled"
	if _, err := backup.Create(cancelled, backup.Source{Driver: "sqlite", DB: db, DataDir: directory}, options); err == nil {
		t.Fatal("cancelled backup succeeded")
	}
	entries, err := os.ReadDir(options.Directory)
	if err != nil || len(entries) != 1 || entries[0].Name() != artifact.Filename {
		t.Fatalf("temporary or cancelled output remains: %v err=%v", entries, err)
	}
}

func TestEmailBatchMigrationPreservesQueuedRecipients(t *testing.T) {
	registered := map[string]bool{"email_batches": false, "email_batch_recipients": false}
	for _, value := range Models() {
		parsed, err := schema.Parse(value, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		if _, needed := registered[parsed.Table]; needed {
			registered[parsed.Table] = true
		}
	}
	for table, found := range registered {
		if !found {
			t.Fatalf("Models does not include %s", table)
		}
	}
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := RequireSchemaVersion(db); err != nil {
		t.Fatal(err)
	}
	batch := model.EmailBatch{ID: "batch", ActorID: "admin", IdempotencyKey: "request", RequestHash: "hash", Mode: "emails", Subject: "Notice", Content: "Body"}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.EmailBatchRecipient{ID: "recipient", BatchID: batch.ID, Email: "reader@example.com", Status: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := RequireSchemaVersion(db); err != nil {
		t.Fatal(err)
	}
	var stored model.EmailBatchRecipient
	if err := db.First(&stored, "id = ?", "recipient").Error; err != nil || stored.Status != "pending" {
		t.Fatalf("queued recipient changed after repeated migration: %+v %v", stored, err)
	}
	if !db.Migrator().HasIndex(&model.EmailBatch{}, "idx_email_batch_actor_key") || !db.Migrator().HasIndex(&model.EmailBatchRecipient{}, "idx_email_batch_recipient") {
		t.Fatal("email idempotency indexes are missing")
	}
}

func TestAssetIDColumnsUseSharedLimit(t *testing.T) {
	tests := []struct {
		value any
		field string
	}{
		{value: &model.Asset{}, field: "ID"},
		{value: &model.ProjectAssetLink{}, field: "AssetID"},
		{value: &model.ProjectAssetCandidate{}, field: "ResolvedAssetID"},
		{value: &model.AssetVersion{}, field: "AssetID"},
	}

	for _, test := range tests {
		parsed, err := schema.Parse(test.value, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatalf("parse schema: %v", err)
		}
		field := parsed.LookUpField(test.field)
		if field == nil {
			t.Fatalf("field %s not found in %s", test.field, parsed.Table)
		}
		if field.Size != model.AssetIDMaxLength {
			t.Fatalf("%s.%s size = %d, want %d", parsed.Table, field.DBName, field.Size, model.AssetIDMaxLength)
		}
	}
}

func TestPostgresAssetIDMigrationsCoverEveryAssetIDColumn(t *testing.T) {
	want := map[string]bool{
		"assets.id":                                  false,
		"project_asset_links.asset_id":               false,
		"project_asset_candidates.resolved_asset_id": false,
		"asset_versions.asset_id":                    false,
	}
	for _, migration := range assetIDColumnMigrations {
		key := migration.table + "." + migration.column
		if _, exists := want[key]; !exists {
			t.Fatalf("unexpected asset ID migration %s", key)
		}
		if !strings.Contains(migration.statement, fmt.Sprintf("varchar(%d)", model.AssetIDMaxLength)) {
			t.Fatalf("asset ID migration %s does not use limit %d", key, model.AssetIDMaxLength)
		}
		want[key] = true
	}
	for key, covered := range want {
		if !covered {
			t.Fatalf("missing asset ID migration %s", key)
		}
	}
}

func TestModelsIncludeCloudAgentCanvasMutation(t *testing.T) {
	for _, item := range Models() {
		if _, ok := item.(*model.CloudAgentCanvasMutation); ok {
			return
		}
	}
	t.Fatal("Models must include CloudAgentCanvasMutation")
}
