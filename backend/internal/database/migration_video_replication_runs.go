package database

import (
	"fmt"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migrateVideoReplicationRunUniqueness(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&model.VideoReplicationShotRun{}) {
		return nil
	}
	// 先消除升级前可能遗留的同 (project_id, shot_id, kind, version) 重复版本号，确保唯一索引可幂等创建。
	var runs []model.VideoReplicationShotRun
	if err := tx.Select("id", "project_id", "shot_id", "kind", "version", "created_at").
		Order("project_id ASC, shot_id ASC, kind ASC, version ASC, created_at ASC, id ASC").
		Find(&runs).Error; err != nil {
		return err
	}
	maxVersion := map[string]int{}
	seenVersion := map[string]bool{}
	for _, run := range runs {
		group := run.ProjectID + "\x00" + run.ShotID + "\x00" + run.Kind
		if run.Version > maxVersion[group] {
			maxVersion[group] = run.Version
		}
		vKey := fmt.Sprintf("%s\x00%d", group, run.Version)
		if !seenVersion[vKey] {
			seenVersion[vKey] = true
			continue
		}
		nextVersion := maxVersion[group] + 1
		maxVersion[group] = nextVersion
		seenVersion[fmt.Sprintf("%s\x00%d", group, nextVersion)] = true
		if err := tx.Model(&model.VideoReplicationShotRun{}).Where("id = ?", run.ID).Update("version", nextVersion).Error; err != nil {
			return err
		}
	}
	// 清理升级前同一 (project_id, shot_id, kind) 下可能并存的多个活动任务，仅保留最新一条，避免创建部分唯一索引失败。
	var activeRuns []model.VideoReplicationShotRun
	if err := tx.Select("id", "project_id", "shot_id", "kind", "version", "created_at").
		Where("status IN ?", []string{model.VideoReplicationRunSubmitting, model.VideoReplicationRunQueued, model.VideoReplicationRunRunning}).
		Order("project_id ASC, shot_id ASC, kind ASC, version DESC, created_at DESC, id DESC").
		Find(&activeRuns).Error; err != nil {
		return err
	}
	seenActive := map[string]bool{}
	for _, run := range activeRuns {
		group := run.ProjectID + "\x00" + run.ShotID + "\x00" + run.Kind
		if !seenActive[group] {
			seenActive[group] = true
			continue
		}
		if err := tx.Model(&model.VideoReplicationShotRun{}).Where("id = ?", run.ID).Updates(map[string]any{
			"status": model.VideoReplicationRunFailed,
			"error":  "升级迁移自动清理历史并发重复活动任务",
		}).Error; err != nil {
			return err
		}
	}
	if err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_video_replication_run_version ON video_replication_shot_runs(project_id, shot_id, kind, version)").Error; err != nil {
		return err
	}
	return tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_video_replication_run_active ON video_replication_shot_runs(project_id, shot_id, kind) WHERE status IN ('submitting', 'queued', 'running')").Error
}
