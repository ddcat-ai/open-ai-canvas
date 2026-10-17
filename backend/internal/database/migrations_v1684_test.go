package database

import (
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var v1684Indexes = []struct {
	entity any
	name   string
}{
	{&model.ModelChannel{}, "idx_model_channels_catalog_provider_id"},
	{&model.ApiCallLog{}, "idx_api_logs_created_epoch"},
	{&model.ApiCallLog{}, "idx_api_logs_kind_status_created"},
	{&model.Task{}, "idx_tasks_created_epoch"},
	{&model.CreditLedgerEntry{}, "idx_credit_ledger_user_type"},
}

func applyPublishedMigrationBoundary(t *testing.T, db *gorm.DB, plan []migration, boundary int64) {
	t.Helper()
	applyPublishedMigrationPlan(t, db, plan, boundary)
	// Historical AutoMigrate operations use today's models; restore the actual
	// pre-v1.6.8.4 columns and indexes before exercising the appended migrations.
	for _, item := range v1684Indexes {
		if err := db.Exec(`DROP INDEX IF EXISTS "` + item.name + `"`).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		entity any
		field  string
	}{
		{&model.ModelChannel{}, "CatalogProviderID"},
		{&model.ChannelModel{}, "CatalogModelKey"},
		{&model.ApiCallLog{}, "CreatedAtEpoch"},
		{&model.Task{}, "CreatedAtEpoch"},
	} {
		if err := db.Migrator().DropColumn(item.entity, item.field); err != nil {
			t.Fatal(err)
		}
	}
}

func applyPublishedMigrationPlan(t *testing.T, db *gorm.DB, plan []migration, boundary int64) {
	t.Helper()
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		t.Fatal(err)
	}
	appliedAt := time.Date(2026, 10, 14, 1, 2, 3, 0, time.UTC)
	for _, item := range plan {
		if item.version > boundary {
			continue
		}
		var count int64
		if err := db.Model(&schemaMigration{}).Where("version = ?", item.version).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			continue
		}
		if err := item.apply(db); err != nil {
			t.Fatalf("apply published migration %d: %v", item.version, err)
		}
		if err := db.Create(&schemaMigration{
			Version: item.version, Name: item.name, Checksum: item.checksum,
			AppliedAt: appliedAt.Add(time.Duration(item.version) * time.Minute),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func seedV1684UpgradeBusinessRows(t *testing.T, db *gorm.DB) time.Time {
	t.Helper()
	createdAt := time.Date(2026, 10, 15, 12, 30, 45, 0, time.FixedZone("UTC+8", 8*60*60))
	insert := func(table string, fields map[string]any) {
		t.Helper()
		fields["created_at"] = createdAt
		if db.Migrator().HasColumn(table, "updated_at") {
			fields["updated_at"] = createdAt
		}
		if err := db.Table(table).Create(fields).Error; err != nil {
			t.Fatalf("seed %s: %v", table, err)
		}
	}
	insert("users", map[string]any{"id": "v1684-owner", "username": "v1684_owner", "email": "v1684@example.invalid", "invite_code": "NEWTEST1", "role": "admin", "status": "active"})
	insert("users", map[string]any{"id": "v1684-invitee", "username": "v1684_invitee", "invite_code": "NEWTEST2"})
	insert("model_channels", map[string]any{"id": "v1684-channel", "user_id": "v1684-owner", "name": "Original provider", "enabled": true})
	insert("channel_models", map[string]any{"id": "v1684-model", "channel_id": "v1684-channel", "model_key": "original-model", "provider_model_key": "original-provider-model", "unit_price_microcredits": 789, "enabled": true})
	insert("subscription_plans", map[string]any{"id": "v1684-plan", "name": "Original plan", "quota_json": `{"weekly":{"enabled":true,"amountMicrocredits":50000}}`})
	insert("subscription_plan_specs", map[string]any{"id": "v1684-spec", "plan_id": "v1684-plan", "price_fen": 1999, "validity_days": 30})
	insert("user_subscriptions", map[string]any{"id": "v1684-sub", "user_id": "v1684-owner", "plan_id": "v1684-plan", "spec_id": "v1684-spec", "status": "active", "start_at": createdAt, "expire_at": createdAt.AddDate(0, 1, 0), "plan_snapshot_json": `{"planName":"Keep original plan"}`})
	insert("subscription_quota_grants", map[string]any{"id": "v1684-grant", "subscription_id": "v1684-sub", "user_id": "v1684-owner", "period_type": "weekly", "period_key": "v1684-week", "period_start_at": createdAt, "period_end_at": createdAt.AddDate(0, 0, 7), "granted_microcredits": 50000, "used_microcredits": 789})
	insert("billing_orders", map[string]any{"id": "v1684-bill", "user_id": "v1684-owner", "task_id": "v1684-task", "idempotency_key": "v1684-bill", "status": "settled", "plan_subscription_id": "v1684-sub", "plan_reserved_microcredits": 1000, "plan_consumed_microcredits": 789, "actual_amount_microcredits": 789})
	insert("subscription_quota_allocations", map[string]any{"billing_order_id": "v1684-bill", "grant_id": "v1684-grant", "reserved_microcredits": 1000, "applied_microcredits": 789})
	insert("tasks", map[string]any{"id": "v1684-task", "user_id": "v1684-owner", "status": "completed", "priority": 4, "billing_order_id": "v1684-bill", "result_json": `{"media":"original-resource"}`})
	insert("api_call_logs", map[string]any{"id": "v1684-log", "user_id": "v1684-owner", "task_id": "v1684-task", "status": "success", "request_kind": "generate", "response_body": `{"original":true}`})
	insert("credit_accounts", map[string]any{"user_id": "v1684-owner", "available_microcredits": 12345, "reserved_microcredits": 678, "version": 3})
	insert("credit_ledger_entries", map[string]any{"id": "v1684-ledger", "user_id": "v1684-owner", "type": "consume", "billing_order_id": "v1684-bill", "amount_microcredits": -789, "reference_key": "v1684-ledger"})
	insert("payment_orders", map[string]any{"id": "v1684-payment", "user_id": "v1684-owner", "idempotency_key": "v1684-payment", "order_kind": "plan", "plan_spec_id": "v1684-spec", "status": "credited", "amount_fen": 1999})
	insert("invite_records", map[string]any{"user_id": "v1684-invitee", "l1_inviter_id": "v1684-owner", "code_used": "NEWTEST1", "status": "approved"})
	insert("reward_accounts", map[string]any{"user_id": "v1684-owner", "total_micro_yuan": 3000000, "available_micro_yuan": 1500000, "frozen_micro_yuan": 1000000, "used_micro_yuan": 500000, "version": 5})
	insert("invite_reward_records", map[string]any{"id": "v1684-reward", "inviter_id": "v1684-owner", "invitee_id": "v1684-invitee", "payment_order_id": "v1684-payment", "level": 1, "amount_micro_yuan": 3000000, "status": "credited", "reference_key": "v1684-reward"})
	insert("withdraw_requests", map[string]any{"id": "v1684-withdraw", "user_id": "v1684-owner", "amount_micro_yuan": 1000000, "method": "alipay", "account_cipher": "enc:v1:fixture-only", "status": 0})
	insert("withdraw_accounts", map[string]any{"user_id": "v1684-owner", "method": "alipay", "account_cipher": "enc:v1:fixture-only"})
	insert("transfer_records", map[string]any{"id": "v1684-transfer", "user_id": "v1684-owner", "amount_micro_yuan": 500000, "rate_milli": 1000, "credits_microcredit": 500000})
	insert("canvas_projects", map[string]any{"id": "v1684-canvas", "user_id": "v1684-owner", "revision": 13, "title": "Original canvas", "payload_json": `{"nodes":{"image":{"assetId":"original-asset"}},"connections":[]}`})
	insert("system_settings", map[string]any{"key": "v1684-agreement", "value_json": `{"privacyPolicy":"Keep agreement","termsOfService":"Keep terms"}`})
	return createdAt
}

func openV1684PostgresFixture(t *testing.T, variable string, prefix string) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv(variable))
	if dsn == "" {
		t.Skip(variable + " is not configured")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Hostname() != "127.0.0.1" || !strings.HasPrefix(strings.TrimPrefix(parsed.Path, "/"), prefix) {
		t.Fatal("PostgreSQL upgrade test requires an explicitly isolated local fixture database")
	}
	db, err := Open(Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatal("open isolated PostgreSQL fixture failed")
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasPrefix(name, prefix) {
		t.Fatal("PostgreSQL server returned an unexpected fixture database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { _ = tx.Rollback().Error })
	return tx
}

func TestV1684UpgradePreservesPublishedCustomDatabases(t *testing.T) {
	for _, fixture := range []struct {
		name     string
		mirror   bool
		postgres bool
	}{
		{name: "fused57"},
		{name: "mirror62", mirror: true},
		{name: "postgres-fused57", postgres: true},
		{name: "postgres-mirror62", mirror: true, postgres: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var db *gorm.DB
			var plan []migration
			boundary, expected, wantLineage := int64(57), CurrentSchemaVersion, ""
			if fixture.mirror {
				if fixture.postgres {
					db = openV1684PostgresFixture(t, "CANVAS_TEST_MIRROR40_POSTGRES_DSN", "canvas_mirror40_validation")
					report, err := CheckSchemaUpgrade(db)
					if err != nil || report.Current != 40 || report.Lineage != MirrorSchemaLineage {
						t.Fatal("PostgreSQL fixture must come from the original schema-40 migration command")
					}
					for _, table := range loadMirrorFixture(t).Tables {
						if table.Name == "schema_migrations" {
							continue
						}
						var count int64
						if err := db.Table(table.Name).Count(&count).Error; err != nil || count != 0 {
							t.Fatalf("original PostgreSQL fixture table %s must be empty", table.Name)
						}
					}
					seedMirrorBusinessFixture(t, db)
				} else {
					db = mirrorFixtureDatabase(t)
				}
				plan = mirrorMigrationPlan()
				boundary, expected, wantLineage = 62, MirrorSchemaVersion, MirrorSchemaLineage
			} else if fixture.postgres {
				db = openV1684PostgresFixture(t, "CANVAS_TEST_V1684_POSTGRES_DSN", "canvas_v1684_validation")
				var tables int64
				if err := db.Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&tables).Error; err != nil || tables != 0 {
					t.Fatal("fused PostgreSQL fixture must be empty before constructing the published schema")
				}
				plan = schemaMigrations
			} else {
				var err error
				db, err = Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
				if err != nil {
					t.Fatal(err)
				}
				sqlDB, err := db.DB()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = sqlDB.Close() })
				db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
				plan = schemaMigrations
			}
			applyPublishedMigrationBoundary(t, db, plan, boundary)
			createdAt := seedV1684UpgradeBusinessRows(t, db)
			tables := []string{
				"users", "model_channels", "channel_models", "tasks", "api_call_logs",
				"credit_accounts", "credit_ledger_entries", "billing_orders", "payment_orders",
				"subscription_plans", "subscription_plan_specs", "user_subscriptions",
				"subscription_quota_grants", "subscription_quota_allocations",
				"invite_records", "reward_accounts", "invite_reward_records",
				"withdraw_requests", "withdraw_accounts", "transfer_records",
				"canvas_projects", "system_settings",
			}
			before := make(map[string]mirrorTableSnapshot, len(tables))
			for _, table := range tables {
				before[table] = snapshotMirrorTable(t, db, table, nil, "")
			}
			ledger := snapshotMirrorTable(t, db, "schema_migrations", nil, "")
			report, err := CheckSchemaUpgrade(db)
			if err != nil || report.Current != boundary || report.Expected != expected || report.Lineage != wantLineage || report.PendingMigrations != int(expected-boundary) || report.Ready {
				t.Fatalf("unexpected published preflight: %+v error=%v", report, err)
			}
			var upgradedLedger mirrorTableSnapshot
			for attempt := 0; attempt < 2; attempt++ {
				if err := MigrateSchema(db); err != nil {
					t.Fatalf("upgrade attempt %d: %v", attempt, err)
				}
				if err := RequireSchemaVersion(db); err != nil {
					t.Fatal(err)
				}
				where := "version <= 57"
				if boundary == 62 {
					where = "version <= 62"
				}
				if after := snapshotMirrorTable(t, db, "schema_migrations", ledger.Columns, where); !reflect.DeepEqual(ledger, after) {
					t.Fatal("published migration version/name/checksum/applied_at changed")
				}
				allRecords := snapshotMirrorTable(t, db, "schema_migrations", nil, "")
				if attempt == 0 {
					upgradedLedger = allRecords
				} else if !reflect.DeepEqual(upgradedLedger, allRecords) {
					t.Fatal("rerunning migrations changed the upgraded ledger")
				}
				for _, table := range tables {
					after := snapshotMirrorTable(t, db, table, before[table].Columns, "")
					if !reflect.DeepEqual(before[table], after) {
						t.Fatalf("original business data changed in %s on attempt %d", table, attempt)
					}
				}
				for _, item := range v1684Indexes {
					if !db.Migrator().HasIndex(item.entity, item.name) {
						t.Fatalf("missing appended migration index %s", item.name)
					}
				}
				for _, table := range []string{"tasks", "api_call_logs"} {
					if db.Dialector.Name() != "sqlite" {
						if !db.Migrator().HasColumn(table, "created_at_epoch") {
							t.Fatalf("missing epoch column in %s", table)
						}
						continue
					}
					var epoch int64
					id := "v1684-task"
					if table == "api_call_logs" {
						id = "v1684-log"
					}
					if err := db.Table(table).Select("created_at_epoch").Where("id = ?", id).Scan(&epoch).Error; err != nil {
						t.Fatal(err)
					}
					if epoch != createdAt.Unix() {
						t.Fatalf("%s epoch = %d, want %d", table, epoch, createdAt.Unix())
					}
				}
				var providerID, modelKey string
				if err := db.Table("model_channels").Select("catalog_provider_id").Where("id = ?", "v1684-channel").Scan(&providerID).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Table("channel_models").Select("catalog_model_key").Where("id = ?", "v1684-model").Scan(&modelKey).Error; err != nil {
					t.Fatal(err)
				}
				if providerID != "" || modelKey != "" {
					t.Fatal("legacy channels were assigned a fabricated catalog source")
				}
				status, err := ReadSchemaStatus(db)
				if err != nil || !status.Ready || status.Current != expected || status.Expected != expected || status.Lineage != wantLineage {
					t.Fatalf("unexpected upgraded status: %+v error=%v", status, err)
				}
			}
			for offset, identity := range []struct{ name, checksum string }{
				{"provider_catalog_source", "sha256:provider-catalog-source-v55"},
				{"sql_perf_indexes", "sha256:sql-perf-indexes-v56-20261016"},
			} {
				var record schemaMigration
				if err := db.First(&record, "version = ?", boundary+int64(offset)+1).Error; err != nil {
					t.Fatal(err)
				}
				if record.Name != identity.name || record.Checksum != identity.checksum {
					t.Fatalf("appended upstream identity changed: %+v", record)
				}
			}
		})
	}
}

func TestV1684MigrationPlansFreezePublishedBusinessIdentities(t *testing.T) {
	for _, item := range []struct {
		plan     []migration
		version  int64
		name     string
		checksum string
	}{
		{schemaMigrations, 55, "mirror_subscription_plans", "sha256:mirror-subscription-plans-v55"},
		{schemaMigrations, 56, "mirror_invite_rewards_and_agreement_consent", "sha256:mirror-invite-rewards-and-agreement-consent-v56"},
		{schemaMigrations, 57, "mirror_subscription_quota_caps", "sha256:mirror-subscription-quota-caps-v57"},
		{schemaMigrations, 58, "provider_catalog_source", "sha256:provider-catalog-source-v55"},
		{schemaMigrations, 59, "sql_perf_indexes", "sha256:sql-perf-indexes-v56-20261016"},
		{mirrorMigrationPlan(), 62, "mirror_legacy_compatibility", "sha256:mirror-legacy-compatibility-v62"},
		{mirrorMigrationPlan(), 63, "provider_catalog_source", "sha256:provider-catalog-source-v55"},
		{mirrorMigrationPlan(), 64, "sql_perf_indexes", "sha256:sql-perf-indexes-v56-20261016"},
	} {
		found := false
		for _, migration := range item.plan {
			if migration.version == item.version {
				found = true
				if migration.name != item.name || migration.checksum != item.checksum {
					t.Fatalf("published migration %d changed: %+v", item.version, migration)
				}
			}
		}
		if !found {
			t.Fatalf("published migration %d disappeared", item.version)
		}
	}
}
