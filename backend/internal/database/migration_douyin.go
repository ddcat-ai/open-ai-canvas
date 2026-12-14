package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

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
