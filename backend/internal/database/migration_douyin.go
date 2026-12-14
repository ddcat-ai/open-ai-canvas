package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Independent tables, like ShopWorkflow, keep mixed API/worker releases compatible.
func MigrateDouyin(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			for _, q := range []string{"SET LOCAL lock_timeout='3s'", "SET LOCAL statement_timeout='20s'"} {
				if err := tx.Exec(q).Error; err != nil {
					return err
				}
			}
			if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", postgresSchemaMigrationLockID).Error; err != nil {
				return err
			}
		}
		return migrateDouyin(tx)
	})
}
func migrateDouyin(tx *gorm.DB) error {
	for _, table := range []any{&model.DouyinTrend{}, &model.DouyinVideo{}, &model.DouyinCall{}, &model.DouyinSetting{}} {
		if !tx.Migrator().HasTable(table) {
			if err := tx.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
	}
	if !tx.Migrator().HasColumn(&model.DouyinSetting{}, "IntervalHours") {
		if err := tx.Migrator().AddColumn(&model.DouyinSetting{}, "IntervalHours"); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasTable(&model.DouyinPoint{}) {
		if err := tx.Migrator().CreateTable(&model.DouyinPoint{}); err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO douyin_points (id,collected,plays,likes,rate,fans) SELECT id,collected,plays,likes,rate,fans FROM douyin_videos WHERE collected>0 ON CONFLICT DO NOTHING").Error; err != nil {
			return err
		}
	}
	return tx.FirstOrCreate(&model.DouyinSetting{ID: 1, Board: 1001, MaxPages: 1}).Error
}
