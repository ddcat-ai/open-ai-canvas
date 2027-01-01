package main

import (
	"context"
	"errors"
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
			if err := database.MigrateSchema(tx); err != nil {
				return fmt.Errorf("创建目标表结构：%w", err)
			}
		} else if err := validateTargetTableNames(tableNames); err != nil {
			return err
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
// schema_migrations is created by database.MigrateSchema and is intentionally
// not part of the row-copy list, so it is allowed as the only system table.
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
		if name == "schema_migrations" || name == "yingce_schema_migrations" || name == "yingxi_promotion_schema_migrations" {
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

// migrationBatchSize 控制每次从源/目标读取的行数：大表按主键分页迁移，内存不随
// 行数增长。测试可调小它来覆盖多页与游标边界。
var migrationBatchSize = 1000

func migrateTable[T any](name string) tableMigration {
	return tableMigration{
		name: name,
		run: func(source *gorm.DB, target *gorm.DB, copyRows bool) (int, error) {
			fields, primaryKey, err := primaryKeySchema[T](source)
			if err != nil {
				return 0, err
			}
			if copyRows {
				if err := copyMigrationRows[T](source, target, name, primaryKey, fields); err != nil {
					return 0, err
				}
			}
			return verifyMigrationRows[T](source, target, primaryKey, fields)
		},
	}
}

// readMigrationPage 按主键游标读取一批数据。复合主键用行值比较，避免 OFFSET
// 分页在大表上的平方级成本。
func readMigrationPage[T any](db *gorm.DB, primaryKey string, fields []*schema.Field, cursor []any, limit int) ([]T, []any, error) {
	query := db.Order(primaryKey).Limit(limit)
	if len(cursor) > 0 {
		if len(cursor) == 1 {
			query = query.Where(primaryKey+" > ?", cursor[0])
		} else {
			placeholders := make([]string, len(cursor))
			for index := range placeholders {
				placeholders[index] = "?"
			}
			query = query.Where("("+primaryKey+") > ("+strings.Join(placeholders, ", ")+")", cursor...)
		}
	}
	var rows []T
	if err := query.Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return rows, nil, nil
	}
	last := reflect.ValueOf(rows[len(rows)-1])
	next := make([]any, len(fields))
	for index, field := range fields {
		value, _ := field.ValueOf(context.Background(), last)
		next[index] = value
	}
	return rows, next, nil
}

func copyMigrationRows[T any](source, target *gorm.DB, tableName, primaryKey string, fields []*schema.Field) error {
	var cursor []any
	for {
		rows, next, err := readMigrationPage[T](source, primaryKey, fields, cursor, migrationBatchSize)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if err := validateExplicitStringLengths(source, tableName, rows); err != nil {
			return err
		}
		if err := target.CreateInBatches(&rows, 100).Error; err != nil {
			return err
		}
		if len(rows) < migrationBatchSize {
			return nil
		}
		cursor = next
	}
}

func verifyMigrationRows[T any](source, target *gorm.DB, primaryKey string, fields []*schema.Field) (int, error) {
	total := 0
	var cursor []any
	for {
		sourceRows, next, err := readMigrationPage[T](source, primaryKey, fields, cursor, migrationBatchSize)
		if err != nil {
			return 0, err
		}
		targetRows, _, err := readMigrationPage[T](target, primaryKey, fields, cursor, migrationBatchSize)
		if err != nil {
			return 0, err
		}
		if !equivalent(reflect.ValueOf(sourceRows), reflect.ValueOf(targetRows)) {
			return 0, errors.New("源数据与目标数据逐字段核对不一致")
		}
		total += len(sourceRows)
		if len(sourceRows) < migrationBatchSize {
			return total, nil
		}
		cursor = next
	}
}

// validateExplicitStringLengths catches values that SQLite accepts but
// PostgreSQL would reject for a GORM size:N column. SQLite does not enforce
// VARCHAR(N), so this check must happen before the first target insert.
func validateExplicitStringLengths[T any](db *gorm.DB, tableName string, rows []T) error {
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(new(T)); err != nil {
		return err
	}
	if statement.Schema == nil {
		return fmt.Errorf("表 %s 缺少 GORM schema", tableName)
	}

	for rowIndex := range rows {
		rowValue := reflect.ValueOf(rows[rowIndex])
		key := primaryKeyValue(statement.Schema.PrimaryFields, rowValue)
		for _, field := range statement.Schema.Fields {
			limit, ok := explicitStringSize(field)
			if !ok || field.Serializer != nil || !field.Creatable || !field.Readable {
				continue
			}
			value, zero := field.ValueOf(context.Background(), rowValue)
			if zero {
				continue
			}
			text, ok := stringValue(value)
			if !ok {
				continue
			}
			actual := utf8.RuneCountInString(text)
			if actual <= limit {
				continue
			}
			return fmt.Errorf("表 %s 第 %d 行（主键 %s）列 %s 长度 %d，超过 size:%d", tableName, rowIndex+1, key, field.DBName, actual, limit)
		}
	}
	return nil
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

func stringValue(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.String {
		return "", false
	}
	return rv.String(), true
}

func primaryKeyValue(fields []*schema.Field, rowValue reflect.Value) string {
	if len(fields) == 0 {
		return "<无主键>"
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		value, zero := field.ValueOf(context.Background(), rowValue)
		if zero || value == nil {
			parts = append(parts, field.DBName+"=<空>")
			continue
		}
		if text, ok := stringValue(value); ok {
			parts = append(parts, field.DBName+"="+text)
			continue
		}
		parts = append(parts, field.DBName+"="+fmt.Sprint(value))
	}
	return strings.Join(parts, ",")
}

func primaryKeySchema[T any](db *gorm.DB) ([]*schema.Field, string, error) {
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(new(T)); err != nil {
		return nil, "", err
	}
	if len(statement.Schema.PrimaryFields) == 0 {
		return nil, "", fmt.Errorf("表 %s 必须有主键", statement.Schema.Table)
	}
	fields := statement.Schema.PrimaryFields
	columns := make([]string, 0, len(fields))
	for _, field := range fields {
		columns = append(columns, field.DBName)
	}
	return fields, strings.Join(columns, ", "), nil
}

var timeType = reflect.TypeOf(time.Time{})

func equivalent(left reflect.Value, right reflect.Value) bool {
	if !left.IsValid() || !right.IsValid() {
		return left.IsValid() == right.IsValid()
	}
	if left.Type() != right.Type() {
		return false
	}
	if left.Type() == timeType {
		leftTime := left.Interface().(time.Time).Truncate(time.Microsecond)
		rightTime := right.Interface().(time.Time).Truncate(time.Microsecond)
		return leftTime.Equal(rightTime)
	}
	switch left.Kind() {
	case reflect.Pointer, reflect.Interface:
		if left.IsNil() || right.IsNil() {
			return left.IsNil() == right.IsNil()
		}
		return equivalent(left.Elem(), right.Elem())
	case reflect.Slice, reflect.Array:
		if left.Len() != right.Len() {
			return false
		}
		for index := 0; index < left.Len(); index++ {
			if !equivalent(left.Index(index), right.Index(index)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for index := 0; index < left.NumField(); index++ {
			field := left.Type().Field(index)
			if field.Tag.Get("gorm") == "-" || strings.Contains(field.Tag.Get("gorm"), "->") {
				continue
			}
			if !equivalent(left.Field(index), right.Field(index)) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(left.Interface(), right.Interface())
	}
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
		migrateTable[model.UserAppearance]("user_appearances"),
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
		migrateTable[model.ReferralProfile]("referral_profiles"),
		migrateTable[model.ReferralBinding]("referral_bindings"),
		migrateTable[model.ReferralCommission]("referral_commissions"),
		migrateTable[model.BillingOrder]("billing_orders"),
		migrateTable[model.MediaParseLog]("media_parse_logs"),
		migrateTable[model.TopupProduct]("topup_products"),
		migrateTable[model.PaymentProviderConfig]("payment_provider_configs"),
		migrateTable[model.PaymentOrder]("payment_orders"),
		migrateTable[model.PaymentNotification]("payment_notifications"),
		migrateTable[model.PaymentReconciliationRun]("payment_reconciliation_runs"),
		migrateTable[model.PaymentReconciliationItem]("payment_reconciliation_items"),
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
		migrateTable[model.UploadStorageLock]("upload_storage_locks"),
		migrateTable[model.Skill]("skills"),
		migrateTable[model.SkillLibraryCategory]("skill_library_categories"),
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
		migrateTable[model.VoiceProviderBinding]("voice_provider_bindings"),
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
		migrateTable[model.BridgeDevice]("bridge_devices"),
		migrateTable[model.BridgePairingSession]("bridge_pairing_sessions"),
		migrateTable[model.BridgeCapabilitySnapshot]("bridge_capability_snapshots"),
		migrateTable[model.BridgeJob]("bridge_jobs"),
		migrateTable[model.BridgeJobAttempt]("bridge_job_attempts"),
		migrateTable[model.BridgeControlOutbox]("bridge_control_outboxes"),
		migrateTable[model.BridgeJobEvent]("bridge_job_events"),
		migrateTable[model.BridgeArtifact]("bridge_artifacts"),
		migrateTable[model.BridgeSessionGrant]("bridge_session_grants"),
		migrateTable[model.TaskTextDelta]("task_text_delta"),
		migrateTable[model.TaskLog]("task_logs"),
		migrateTable[model.Result]("results"),
		migrateTable[model.PromotionPartner]("promotion_partners"),
		migrateTable[model.PromotionRate]("promotion_rates"),
		migrateTable[model.PromotionBinding]("promotion_bindings"),
		migrateTable[model.PromotionBindingHistory]("promotion_binding_histories"),
		migrateTable[model.PromotionAudit]("promotion_audits"),
		migrateTable[model.PromotionStatement]("promotion_statements"),
		migrateTable[model.PromotionSummary]("promotion_summaries"),
		migrateTable[model.PromotionRefund]("promotion_refunds"),
		migrateTable[model.PromotionProof]("promotion_proofs"),
		migrateTable[model.PromotionCapPolicy]("promotion_cap_policies"),
		migrateTable[model.PromotionPayoutAccount]("promotion_payout_accounts"),
		migrateTable[model.PromotionNoticeAcceptance]("promotion_notice_acceptances"),
		migrateTable[model.PromotionInvitation]("promotion_invitations"),
		migrateTable[model.PromotionRateChangeRequest]("promotion_rate_change_requests"),
		migrateTable[model.PromotionJob]("promotion_jobs"),
		migrateTable[model.PromotionDailyDiagnostic]("promotion_daily_diagnostics"),
	}
}
