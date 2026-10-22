package database

import (
	"encoding/json"
	"errors"
	"fmt"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const MirrorSchemaVersion int64 = 66
const MirrorSchemaLineage = "mirror-v2.6.0"
const mirrorCompatibilityMigrationVersion int64 = 62
const mirrorCompatibilityMigrationName = "mirror_legacy_compatibility"

// These are published identities from the schema-40 fork, not aliases for
// upstream migrations with the same version numbers.
var mirrorPublishedMigrations = []migration{
	{version: 33, name: "subscription_plans", checksum: "sha256:subscription-plans-v33"},
	{version: 34, name: "invite_rewards", checksum: "sha256:invite-rewards-v34-20260925"},
	{version: 35, name: "phone_auth_github_bind", checksum: "sha256:phone-auth-github-bind-v35-20260925"},
	{version: 36, name: "subscription_quota_caps", checksum: "sha256:subscription-quota-caps-v36-20260926"},
	{version: 37, name: "operations_analytics_indexes", checksum: "sha256:operations-analytics-indexes-v37-20260927"},
	{version: 38, name: "inspiration_publishing", checksum: "sha256:inspiration-publishing-v38-20260927"},
	{version: 39, name: "users_display_name_changed_at", checksum: "sha256:users-display-name-changed-at-v39-20260929"},
	{version: 40, name: "inspiration_review", checksum: "sha256:inspiration-review-v40-20260930"},
}

func mirrorMigrationPlan() []migration {
	plan := make([]migration, 0, MirrorSchemaVersion)
	for _, item := range schemaMigrations {
		if item.version <= 32 {
			plan = append(plan, item)
		}
	}
	plan = append(plan, mirrorPublishedMigrations...)
	nextVersion := int64(41)
	for _, item := range schemaMigrations {
		if item.version < 33 || item.version > 54 {
			continue
		}
		// Append the official operation to the fork's unused numbering range.
		// Its original name/checksum still identifies the upstream operation.
		item.version = nextVersion
		plan = append(plan, item)
		nextVersion++
	}
	plan = append(plan, migration{
		version: mirrorCompatibilityMigrationVersion, name: mirrorCompatibilityMigrationName,
		checksum: "sha256:mirror-legacy-compatibility-v62",
		apply:    migrateMirrorCompatibility,
	})
	nextVersion = mirrorCompatibilityMigrationVersion + 1
	for _, item := range schemaMigrations {
		// The fork's subscription and reward operations already ran in 33-40.
		if item.version < 58 {
			continue
		}
		item.version = nextVersion
		plan = append(plan, item)
		nextVersion++
	}
	return plan
}

func mirrorMigrationsForDatabase(db *gorm.DB) ([]migration, bool, error) {
	var records []schemaMigration
	if err := db.Order("version").Find(&records).Error; err != nil {
		return nil, false, fmt.Errorf("读取数据库迁移身份：%w", err)
	}
	legacy := false
	for _, applied := range records {
		for _, published := range mirrorPublishedMigrations {
			if applied.Version == published.version && (applied.Name == published.name || applied.Checksum == published.checksum) {
				legacy = true
			}
		}
	}
	if !legacy {
		return nil, false, nil
	}
	plan := mirrorMigrationPlan()
	// The only supported fork boundary is the complete published schema 40.
	// A partial, mixed or hand-edited ledger must never be "repaired" here.
	expected := make(map[int64]migration, len(plan))
	for _, item := range plan {
		expected[item.version] = item
	}
	applied := make(map[int64]schemaMigration, len(records))
	for _, record := range records {
		_, known := expected[record.Version]
		if !known {
			return nil, true, fmt.Errorf("二开数据库存在未知迁移 %d；拒绝升级", record.Version)
		}
		applied[record.Version] = record
	}
	if record, ok := applied[6]; ok && record.Name == "asset_library_folders" {
		expected[6] = migration{version: 6, name: "asset_library_folders", checksum: assetLibraryFoldersChecksum, apply: migrateSchemaV7}
		expected[7] = migration{version: 7, name: "resource_playback_variant", checksum: resourcePlaybackChecksum, apply: migrateSchemaV6}
		for index, item := range plan {
			if item.version == 6 || item.version == 7 {
				plan[index] = expected[item.version]
			}
		}
	}
	for _, record := range records {
		if err := validateMigrationRecord(record, expected[record.Version]); err != nil {
			return nil, true, err
		}
	}
	for version := int64(1); version <= 40; version++ {
		if _, ok := applied[version]; !ok {
			return nil, true, fmt.Errorf("二开数据库缺少已发布迁移 %d，要求完整 schema 40；拒绝升级", version)
		}
	}
	for version := int64(41); version <= int64(len(records)); version++ {
		if _, ok := applied[version]; !ok {
			return nil, true, fmt.Errorf("二开数据库后续迁移不连续，缺少 %d；拒绝升级", version)
		}
	}
	if err := validateMirrorPublishedStructure(db); err != nil {
		return nil, true, err
	}
	return plan, true, nil
}

func validateAppliedMigrationSubset(db *gorm.DB, plan []migration) error {
	expected := make(map[int64]migration, len(plan))
	for _, item := range plan {
		expected[item.version] = item
	}
	var records []schemaMigration
	if err := db.Order("version").Find(&records).Error; err != nil {
		return fmt.Errorf("检查数据库迁移账本：%w", err)
	}
	for _, record := range records {
		item, ok := expected[record.Version]
		if !ok {
			return fmt.Errorf("数据库存在未知迁移 %d；拒绝修改数据库", record.Version)
		}
		if err := validateMigrationRecord(record, item); err != nil {
			return err
		}
	}
	return nil
}

func validateMirrorPublishedStructure(db *gorm.DB) error {
	for _, table := range []string{
		"subscription_plans", "subscription_plan_specs", "user_subscriptions",
		"subscription_quota_grants", "subscription_quota_allocations",
		"invite_records", "reward_accounts", "invite_reward_records",
		"withdraw_requests", "withdraw_accounts", "transfer_records",
		"phone_verification_codes", "inspirations", "inspiration_resources",
		"inspiration_likes", "inspiration_imports", "inspiration_import_resources",
		"inspiration_drawings", "inspiration_publish_quota", "canvas_drawing_documents",
	} {
		if !db.Migrator().HasTable(table) {
			return fmt.Errorf("二开 schema 40 缺少表 %s；拒绝根据账本猜测结构", table)
		}
	}
	for _, item := range []struct{ table, column string }{
		{"users", "phone"}, {"users", "invite_code"}, {"users", "display_name_changed_at"},
		{"o_auth_states", "purpose"}, {"o_auth_states", "bind_user_id"},
		{"billing_orders", "plan_subscription_id"}, {"billing_orders", "plan_reserved_microcredits"}, {"billing_orders", "plan_consumed_microcredits"},
		{"canvas_projects", "linked_inspiration_id"}, {"canvas_projects", "linked_inspiration_revision"}, {"canvas_projects", "canvas_read_only"},
		{"inspirations", "review_status"}, {"inspirations", "review_note"}, {"inspirations", "reviewed_at"}, {"inspirations", "reviewed_by"},
	} {
		if !db.Migrator().HasColumn(item.table, item.column) {
			return fmt.Errorf("二开 schema 40 缺少字段 %s.%s；拒绝升级", item.table, item.column)
		}
	}
	return nil
}

func migrateMirrorCompatibility(tx *gorm.DB) error {
	// Baseline v1 is never replayed: it includes historical data rewrites and
	// drops. Add only missing current fields/tables; retain fork-only objects.
	for _, entity := range Models() {
		if !tx.Migrator().HasTable(entity) {
			if err := tx.AutoMigrate(entity); err != nil {
				return err
			}
			continue
		}
		statement := &gorm.Statement{DB: tx}
		if err := statement.Parse(entity); err != nil {
			return err
		}
		for _, field := range statement.Schema.Fields {
			if field.DBName != "" && !field.IgnoreMigration && !tx.Migrator().HasColumn(entity, field.DBName) {
				if err := tx.Migrator().AddColumn(entity, field.Name); err != nil {
					return fmt.Errorf("补齐二开兼容字段 %s.%s：%w", statement.Schema.Table, field.DBName, err)
				}
			}
		}
		for _, index := range statement.Schema.ParseIndexes() {
			if !tx.Migrator().HasIndex(entity, index.Name) {
				if err := tx.Migrator().CreateIndex(entity, index.Name); err != nil {
					return fmt.Errorf("补齐二开兼容索引 %s：%w", index.Name, err)
				}
			}
		}
	}
	return validateMirrorPublishedStructure(tx)
}

type SchemaUpgradeReport struct {
	SchemaStatus
	PendingMigrations    int   `json:"pendingMigrations"`
	LegacySMSResave      bool  `json:"legacySmsResaveRequired"`
	LegacyAuthRestart    bool  `json:"legacyAuthenticationRestartRequired"`
	LegacyLinkedCanvases int64 `json:"legacyLinkedCanvasCount"`
	LegacyInspirations   int64 `json:"legacyInspirationCount"`
	LegacyCanvasDrawings int64 `json:"legacyCanvasDrawingDocumentCount"`
	LegacyGitHubIDs      int64 `json:"legacyGithubIdentityCount"`
	LegacyGitHubEnabled  bool  `json:"legacyGithubEnabled"`
	LegacyFeatureReview  bool  `json:"legacyFeatureReviewRequired"`
}

// CheckSchemaUpgrade is read-only and never emits business rows or settings.
func CheckSchemaUpgrade(db *gorm.DB) (SchemaUpgradeReport, error) {
	status, err := ReadSchemaStatus(db)
	report := SchemaUpgradeReport{SchemaStatus: status}
	if err != nil {
		return report, err
	}
	if !db.Migrator().HasTable(&schemaMigration{}) {
		report.PendingMigrations = len(schemaMigrations)
		return report, nil
	}
	plan, err := migrationsForDatabase(db)
	if err != nil {
		return report, err
	}
	if err := validateAppliedMigrationSubset(db, plan); err != nil {
		return report, err
	}
	if status.Current > status.Expected {
		return report, fmt.Errorf("数据库结构版本 %d 高于支持的 %d；拒绝升级", status.Current, status.Expected)
	}
	var applied int64
	if err := db.Model(&schemaMigration{}).Count(&applied).Error; err != nil {
		return report, err
	}
	report.PendingMigrations = len(plan) - int(applied)
	if status.Lineage == MirrorSchemaLineage {
		report.LegacyAuthRestart = true
		if err := db.Table("canvas_projects").
			Where("COALESCE(linked_inspiration_id, '') <> '' OR canvas_read_only = ?", true).
			Count(&report.LegacyLinkedCanvases).Error; err != nil {
			return report, fmt.Errorf("检查旧灵感关联画布数量：%w", err)
		}
		if err := db.Table("inspirations").Count(&report.LegacyInspirations).Error; err != nil {
			return report, fmt.Errorf("检查旧灵感数据数量：%w", err)
		}
		if err := db.Table("canvas_drawing_documents").Count(&report.LegacyCanvasDrawings).Error; err != nil {
			return report, fmt.Errorf("检查旧画布绘图文档数量：%w", err)
		}
		if err := db.Model(&model.UserIdentity{}).Where("provider = ?", "github").Count(&report.LegacyGitHubIDs).Error; err != nil {
			return report, fmt.Errorf("检查旧 GitHub 登录身份数量：%w", err)
		}
		var github model.SystemSetting
		err := db.First(&github, "key = ?", "github_oauth").Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return report, err
		}
		if err == nil {
			var value struct {
				Enabled bool `json:"enabled"`
			}
			if json.Unmarshal([]byte(github.ValueJSON), &value) != nil {
				return report, errors.New("旧 GitHub 配置 JSON 无效；拒绝升级前检查")
			}
			report.LegacyGitHubEnabled = value.Enabled
		}
		report.LegacyFeatureReview = report.LegacyLinkedCanvases > 0 || report.LegacyInspirations > 0 || report.LegacyCanvasDrawings > 0 || report.LegacyGitHubIDs > 0 || report.LegacyGitHubEnabled
		var setting model.SystemSetting
		err = db.First(&setting, "key = ?", "sms").Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return report, err
		}
		if err == nil {
			var value struct {
				Enabled           bool              `json:"enabled"`
				Provider          string            `json:"provider"`
				ManagedChannelIDs map[string]string `json:"managedChannelIds"`
			}
			if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
				return report, errors.New("旧短信配置 JSON 无效；拒绝升级前检查")
			}
			report.LegacySMSResave = value.Enabled && value.ManagedChannelIDs[value.Provider] == ""
		}
	}
	return report, nil
}
