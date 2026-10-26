package database

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// LegacyLedgerReport summarizes a one-time migration from the old-site
// mirror lineage to the official fused ledger. It never touches business data.
type LegacyLedgerReport struct {
	CurrentVersion int64    `json:"currentVersion"`
	TargetVersion  int64    `json:"targetVersion"`
	Records        int      `json:"records"`
	Converted      int      `json:"converted"`
	Missing        []string `json:"missing,omitempty"`
	Applied        bool     `json:"applied"`
}

// ConvertLegacyLedger rewrites schema_migrations from the fork's mirror-v2.6.0
// numbering to the fused lineage by matching each canonical migration name and
// checksum. The old ledger preserved the official identities under different
// version numbers, so no business table is rebuilt here.
func ConvertLegacyLedger(db *gorm.DB, apply bool) (LegacyLedgerReport, error) {
	report := LegacyLedgerReport{TargetVersion: 60}
	if !db.Migrator().HasTable(&schemaMigration{}) {
		return report, errors.New("schema_migrations 不存在，无法转换")
	}
	var records []schemaMigration
	if err := db.Order("version").Find(&records).Error; err != nil {
		return report, fmt.Errorf("读取迁移记录：%w", err)
	}
	report.Records = len(records)
	if len(records) == 0 {
		return report, errors.New("schema_migrations 为空")
	}
	report.CurrentVersion = records[len(records)-1].Version
	if report.CurrentVersion >= CurrentSchemaVersion {
		report.Applied = true
		return report, nil
	}

	identity := make(map[string]schemaMigration, len(records))
	for _, record := range records {
		identity[strings.TrimSpace(record.Name)+"\x00"+strings.TrimSpace(record.Checksum)] = record
	}
	converted := make([]schemaMigration, 0, report.TargetVersion)
	for _, item := range schemaMigrations {
		if item.version > report.TargetVersion {
			continue
		}
		record, ok := identity[item.name+"\x00"+item.checksum]
		if !ok {
			report.Missing = append(report.Missing, fmt.Sprintf("%d %s", item.version, item.name))
			continue
		}
		converted = append(converted, schemaMigration{
			Version: item.version, Name: item.name, Checksum: item.checksum,
			AppliedAt: record.AppliedAt,
		})
	}
	if len(report.Missing) > 0 {
		return report, fmt.Errorf("迁移记录不完整，缺少 %d 项：%s", len(report.Missing), strings.Join(report.Missing, "; "))
	}
	if !apply {
		report.Converted = len(converted)
		return report, nil
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&schemaMigration{}).Error; err != nil {
			return fmt.Errorf("清理旧迁移记录：%w", err)
		}
		for _, record := range converted {
			if record.AppliedAt.IsZero() {
				record.AppliedAt = time.Now().UTC()
			}
			if err := tx.Create(&record).Error; err != nil {
				return fmt.Errorf("写入融合迁移记录 %d：%w", record.Version, err)
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}
	report.Applied = true
	report.Converted = len(converted)
	return report, nil
}
