package main

import (
	"fmt"
	"log"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

type tableMigration struct {
	name string
	run  func(source *gorm.DB, target *gorm.DB, copyRows bool) (int, error)
}

func main() {
	sourcePath := strings.TrimSpace(os.Getenv("SQLITE_SOURCE_PATH"))
	targetDSN := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if sourcePath == "" || targetDSN == "" {
		log.Fatal("必须配置 SQLITE_SOURCE_PATH 和 DATABASE_URL")
	}
	if _, err := os.Stat(sourcePath); err != nil {
		log.Fatalf("读取 SQLite 源文件失败：%v", err)
	}

	source, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:" + sourcePath + "?mode=ro&_busy_timeout=5000"})
	if err != nil {
		log.Fatalf("连接 SQLite 失败：%v", err)
	}
	target, err := database.Open(database.Config{Driver: "postgres", DSN: targetDSN})
	if err != nil {
		log.Fatalf("连接 PostgreSQL 失败：%v", err)
	}
	if err := verifySQLite(source); err != nil {
		log.Fatalf("SQLite 完整性检查失败：%v", err)
	}
	if err := verifyMigrationCoverage(source); err != nil {
		log.Fatalf("迁移表清单检查失败：%v", err)
	}
	source = source.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	target = target.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})

	// PostgreSQL 的 DDL 参与事务；任一表复制或核对失败都会回滚整个新库结构。
	if err := target.Transaction(func(tx *gorm.DB) error {
		tableNames, err := publicTableNames(tx)
		if err != nil {
			return err
		}
		copyRows := len(tableNames) == 0
		if copyRows {
			if err := prepareEmptyTarget(tx); err != nil {
				return err
			}
		} else {
			if err := validateTargetTableNames(tableNames); err != nil {
				return err
			}
			if err := database.RequireSchemaVersion(tx); err != nil {
				return fmt.Errorf("核对目标库迁移账本：%w", err)
			}
		}

		total := 0
		for _, migration := range migrations() {
			count, err := migration.run(source, tx, copyRows)
			if err != nil {
				return fmt.Errorf("迁移表 %s：%w", migration.name, err)
			}
			total += count
			log.Printf("已迁移并核对 %s：%d 行", migration.name, count)
		}
		if copyRows {
			log.Printf("全量迁移核对完成：%d 张表，%d 行", len(migrations()), total)
		} else {
			log.Printf("目标库已有完整迁移结果，未重复写入：%d 张表，%d 行", len(migrations()), total)
		}
		if err := database.ReconcilePrefixedIDSequences(tx); err != nil {
			return fmt.Errorf("校准可读 ID 序列：%w", err)
		}
		return nil
	}); err != nil {
		log.Fatal(err)
	}
}

func prepareEmptyTarget(tx *gorm.DB) error {
	if err := database.MigrateSchema(tx); err != nil {
		return fmt.Errorf("创建目标表结构：%w", err)
	}
	// Migrations populate these tables; the source owns their actual values and omissions.
	for _, seeded := range []any{&model.IDSequence{}, &model.MCPServerTemplate{}, &model.SkillCurationSetting{}, &model.SkillCurationRoot{}, &model.DouyinSetting{}} {
		if err := tx.Where("1 = 1").Delete(seeded).Error; err != nil {
			return fmt.Errorf("清空新库预置数据 %T：%w", seeded, err)
		}
	}
	return nil
}

func verifySQLite(db *gorm.DB) error {
	var result string
	if err := db.Raw("PRAGMA quick_check").Scan(&result).Error; err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("quick_check 返回 %q", result)
	}
	return nil
}

func publicTableNames(db *gorm.DB) ([]string, error) {
	var names []string
	err := db.Raw(`
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		ORDER BY table_name
	`).Scan(&names).Error
	return names, err
}

// validateTargetTableNames compares the existing PostgreSQL schema against the
// same business-table list used by Models() and migrations().
// Both migration ledgers are created by database.MigrateSchema and are
// intentionally excluded from the business row-copy list.
func validateTargetTableNames(actual []string) error {
	expected := make(map[string]struct{}, len(migrations()))
	for _, migration := range migrations() {
		expected[migration.name] = struct{}{}
	}

	actualSet := make(map[string]struct{}, len(actual))
	for _, name := range actual {
		actualSet[name] = struct{}{}
	}
	missing := make([]string, 0)
	for name := range expected {
		if _, ok := actualSet[name]; !ok {
			missing = append(missing, name)
		}
	}
	extra := make([]string, 0)
	for name := range actualSet {
		if name == "schema_migrations" || name == "yingce_schema_migrations" {
			continue
		}
		if _, ok := expected[name]; !ok {
			extra = append(extra, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		return fmt.Errorf("PostgreSQL public schema 与当前模型清单不一致，缺少表：%s，额外表：%s；拒绝覆盖或补写", strings.Join(missing, ", "), strings.Join(extra, ", "))
	}
	return nil
}

func migrateTable[T any](name string) tableMigration {
	return tableMigration{
		name: name,
		run: func(source *gorm.DB, target *gorm.DB, copyRows bool) (int, error) {
			statement := &gorm.Statement{DB: source}
			if err := statement.Parse(new(T)); err != nil {
				return 0, err
			}
			return copyStoredRows(statement.Schema, source, target, copyRows)
		},
	}
}

// Read SQL values, not model structs: a Go string or bool cannot distinguish
// NULL from its zero value, and Create on a model may apply defaults or hooks.
func copyStoredRows(table *schema.Schema, source, target *gorm.DB, copyRows bool) (int, error) {
	if len(table.PrimaryFields) == 0 {
		return 0, fmt.Errorf("表 %s 必须有主键", table.Table)
	}
	fields := make([]*schema.Field, 0, len(table.DBNames))
	for _, name := range table.DBNames {
		field := table.FieldsByDBName[name]
		if !field.IgnoreMigration && field.Readable && field.Creatable {
			fields = append(fields, field)
		}
	}
	want, err := readStoredRows(source, table, fields)
	if err != nil {
		return 0, err
	}
	if copyRows && len(want) != 0 {
		if err := target.Table(table.Table).CreateInBatches(&want, 100).Error; err != nil {
			return 0, err
		}
	}
	got, err := readStoredRows(target, table, fields)
	if err != nil {
		return 0, err
	}
	if len(want) != len(got) {
		return 0, fmt.Errorf("源数据与目标数据行数不一致：%d / %d", len(want), len(got))
	}
	for i := range want {
		for _, f := range fields {
			left, right := want[i][f.DBName], got[i][f.DBName]
			if reflect.DeepEqual(left, right) {
				continue
			}
			// JSONB stores a value, not the source spelling. Let PostgreSQL compare
			// keys and numbers exactly (including values beyond float64 precision).
			if f.DataType == "jsonb" && target.Dialector.Name() == "postgres" && left != nil && right != nil {
				var equal bool
				if err := target.Raw("SELECT CAST(? AS jsonb) = CAST(? AS jsonb)", left, right).Scan(&equal).Error; err != nil {
					return 0, err
				}
				if equal {
					continue
				}
			}
			return 0, fmt.Errorf("源数据与目标数据逐字段核对不一致：第 %d 行，列 %s", i+1, f.DBName)
		}
	}
	return len(want), nil
}

func readStoredRows(db *gorm.DB, table *schema.Schema, fields []*schema.Field) ([]map[string]any, error) {
	columns := make([]string, 0, len(fields))
	for _, f := range fields {
		columns = append(columns, db.Statement.Quote(f.DBName))
	}
	query := db.Table(table.Table).Select(strings.Join(columns, ", "))
	for _, f := range table.PrimaryFields {
		order := db.Statement.Quote(f.DBName)
		if f.DataType == schema.String {
			// Match SQLite's byte-wise ordering in a locale-aware PostgreSQL database.
			if db.Dialector.Name() == "postgres" {
				order += ` COLLATE "C"`
			} else {
				order += " COLLATE BINARY"
			}
		}
		query = query.Order(order)
	}
	rows, err := query.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values, dest := make([]any, len(fields)), make([]any, len(fields))
	for i := range values {
		dest[i] = &values[i]
	}
	var result []map[string]any
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(fields))
		for i, f := range fields {
			v := values[i]
			switch value := v.(type) {
			case int64:
				if f.DataType == schema.Bool {
					if value != 0 && value != 1 {
						return nil, fmt.Errorf("表 %s 第 %d 行列 %s 的布尔值无效", table.Table, len(result)+1, f.DBName)
					}
					v = value == 1
				}
			case []byte:
				if f.DataType == "jsonb" {
					v = string(value)
				}
			case time.Time:
				v = value.UTC().Truncate(time.Microsecond)
			case string:
				if limit, ok := explicitStringSize(f); ok && f.Serializer == nil {
					if actual := utf8.RuneCountInString(value); actual > limit {
						return nil, fmt.Errorf("表 %s 第 %d 行列 %s 长度 %d，超过 size:%d", table.Table, len(result)+1, f.DBName, actual, limit)
					}
				}
			}
			row[f.DBName] = v
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func explicitStringSize(field *schema.Field) (int, bool) {
	// This adapter keeps the validation logic independent from GORM's inferred
	// default size (often 255). Only an explicit size:N tag is a PostgreSQL
	// contract we can prove from the model.
	sizeText, ok := field.TagSettings["SIZE"]
	if !ok || strings.TrimSpace(sizeText) == "" {
		return 0, false
	}
	if strings.EqualFold(strings.TrimSpace(field.TagSettings["TYPE"]), "text") {
		return 0, false
	}
	if field.IndirectFieldType.Kind() != reflect.String {
		return 0, false
	}
	limit, err := strconv.Atoi(sizeText)
	if err != nil || limit < 0 {
		return 0, false
	}
	return limit, true
}

func verifyMigrationCoverage(db *gorm.DB) error {
	expected := make(map[string]struct{}, len(database.Models()))
	for _, value := range database.Models() {
		statement := &gorm.Statement{DB: db}
		if err := statement.Parse(value); err != nil {
			return err
		}
		expected[statement.Schema.Table] = struct{}{}
	}
	for _, migration := range migrations() {
		if _, exists := expected[migration.name]; !exists {
			return fmt.Errorf("迁移清单包含未知表 %s", migration.name)
		}
		delete(expected, migration.name)
	}
	if len(expected) > 0 {
		missing := make([]string, 0, len(expected))
		for name := range expected {
			missing = append(missing, name)
		}
		return fmt.Errorf("迁移清单缺少表：%s", strings.Join(missing, ", "))
	}
	return nil
}

func migrations() []tableMigration {
	return []tableMigration{
		migrateTable[model.Tool]("tools"),
		migrateTable[model.ToolFavorite]("tool_favorites"),
		migrateTable[model.User]("users"),
		migrateTable[model.Team]("teams"),
		migrateTable[model.TeamMembership]("team_memberships"),
		migrateTable[model.TeamInvitation]("team_invitations"),
		migrateTable[model.CreditTransfer]("credit_transfers"),
		migrateTable[model.UserGroup]("user_groups"),
		migrateTable[model.UserGroupChannel]("user_group_channels"),
		migrateTable[model.UserAvatar]("user_avatars"),
		migrateTable[model.UserFeedback]("user_feedbacks"),
		migrateTable[model.DramaProduction]("drama_productions"),
		migrateTable[model.DramaSettingsPreset]("drama_settings_presets"),
		migrateTable[model.DramaCast]("drama_casts"),
		migrateTable[model.DramaEpisode]("drama_episodes"),
		migrateTable[model.DramaShot]("drama_shots"),
		migrateTable[model.DramaTake]("drama_takes"),
		migrateTable[model.DramaSegment]("drama_segments"),
		migrateTable[model.DramaJob]("drama_jobs"),
		migrateTable[model.AuthSession]("auth_sessions"),
		migrateTable[model.LoginLog]("login_logs"),
		migrateTable[model.UserIdentity]("user_identities"),
		migrateTable[model.OAuthState]("o_auth_states"),
		migrateTable[model.EmailVerificationCode]("email_verification_codes"),
		migrateTable[model.EmailLog]("email_logs"),
		migrateTable[model.UserNotificationSetting]("user_notification_settings"),
		migrateTable[model.AuthVerification]("auth_verifications"),
		migrateTable[model.NotificationQuota]("notification_quota"),
		migrateTable[model.SMSChannel]("sms_channels"),
		migrateTable[model.SMSRecord]("sms_records"),
		migrateTable[model.ChannelWebsite]("channel_websites"),
		migrateTable[model.ModelChannel]("model_channels"),
		migrateTable[model.ChannelModel]("channel_models"),
		migrateTable[model.ChannelModelPriceTier]("channel_model_price_tiers"),
		migrateTable[model.ChannelCatalogSnapshot]("channel_catalog_snapshots"),
		migrateTable[model.ChannelProtocolSelection]("channel_protocol_selections"),
		migrateTable[model.IDSequence]("id_sequences"),
		migrateTable[model.LogicalModel]("logical_models"),
		migrateTable[model.LogicalModelRevision]("logical_model_revisions"),
		migrateTable[model.LogicalModelRoute]("logical_model_routes"),
		migrateTable[model.RouteAttempt]("route_attempts"),
		migrateTable[model.ApiCallLog]("api_call_logs"),
		migrateTable[model.SiteTrafficEvent]("site_traffic_events"),
		migrateTable[model.MCPServerTemplate]("mcp_server_templates"),
		migrateTable[model.MCPConnection]("mcp_connections"),
		migrateTable[model.MCPConnectionGrant]("mcp_connection_grants"),
		migrateTable[model.MCPToolExecution]("mcp_tool_executions"),
		migrateTable[model.MCPStorageUsage]("mcp_storage_usages"),
		migrateTable[model.ModelPricing]("model_pricings"),
		migrateTable[model.CreditAccount]("credit_accounts"),
		migrateTable[model.CreditLedgerEntry]("credit_ledger_entries"),
		migrateTable[model.CreditExpiringGrant]("credit_expiring_grants"),
		migrateTable[model.BillingOrder]("billing_orders"),
		migrateTable[model.TopupProduct]("topup_products"),
		migrateTable[model.PaymentProviderConfig]("payment_provider_configs"),
		migrateTable[model.PaymentOrder]("payment_orders"),
		migrateTable[model.PaymentNotification]("payment_notifications"),
		migrateTable[model.PaymentReconciliationRun]("payment_reconciliation_runs"),
		migrateTable[model.PaymentReconciliationItem]("payment_reconciliation_items"),
		migrateTable[model.SubscriptionPlan]("subscription_plans"),
		migrateTable[model.SubscriptionPlanSpec]("subscription_plan_specs"),
		migrateTable[model.UserSubscription]("user_subscriptions"),
		migrateTable[model.SubscriptionQuotaGrant]("subscription_quota_grants"),
		migrateTable[model.SubscriptionQuotaAllocation]("subscription_quota_allocations"),
		migrateTable[model.InviteRecord]("invite_records"),
		migrateTable[model.RewardAccount]("reward_accounts"),
		migrateTable[model.InviteRewardRecord]("invite_reward_records"),
		migrateTable[model.WithdrawRequest]("withdraw_requests"),
		migrateTable[model.WithdrawAccount]("withdraw_accounts"),
		migrateTable[model.TransferRecord]("transfer_records"),
		migrateTable[model.UserStorageGrant]("user_storage_grants"),
		migrateTable[model.UserStorageState]("user_storage_states"),
		migrateTable[model.RedeemBatch]("redeem_batches"),
		migrateTable[model.RedeemCode]("redeem_codes"),
		migrateTable[model.AdminAuditEvent]("admin_audit_events"),
		migrateTable[model.UserDailyActivity]("user_daily_activities"),
		migrateTable[model.SystemSetting]("system_settings"),
		migrateTable[model.DatabaseBackup]("database_backups"),
		migrateTable[model.PluginPlatformState]("plugin_platform_states"),
		migrateTable[model.UserPluginState]("user_plugin_states"),
		migrateTable[model.ArkPrivateAssetBinding]("ark_private_asset_bindings"),
		migrateTable[model.ArkPortraitSession]("ark_portrait_sessions"),
		migrateTable[model.ArkPortraitGroup]("ark_portrait_groups"),
		migrateTable[model.ArkPortraitAsset]("ark_portrait_assets"),
		migrateTable[model.ArkPortraitGroupGrant]("ark_portrait_group_grants"),
		migrateTable[model.UserOSSSetting]("user_oss_settings"),
		migrateTable[model.StorageLocation]("storage_locations"),
		migrateTable[model.UserDailyUploadUsage]("user_daily_upload_usages"),
		migrateTable[model.UploadReservation]("upload_reservations"),
		migrateTable[model.Skill]("skills"),
		migrateTable[model.SkillLibraryCategory]("skill_library_categories"),
		migrateTable[model.SkillCurationSetting]("skill_curation_settings"),
		migrateTable[model.SkillCurationRoot]("skill_curation_roots"),
		migrateTable[model.SkillCurationCategory]("skill_curation_categories"),
		migrateTable[model.SkillCurationRootAssignment]("skill_curation_root_assignments"),
		migrateTable[model.SkillCurationAssignment]("skill_curation_assignments"),
		migrateTable[model.SkillVersion]("skill_versions"),
		migrateTable[model.SkillFile]("skill_files"),
		migrateTable[model.UserSkillState]("user_skill_states"),
		migrateTable[model.BuiltinSkillTombstone]("builtin_skill_tombstones"),
		migrateTable[model.ResourceObject]("resource_objects"),
		migrateTable[model.Resource]("resources"),
		migrateTable[model.ResourceObjectPin]("resource_object_pins"),
		migrateTable[model.TeamAssetPublication]("team_asset_publications"),
		migrateTable[model.ResourceDeletionJob]("resource_deletion_jobs"),
		migrateTable[model.ResourceOffloadJob]("resource_offload_jobs"),
		migrateTable[model.AnnouncementImageDraft]("announcement_image_drafts"),
		migrateTable[model.Asset]("assets"),
		migrateTable[model.AssetFolder]("asset_folders"),
		migrateTable[model.ProjectAssetLink]("project_asset_links"),
		migrateTable[model.ProjectAssetFolder]("project_asset_folders"),
		migrateTable[model.ProjectAssetCandidate]("project_asset_candidates"),
		migrateTable[model.AssetVersion]("asset_versions"),
		migrateTable[model.AssetRepresentation]("asset_representations"),
		migrateTable[model.VoiceProfile]("voice_profiles"),
		migrateTable[model.CharacterVoiceBinding]("character_voice_bindings"),
		migrateTable[model.Project]("projects"),
		migrateTable[model.StyleProfile]("style_profiles"),
		migrateTable[model.EcommerceProject]("ecommerce_projects"),
		migrateTable[model.EcommerceRound]("ecommerce_rounds"),
		migrateTable[model.EcommerceKnowledgeSource]("ecommerce_knowledge_sources"),
		migrateTable[model.EcommerceKnowledgeEntry]("ecommerce_knowledge_entries"),
		migrateTable[model.EcommerceCreativeRecommendation]("ecommerce_creative_recommendations"),
		migrateTable[model.EcommerceAgentAnalysis]("ecommerce_agent_analyses"),
		migrateTable[model.EcommerceAgentRun]("ecommerce_agent_runs"),
		migrateTable[model.EcommerceAgentPage]("ecommerce_agent_pages"),
		migrateTable[model.EcommerceAgentCanvasVersion]("ecommerce_agent_canvas_versions"),
		migrateTable[model.ProjectUnit]("project_units"),
		migrateTable[model.CanvasUnitLink]("canvas_unit_links"),
		migrateTable[model.Shot]("shots"),
		migrateTable[model.ShotRevision]("shot_revisions"),
		migrateTable[model.ShotArtifact]("shot_artifacts"),
		migrateTable[model.ShotAssetReference]("shot_asset_references"),
		migrateTable[model.WorkflowTemplateVersion]("workflow_template_versions"),
		migrateTable[model.WorkflowInstance]("workflow_instances"),
		migrateTable[model.WorkflowStepInstance]("workflow_step_instances"),
		migrateTable[model.WorkflowStepTask]("workflow_step_tasks"),
		migrateTable[model.ProductionTaskLink]("production_task_links"),
		migrateTable[model.CanvasProject]("canvas_projects"),
		migrateTable[model.CanvasMutationReceipt]("canvas_mutation_receipts"),
		migrateTable[model.CanvasEditLease]("canvas_edit_leases"),
		migrateTable[model.CanvasSnapshot]("canvas_snapshots"),
		migrateTable[model.CanvasSnapshotResource]("canvas_snapshot_resources"),
		migrateTable[model.CanvasShare]("canvas_shares"),
		migrateTable[model.DiscoverCanvas]("discover_canvases"),
		migrateTable[model.DiscoverCanvasLike]("discover_canvas_likes"),
		migrateTable[model.DiscoverCanvasClone]("discover_canvas_clones"),
		migrateTable[model.CanvasTransferExport]("canvas_transfer_exports"),
		migrateTable[model.CanvasTransferImport]("canvas_transfer_imports"),
		migrateTable[model.DouyinSetting]("douyin_settings"),
		migrateTable[model.DouyinVideo]("douyin_videos"),
		migrateTable[model.DouyinPoint]("douyin_points"),
		migrateTable[model.DouyinCall]("douyin_calls"),
		migrateTable[model.DouyinTrend]("douyin_trends"),
		migrateTable[model.PromptTemplate]("prompt_templates"),
		migrateTable[model.UserPromptCustomization]("user_prompt_customizations"),
		migrateTable[model.Announcement]("announcements"),
		migrateTable[model.UserAnnouncementRead]("user_announcement_reads"),
		migrateTable[model.BannerAnnouncement]("banner_announcements"),
		migrateTable[model.CreationRun]("creation_runs"),
		migrateTable[model.CreationSubmission]("creation_submissions"),
		migrateTable[model.CreationConversation]("creation_conversations"),
		migrateTable[model.CreationConversationMessage]("creation_conversation_messages"),
		migrateTable[model.CreationConversationResource]("creation_conversation_resources"),
		migrateTable[model.Task]("tasks"),
		migrateTable[model.TaskResourceReference]("task_resource_references"),
		migrateTable[model.WorkbenchTool]("workbench_tools"),
		migrateTable[model.WorkbenchPreset]("workbench_presets"),
		migrateTable[model.InspirationFeedEntry]("inspiration_feed_entries"),
		migrateTable[model.PlazaCandidate]("plaza_candidates"),
		migrateTable[model.PlazaWork]("plaza_works"),
		migrateTable[model.PlazaWorkResource]("plaza_work_resources"),
		migrateTable[model.PlazaCanvasOrigin]("plaza_canvas_origins"),
		migrateTable[model.ShopWorkflowSubmission]("shop_workflow_submissions"),
		migrateTable[model.ShopClipProject]("shop_clip_projects"),
		migrateTable[model.ShopClipResource]("shop_clip_resources"),
		migrateTable[model.ShopClipAttempt]("shop_clip_attempts"),
		migrateTable[model.CanvasTemplate]("canvas_templates"),
		migrateTable[model.CanvasTemplateResource]("canvas_template_resources"),
		migrateTable[model.CanvasTemplateLike]("canvas_template_likes"),
		migrateTable[model.CanvasTemplateReport]("canvas_template_reports"),
		migrateTable[model.UserFollow]("user_follows"),
		migrateTable[model.VideoReplicationProject]("video_replication_projects"),
		migrateTable[model.VideoReplicationAsset]("video_replication_assets"),
		migrateTable[model.VideoReplicationShotRun]("video_replication_shot_runs"),
		migrateTable[model.VideoReplicationOutput]("video_replication_outputs"),
		migrateTable[model.PoseLibrarySource]("pose_library_sources"),
		migrateTable[model.PoseLibraryItem]("pose_library_items"),
		migrateTable[model.CloudAgentExecution]("cloud_agent_executions"),
		migrateTable[model.CloudAgentHistoryArchive]("cloud_agent_history_archives"),
		migrateTable[model.CloudAgentEventRecord]("cloud_agent_event_records"),
		migrateTable[model.CloudAgentMessageRecord]("cloud_agent_message_records"),
		migrateTable[model.CloudAgentCanvasMutation]("cloud_agent_canvas_mutations"),
		migrateTable[model.CloudAgentResourceLease]("cloud_agent_resource_leases"),
		migrateTable[model.CloudAgentPiSession]("cloud_agent_pi_sessions"),
		migrateTable[model.CloudAgentGeminiCache]("cloud_agent_gemini_caches"),
		migrateTable[model.AgentProfile]("agent_profiles"),
		migrateTable[model.AgentLesson]("agent_lessons"),
		migrateTable[model.AgentMemorySetting]("agent_memory_settings"),
		migrateTable[model.AgentMemoryProposal]("agent_memory_proposals"),
		migrateTable[model.AgentMemoryRevision]("agent_memory_revisions"),
		migrateTable[model.AgentMemoryDocument]("agent_memory_documents"),
		migrateTable[model.AgentMemoryDocumentRevision]("agent_memory_document_revisions"),
		migrateTable[model.AgentStorageUsage]("agent_storage_usages"),
		migrateTable[model.TaskTextDelta]("task_text_delta"),
		migrateTable[model.TaskLog]("task_logs"),
		migrateTable[model.Result]("results"),
		migrateTable[model.ReferralProfile]("referral_profiles"),
		migrateTable[model.ReferralBinding]("referral_bindings"),
		migrateTable[model.ReferralCommission]("referral_commissions"),
		migrateTable[model.OfficialAsset]("official_assets"),
		migrateTable[model.OfficialAssetImport]("official_asset_imports"),
		migrateTable[model.OfficialAssetRecommendation]("official_asset_recommendations"),
	}
}
