package database

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type mirrorSchemaFixture struct {
	Tables  []struct{ Name, SQL string }
	Indices []struct{ Name, Table, SQL string }
	Records []struct {
		Version   int64
		Name      string
		Checksum  string
		AppliedAt string `json:"applied_at"`
	}
}

func loadMirrorFixture(t *testing.T) mirrorSchemaFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/mirror-schema40.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture mirrorSchemaFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Records) != 40 || len(fixture.Tables) != 110 {
		t.Fatal("unexpected original schema-40 fixture")
	}
	return fixture
}

func mirrorFixtureDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	fixture := loadMirrorFixture(t)
	for _, item := range fixture.Tables {
		if err := db.Exec(item.SQL).Error; err != nil {
			t.Fatalf("create original table %s: %v", item.Name, err)
		}
	}
	for _, item := range fixture.Indices {
		if err := db.Exec(item.SQL).Error; err != nil {
			t.Fatalf("create original index %s: %v", item.Name, err)
		}
	}
	for _, item := range fixture.Records {
		if err := db.Table("schema_migrations").Create(map[string]any{
			"version": item.Version, "name": item.Name,
			"checksum": item.Checksum, "applied_at": item.AppliedAt,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedMirrorBusinessFixture(t, db)
	return db
}

func seedMirrorBusinessFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	now := time.Date(2026, 9, 30, 8, 9, 10, 0, time.UTC)
	insert := func(table string, fields map[string]any) {
		t.Helper()
		if db.Migrator().HasColumn(table, "created_at") {
			fields["created_at"] = now
		}
		if db.Migrator().HasColumn(table, "updated_at") {
			fields["updated_at"] = now
		}
		if err := db.Table(table).Create(fields).Error; err != nil {
			t.Fatalf("seed %s: %v", table, err)
		}
	}
	insert("users", map[string]any{"id": "owner", "username": "owner", "phone": "13800138000", "email": "owner@example.invalid", "invite_code": "TESTCODE", "display_name": "Owner", "display_name_changed_at": now, "password_hash": "fixture-only-hash"})
	insert("users", map[string]any{"id": "invitee", "username": "invitee", "phone": "", "email": "", "invite_code": "TESTCODE2", "display_name": "Invitee"})
	insert("user_identities", map[string]any{"id": "github-identity", "user_id": "owner", "provider": "github", "subject": "fixture-github-subject"})
	for _, prefix := range []string{"CHANNEL", "MODEL", "PTIER", "ATTEMPT", "LMODEL", "REVISION", "ROUTE"} {
		insert("id_sequences", map[string]any{"name": "id:" + prefix, "value": 200})
	}
	insert("subscription_plans", map[string]any{"id": "plan", "name": "Fixture plan", "quota_json": `{"daily":{"enabled":true,"amountMicrocredits":100000}}`, "benefits_json": `{"maxConcurrentTasks":3}`, "allowed_scope_json": `{"channelIds":["CHANNEL-7"]}`})
	insert("subscription_plan_specs", map[string]any{"id": "spec", "plan_id": "plan", "price_fen": 999, "validity_days": 30})
	insert("user_subscriptions", map[string]any{"id": "sub", "user_id": "owner", "plan_id": "plan", "spec_id": "spec", "status": "active", "source": "purchase", "start_at": now, "expire_at": now.AddDate(0, 1, 0), "plan_snapshot_json": `{"planName":"Original snapshot"}`})
	insert("subscription_quota_grants", map[string]any{"id": "grant", "subscription_id": "sub", "user_id": "owner", "period_type": "daily", "period_key": "d20260930", "period_start_at": now.Add(-8 * time.Hour), "period_end_at": now.Add(16 * time.Hour), "granted_microcredits": 100000, "used_microcredits": 2700})
	for index, status := range []string{"settled", "running", "refunded", "uncertain"} {
		id := fmt.Sprintf("bill-%d", index)
		consumed, applied := int64(0), int64(1000)
		if status == "settled" {
			consumed, applied = 700, 700
		}
		if status == "refunded" {
			applied = 0
		}
		insert("billing_orders", map[string]any{"id": id, "user_id": "owner", "task_id": fmt.Sprintf("task-%d", index), "status": status, "plan_subscription_id": "sub", "plan_reserved_microcredits": 1000, "plan_consumed_microcredits": consumed, "actual_amount_microcredits": consumed})
		insert("subscription_quota_allocations", map[string]any{"billing_order_id": id, "grant_id": "grant", "reserved_microcredits": 1000, "applied_microcredits": applied})
		insert("tasks", map[string]any{"id": fmt.Sprintf("task-%d", index), "user_id": "owner", "status": "completed", "priority": 3, "billing_order_id": id, "result_json": `{"original":"keep"}`})
	}
	insert("credit_accounts", map[string]any{"user_id": "owner", "available_microcredits": 30000, "reserved_microcredits": 2000, "version": 8})
	insert("credit_ledger_entries", map[string]any{"id": "ledger", "user_id": "owner", "type": "consume", "billing_order_id": "bill-0", "available_delta_microcredits": -700, "reserved_delta_microcredits": 0, "reference_key": "fixture-ledger"})
	insert("payment_orders", map[string]any{"id": "payment", "user_id": "owner", "order_kind": "plan", "plan_spec_id": "spec", "status": "credited", "amount_fen": 999, "credited_at": now})
	insert("redeem_batches", map[string]any{"id": "batch", "prize_type": "plan", "plan_id": "plan", "spec_id": "spec"})
	insert("invite_records", map[string]any{"user_id": "invitee", "l1_inviter_id": "owner", "code_used": "TESTCODE", "status": "approved", "approved_at": now})
	insert("reward_accounts", map[string]any{"user_id": "owner", "total_micro_yuan": 30000000, "available_micro_yuan": 17000000, "frozen_micro_yuan": 10000000, "used_micro_yuan": 3000000, "version": 7})
	for index, status := range []string{"pending", "credited", "voided"} {
		insert("invite_reward_records", map[string]any{"id": fmt.Sprintf("reward-%d", index), "inviter_id": "owner", "invitee_id": "invitee", "payment_order_id": "payment", "level": 1, "source": "plan", "order_amount_fen": 999, "rate_bp": 1000, "amount_micro_yuan": 999000, "status": status, "reference_key": fmt.Sprintf("fixture-reward-%d", index)})
		insert("withdraw_requests", map[string]any{"id": fmt.Sprintf("withdraw-%d", index), "user_id": "owner", "amount_micro_yuan": 10000000, "fee_micro_yuan": 100000, "actual_micro_yuan": 9900000, "method": "alipay", "account_cipher": "enc:v1:fixture-only", "status": index, "reviewed_by": "owner"})
	}
	insert("withdraw_accounts", map[string]any{"user_id": "owner", "method": "alipay", "account_cipher": "enc:v1:fixture-only"})
	insert("transfer_records", map[string]any{"id": "transfer", "user_id": "owner", "amount_micro_yuan": 3000000, "rate_milli": 1000, "credits_microcredit": 3000000})
	insert("system_settings", map[string]any{"key": "sms", "value_json": `{"enabled":true,"provider":"aliyun","aliyun":{"accessKeySecret":"enc:v1:fixture-only"},"risk":{"maxVerifyAttempts":3,"sendIntervalSeconds":30,"dailySendLimit":5}}`})
	insert("system_settings", map[string]any{"key": "agreements", "value_json": `{"privacyPolicy":"Fixture policy","termsOfService":"Fixture terms"}`})
	insert("system_settings", map[string]any{"key": "github_oauth", "value_json": `{"enabled":true,"clientSecret":"enc:v1:fixture-only"}`})
	insert("phone_verification_codes", map[string]any{"id": "sms-code", "phone": "13800138000", "purpose": "registration", "code_hash": "fixture-only", "failed_attempts": 3, "expires_at": now.Add(time.Minute)})
	insert("o_auth_states", map[string]any{"id": "oauth-state", "provider": "github", "state_hash": "fixture-only", "purpose": "bind", "bind_user_id": "owner", "expires_at": now.Add(time.Minute)})
	insert("canvas_projects", map[string]any{"id": "canvas", "user_id": "owner", "linked_inspiration_id": "inspiration", "linked_inspiration_revision": 4, "canvas_read_only": true, "payload_json": `{"fixture":"original canvas"}`})
	insert("inspirations", map[string]any{"id": "inspiration", "author_id": "owner", "source_canvas_id": "canvas", "review_status": "approved", "review_note": "Original review", "reviewed_by": "owner", "reviewed_at": now})
	insert("inspiration_resources", map[string]any{"id": "inspiration-resource", "inspiration_id": "inspiration", "origin_resource_id": "resource"})
	insert("inspiration_likes", map[string]any{"id": "like", "inspiration_id": "inspiration", "user_id": "invitee"})
	insert("inspiration_imports", map[string]any{"id": "import", "inspiration_id": "inspiration", "user_id": "invitee", "canvas_id": "canvas"})
	insert("inspiration_import_resources", map[string]any{"id": "import-resource", "import_id": "import", "origin_resource_id": "resource"})
	insert("inspiration_drawings", map[string]any{"id": "drawing", "inspiration_id": "inspiration", "drawing_id": "original-drawing", "payload_json": `{"fixture":"drawing"}`})
	insert("inspiration_publish_quota", map[string]any{"author_id": "owner", "day_key": "2026-09-30", "day_count": 2})
	insert("canvas_drawing_documents", map[string]any{"id": "drawing-doc", "user_id": "owner", "canvas_id": "canvas", "drawing_id": "original-drawing", "payload_json": `{"fixture":"document"}`})
}

type mirrorTableSnapshot struct {
	Columns []string
	Hash    [32]byte
	Rows    int
}

func snapshotMirrorTable(t *testing.T, db *gorm.DB, table string, columns []string, where string) mirrorTableSnapshot {
	t.Helper()
	if columns == nil {
		types, err := db.Migrator().ColumnTypes(table)
		if err != nil {
			t.Fatal(err)
		}
		for _, column := range types {
			columns = append(columns, column.Name())
		}
		sort.Strings(columns)
	}
	quoted := make([]string, len(columns))
	for index, column := range columns {
		quoted[index] = `"` + strings.ReplaceAll(column, `"`, `""`) + `"`
	}
	query := `SELECT ` + strings.Join(quoted, ",") + ` FROM "` + strings.ReplaceAll(table, `"`, `""`) + `"`
	if where != "" {
		query += " WHERE " + where
	}
	rows, err := db.Raw(query).Rows()
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	values := make([]string, 0)
	for rows.Next() {
		cells := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for index := range cells {
			pointers[index] = &cells[index]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(cells)
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, string(raw))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(values)
	return mirrorTableSnapshot{Columns: columns, Hash: sha256.Sum256([]byte(strings.Join(values, "\n"))), Rows: len(values)}
}

func assertMirrorFixtureUpgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	fixture := loadMirrorFixture(t)
	before := make(map[string]mirrorTableSnapshot, len(fixture.Tables))
	for _, table := range fixture.Tables {
		before[table.Name] = snapshotMirrorTable(t, db, table.Name, nil, "")
	}
	report, err := CheckSchemaUpgrade(db)
	if err != nil || report.Current != 40 || report.Expected != MirrorSchemaVersion || report.PendingMigrations != len(mirrorMigrationPlan())-40 || report.Lineage != MirrorSchemaLineage || !report.LegacySMSResave || !report.LegacyFeatureReview || report.LegacyLinkedCanvases != 1 || report.LegacyInspirations != 1 || report.LegacyCanvasDrawings != 1 || report.LegacyGitHubIDs != 1 || !report.LegacyGitHubEnabled {
		t.Fatalf("unexpected legacy preflight: %+v error=%v", report, err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := MigrateSchema(db); err != nil {
			t.Fatalf("upgrade attempt %d: %v", attempt, err)
		}
		if err := RequireSchemaVersion(db); err != nil {
			t.Fatal(err)
		}
		for _, table := range fixture.Tables {
			where := ""
			if table.Name == "schema_migrations" {
				where = "version <= 40"
			}
			after := snapshotMirrorTable(t, db, table.Name, before[table.Name].Columns, where)
			if !reflect.DeepEqual(before[table.Name], after) {
				t.Fatalf("original data changed in %s on attempt %d (before=%d rows after=%d rows)", table.Name, attempt, before[table.Name].Rows, after.Rows)
			}
		}
		for _, index := range fixture.Indices {
			if !db.Migrator().HasIndex(index.Table, index.Name) {
				t.Fatalf("original index removed: %s", index.Name)
			}
		}
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Expected != MirrorSchemaVersion || status.Current != MirrorSchemaVersion || status.Lineage != MirrorSchemaLineage {
		t.Fatalf("unexpected upgraded status: %+v %v", status, err)
	}
	for _, entity := range Models() {
		statement := &gorm.Statement{DB: db}
		if err := statement.Parse(entity); err != nil {
			t.Fatal(err)
		}
		for _, field := range statement.Schema.Fields {
			if field.DBName != "" && !field.IgnoreMigration && !db.Migrator().HasColumn(entity, field.DBName) {
				t.Fatalf("current model missing field %s.%s", statement.Schema.Table, field.DBName)
			}
		}
	}
	t.Logf("preserved all original columns/rows across %d tables, %d indexes and 40 historical migrations; verified 2 migration runs", len(fixture.Tables), len(fixture.Indices))
}

func TestMirrorSchema40UpgradePreservesLedgerAndBusinessRows(t *testing.T) {
	assertMirrorFixtureUpgrade(t, mirrorFixtureDatabase(t))
}

func TestMirrorSchema40RejectsPartialUnknownAndMixedLedger(t *testing.T) {
	for _, scenario := range []string{"missing-published", "checksum", "mixed-official", "unknown-appended", "missing-table", "missing-column"} {
		t.Run(scenario, func(t *testing.T) {
			db := mirrorFixtureDatabase(t)
			var err error
			switch scenario {
			case "missing-published":
				err = db.Exec("DELETE FROM schema_migrations WHERE version = 40").Error
			case "checksum":
				err = db.Exec("UPDATE schema_migrations SET checksum = 'unknown' WHERE version = 39").Error
			case "mixed-official":
				err = db.Exec("UPDATE schema_migrations SET name = ?, checksum = ? WHERE version = 35", "auth_notifications", authNotificationsChecksum).Error
			case "unknown-appended":
				err = db.Create(&schemaMigration{Version: 41, Name: "unknown", Checksum: "unknown", AppliedAt: time.Now().UTC()}).Error
			case "missing-table":
				err = db.Migrator().DropTable("inspirations")
			case "missing-column":
				err = db.Exec("ALTER TABLE users DROP COLUMN display_name_changed_at").Error
			}
			if err != nil {
				t.Fatal(err)
			}
			before := snapshotMirrorTable(t, db, "schema_migrations", nil, "")
			if _, err := CheckSchemaUpgrade(db); err == nil {
				t.Fatal("read-only preflight accepted unsupported lineage")
			}
			if err := MigrateSchema(db); err == nil {
				t.Fatal("migration accepted unsupported lineage")
			}
			after := snapshotMirrorTable(t, db, "schema_migrations", before.Columns, "")
			if !reflect.DeepEqual(before, after) {
				t.Fatal("rejection changed historical ledger")
			}
			if db.Migrator().HasTable(&model.AuthVerification{}) || db.Migrator().HasColumn(&model.Task{}, "MediaStage") {
				t.Fatal("rejection left partial upstream schema")
			}
		})
	}
}

func TestCurrentFusedSchemaRemainsUnchangedByMirrorSupport(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	before := snapshotMirrorTable(t, db, "schema_migrations", nil, "")
	for attempt := 0; attempt < 2; attempt++ {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
		report, err := CheckSchemaUpgrade(db)
		if err != nil || !report.Ready || report.Expected != CurrentSchemaVersion || report.Current != CurrentSchemaVersion || report.Lineage != "" || report.PendingMigrations != 0 {
			t.Fatalf("official lineage changed: %+v %v", report, err)
		}
		if after := snapshotMirrorTable(t, db, "schema_migrations", before.Columns, ""); !reflect.DeepEqual(before, after) {
			t.Fatal("official historical ledger changed")
		}
	}
}

func TestMirrorSchema40MigrationRollsBackAtomic(t *testing.T) {
	db := mirrorFixtureDatabase(t)
	before := snapshotMirrorTable(t, db, "schema_migrations", nil, "")
	if err := db.Callback().Create().Before("gorm:create").Register("mirror-upgrade-failure", func(tx *gorm.DB) {
		if record, ok := tx.Statement.Dest.(*schemaMigration); ok && record.Version == 60 {
			tx.AddError(errors.New("injected legacy upgrade failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := MigrateSchema(db); err == nil || !strings.Contains(err.Error(), "injected legacy upgrade failure") {
		t.Fatalf("expected transactional migration failure, got %v", err)
	}
	if after := snapshotMirrorTable(t, db, "schema_migrations", before.Columns, ""); !reflect.DeepEqual(before, after) {
		t.Fatal("failed migration changed historical ledger")
	}
	for _, entity := range []any{&model.AuthVerification{}, &model.CloudAgentGeminiCache{}, &model.CloudAgentPiSession{}, &model.UserAvatar{}} {
		if db.Migrator().HasTable(entity) {
			t.Fatalf("failed migration retained new table %T", entity)
		}
	}
	if db.Migrator().HasColumn(&model.Task{}, "MediaStage") || db.Migrator().HasColumn(&model.User{}, "AvatarMode") {
		t.Fatal("failed migration retained new fields")
	}
}

func TestOfficialSchemaRejectsUnexpectedReservedMigration(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&schemaMigration{Version: 44, Name: "unreleased", Checksum: "unknown", AppliedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := RequireSchemaVersion(db); err == nil {
		t.Fatal("startup accepted an unknown reserved migration")
	}
	if _, err := CheckSchemaUpgrade(db); err == nil {
		t.Fatal("preflight accepted an unknown reserved migration")
	}
}

func TestMirrorSchema40PostgresIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_MIRROR40_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_MIRROR40_POSTGRES_DSN is not configured")
	}
	db, err := Open(Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatal("connect to isolated PostgreSQL fixture failed")
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, "canvas_mirror40_validation") {
		t.Fatal("integration test requires an explicitly isolated canvas_mirror40_validation database")
	}
	report, err := CheckSchemaUpgrade(db)
	if err != nil || report.Current != 40 || report.Lineage != MirrorSchemaLineage {
		t.Fatal("integration fixture must be generated by the original schema-40 migration command")
	}
	for _, table := range loadMirrorFixture(t).Tables {
		if table.Name == "schema_migrations" {
			continue
		}
		var count int64
		if err := db.Table(table.Name).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("isolated original fixture table %s must be empty", table.Name)
		}
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	seedMirrorBusinessFixture(t, tx)
	assertMirrorFixtureUpgrade(t, tx)
}

func TestMirrorSchema40PreflightReportsGitHubWithoutExposingSettings(t *testing.T) {
	db := mirrorFixtureDatabase(t)
	if err := db.Exec("UPDATE canvas_projects SET linked_inspiration_id = '', canvas_read_only = false").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM inspirations").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM canvas_drawing_documents").Error; err != nil {
		t.Fatal(err)
	}
	before := snapshotMirrorTable(t, db, "sqlite_master", []string{"type", "name", "tbl_name", "sql"}, "")
	report, err := CheckSchemaUpgrade(db)
	if err != nil {
		t.Fatal(err)
	}
	if report.LegacyLinkedCanvases != 0 || report.LegacyInspirations != 0 || report.LegacyCanvasDrawings != 0 || report.LegacyGitHubIDs != 1 || !report.LegacyGitHubEnabled || !report.LegacyFeatureReview {
		t.Fatalf("GitHub login compatibility was not reported: %+v", report)
	}
	if after := snapshotMirrorTable(t, db, "sqlite_master", before.Columns, ""); !reflect.DeepEqual(before, after) {
		t.Fatal("read-only preflight changed schema objects")
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"fixture-only", "TESTCODE", "13800138000", "owner@example.invalid", "clientSecret", "value_json", "original-drawing"} {
		if strings.Contains(string(raw), private) {
			t.Fatal("preflight exposed business values or settings")
		}
	}
}

func TestMirrorSchema40PreflightRequiresReviewForStandaloneDrawingDocuments(t *testing.T) {
	db := mirrorFixtureDatabase(t)
	for _, statement := range []string{
		"UPDATE canvas_projects SET linked_inspiration_id = '', canvas_read_only = false",
		"DELETE FROM inspirations",
		"DELETE FROM user_identities",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", "github_oauth").Update("value_json", `{"enabled":false}`).Error; err != nil {
		t.Fatal(err)
	}
	report, err := CheckSchemaUpgrade(db)
	if err != nil {
		t.Fatal(err)
	}
	if report.LegacyLinkedCanvases != 0 || report.LegacyInspirations != 0 || report.LegacyGitHubIDs != 0 || report.LegacyGitHubEnabled || report.LegacyCanvasDrawings != 1 || !report.LegacyFeatureReview {
		t.Fatalf("standalone drawing compatibility was not reported: %+v", report)
	}
	if err := db.Exec("DELETE FROM canvas_drawing_documents").Error; err != nil {
		t.Fatal(err)
	}
	report, err = CheckSchemaUpgrade(db)
	if err != nil || report.LegacyCanvasDrawings != 0 || report.LegacyFeatureReview {
		t.Fatalf("empty legacy feature data requires review: %+v error=%v", report, err)
	}
}
