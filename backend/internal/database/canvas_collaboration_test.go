package database

import (
	"reflect"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCanvasCollaborationUpgradePreservesPublishedCustomDatabases(t *testing.T) {
	for _, fixture := range []struct {
		name     string
		mirror   bool
		postgres bool
	}{
		{name: "fused59"},
		{name: "mirror64", mirror: true},
		{name: "postgres-fused59", postgres: true},
		{name: "postgres-mirror64", mirror: true, postgres: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var db *gorm.DB
			plan, boundary, expected, wantLineage := schemaMigrations, int64(59), CurrentSchemaVersion, ""
			if fixture.mirror {
				if fixture.postgres {
					db = openV1684PostgresFixture(t, "CANVAS_TEST_MIRROR40_POSTGRES_DSN", "canvas_mirror40_validation")
					report, err := CheckSchemaUpgrade(db)
					if err != nil || report.Current != 40 || report.Lineage != MirrorSchemaLineage {
						t.Fatal("PostgreSQL fixture must come from the original schema-40 migration command")
					}
					seedMirrorBusinessFixture(t, db)
				} else {
					db = mirrorFixtureDatabase(t)
				}
				plan, boundary, expected, wantLineage = mirrorMigrationPlan(), 64, MirrorSchemaVersion, MirrorSchemaLineage
			} else if fixture.postgres {
				db = openV1684PostgresFixture(t, "CANVAS_TEST_V1684_POSTGRES_DSN", "canvas_v1684_validation")
				var tables int64
				if err := db.Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&tables).Error; err != nil || tables != 0 {
					t.Fatal("fused PostgreSQL fixture must be empty before constructing the published schema")
				}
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
			}
			applyPublishedMigrationPlan(t, db, plan, boundary)
			// Historical AutoMigrate operations use today's models; restore the
			// actual boundary before the collaboration migration was published.
			if err := db.Migrator().DropTable(&model.CanvasEditLease{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Migrator().DropColumn(&model.Task{}, "AgentExecutionReady"); err != nil {
				t.Fatal(err)
			}
			seedV1684UpgradeBusinessRows(t, db)
			for _, item := range []struct {
				id, operation, status, executionOwner string
			}{
				{"existing-execution", "cloud_agent", "text_replay", "owner"},
				{"completed-execution", "cloud_agent", "succeeded", "owner"},
				{"reservation", "cloud_agent", "text_replay", ""},
				{"terminal-reservation", "cloud_agent", "failed", ""},
				{"other-owner", "cloud_agent", "text_replay", "someone-else"},
				{"ordinary-task", "image", "text_replay", "owner"},
			} {
				if err := db.Table("tasks").Create(map[string]any{
					"id": item.id, "user_id": "owner", "project_id": "canvas",
					"operation": item.operation, "status": item.status, "prompt": "preserved",
				}).Error; err != nil {
					t.Fatal(err)
				}
				if item.executionOwner != "" {
					if err := db.Table("cloud_agent_executions").Create(map[string]any{
						"id": item.id, "user_id": item.executionOwner, "status": "completed", "state_json": "{}",
					}).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			tables := []string{
				"tasks", "cloud_agent_executions", "users", "canvas_projects", "system_settings",
				"subscription_plans", "subscription_plan_specs", "user_subscriptions",
				"subscription_quota_grants", "subscription_quota_allocations",
				"credit_accounts", "credit_ledger_entries", "billing_orders", "payment_orders",
				"invite_records", "reward_accounts", "invite_reward_records",
				"withdraw_requests", "withdraw_accounts", "transfer_records",
			}
			before := make(map[string]mirrorTableSnapshot, len(tables))
			for _, table := range tables {
				before[table] = snapshotMirrorTable(t, db, table, nil, "")
			}
			ledger := snapshotMirrorTable(t, db, "schema_migrations", nil, "")
			report, err := CheckSchemaUpgrade(db)
			// The fork publishes the collaboration migration after upstream's last
			// one, so every remaining migration in the plan is still pending here
			// (collaboration and the agent memory proposal added in v1.6.9).
			if err != nil || report.Current != boundary || report.Expected != expected || report.Lineage != wantLineage || report.PendingMigrations != int(expected-boundary) || report.Ready {
				t.Fatalf("unexpected pre-upgrade status: %+v %v", report, err)
			}
			var upgradedLedger mirrorTableSnapshot
			for attempt := range 2 {
				if err := MigrateSchema(db); err != nil {
					t.Fatal(err)
				}
				where := "version <= 59"
				if fixture.mirror {
					where = "version <= 64"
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
					if after := snapshotMirrorTable(t, db, table, before[table].Columns, ""); !reflect.DeepEqual(before[table], after) {
						t.Fatalf("existing business data changed in %s", table)
					}
				}
				assertCanvasCollaborationSchema(t, db)
				var tasks []model.Task
				if err := db.Find(&tasks).Error; err != nil {
					t.Fatal(err)
				}
				for _, task := range tasks {
					wantReady := task.ID == "existing-execution" || task.ID == "completed-execution"
					if task.AgentExecutionReady != wantReady {
						t.Fatalf("incorrect execution marker: %s = %v, want %v", task.ID, task.AgentExecutionReady, wantReady)
					}
				}
				status, err := ReadSchemaStatus(db)
				if err != nil || !status.Ready || status.Current != expected || status.Expected != expected || status.Lineage != wantLineage {
					t.Fatalf("unexpected upgraded status: %+v %v", status, err)
				}
			}
			// The collaboration migration is the first unpublished one; later
			// upstream migrations (v1.6.9 agent memory) may follow it.
			var appended schemaMigration
			if err := db.First(&appended, "version = ?", boundary+1).Error; err != nil {
				t.Fatal(err)
			}
			if appended.Name != "canvas_multi_session_sync" || appended.Checksum != "sha256:canvas-multi-session-sync-v57" {
				t.Fatalf("upstream migration identity changed: %+v", appended)
			}
		})
	}
}

func assertCanvasCollaborationSchema(t *testing.T, db *gorm.DB) {
	t.Helper()
	if !db.Migrator().HasTable(&model.CanvasEditLease{}) {
		t.Fatal("lease table missing")
	}
	for _, field := range []string{"UserID", "CanvasID", "NodeID", "SessionID", "Token", "ExpiresAt"} {
		if !db.Migrator().HasColumn(&model.CanvasEditLease{}, field) {
			t.Fatalf("missing edit lease field %s", field)
		}
	}
	if !db.Migrator().HasColumn(&model.Task{}, "AgentExecutionReady") {
		t.Fatal("task execution readiness field missing")
	}
	for table, index := range map[string]string{
		"tasks":                  "idx_tasks_canvas_agent_reservation",
		"cloud_agent_executions": "idx_cloud_agent_canvas_active",
		"canvas_edit_leases":     "idx_canvas_edit_leases_expires_at",
	} {
		if !db.Migrator().HasIndex(table, index) {
			t.Fatalf("missing index %s", index)
		}
	}
	now := time.Now().UTC()
	task := model.Task{ID: "new-reservation", UserID: "owner", Operation: "cloud_agent", Status: "queued", CreatedAt: now, UpdatedAt: now}
	if err := db.Omit("AgentExecutionReady").Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	var ready bool
	if err := db.Model(&model.Task{}).Select("agent_execution_ready").Where("id = ?", task.ID).Scan(&ready).Error; err != nil {
		t.Fatal(err)
	}
	if ready {
		t.Fatal("new reservations must default to not ready")
	}
	if err := db.Delete(&task).Error; err != nil {
		t.Fatal(err)
	}
	status, err := ReadSchemaStatus(db)
	if err != nil {
		t.Fatal(err)
	}
	// The same helper runs on the fused and the legacy mirror lineage, which
	// publish different version numbers for the same migration set.
	wantVersion := CurrentSchemaVersion
	if status.Lineage == MirrorSchemaLineage {
		wantVersion = MirrorSchemaVersion
	}
	if !status.Ready || status.Current != wantVersion {
		t.Fatalf("unexpected schema status: %+v %v", status, err)
	}
}
