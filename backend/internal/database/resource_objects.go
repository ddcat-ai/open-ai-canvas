package database

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// migrateResourceObjects 不搬动文件，只给已明确属于平台的资源绑定不可变对象。
// 无历史位置的远端资源无法证明平台归属，保留原路径并由导出预检拒绝轻量转交。
func migrateResourceObjects(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.Resource{}, &model.ResourceObject{}, &model.ResourceObjectPin{}, &model.ResourceDeletionJob{}); err != nil {
		return err
	}
	var resources []model.Resource
	query := tx.Where("status = ? AND object_key <> '' AND COALESCE(object_id, '') = ''", model.ResourceStatusReady)
	if tx.Migrator().HasTable(&model.ResourceOffloadJob{}) {
		// 待补传文件仍由原有 worker 管理，先完成迁移存储位置，再允许惰性对象化。
		query = query.Where("NOT (COALESCE(provider, '') IN ? AND object_key IN (?))", []string{"", "local"}, tx.Model(&model.ResourceOffloadJob{}).Select("local_object_key").Where("status IN ?", []model.ResourceOffloadStatus{model.ResourceOffloadStatusPending, model.ResourceOffloadStatusProcessing, model.ResourceOffloadStatusFailed}))
	}
	if err := query.Order("created_at, id").Find(&resources).Error; err != nil {
		return err
	}
	// 同一位置的所有资源复用归属判断，私人位置与不存在的位置也只查询一次。
	platformLocations := map[string]bool{}
	for _, resource := range resources {
		provider := strings.ToLower(strings.TrimSpace(resource.Provider))
		if provider == "" {
			provider = "local"
		}
		if provider != "local" {
			if resource.StorageSettingID == "" {
				continue
			}
			platform, known := platformLocations[resource.StorageSettingID]
			if !known {
				var count int64
				if err := tx.Model(&model.StorageLocation{}).Where("id = ? AND scope = 'platform'", resource.StorageSettingID).Count(&count).Error; err != nil {
					return err
				}
				platform = count > 0
				platformLocations[resource.StorageSettingID] = platform
			}
			if !platform {
				continue
			}
		}
		digest := sha256.Sum256([]byte(strings.Join([]string{provider, strings.TrimRight(strings.TrimSpace(resource.Endpoint), "/"), strings.TrimSpace(resource.Bucket), resource.ObjectKey}, "\x00")))
		object := model.ResourceObject{ID: hex.EncodeToString(digest[:]), Status: "ready", ResourceID: resource.ID, Provider: resource.Provider, Endpoint: resource.Endpoint, Bucket: resource.Bucket, StorageSettingID: resource.StorageSettingID, ObjectKey: resource.ObjectKey, ContentSHA256: resource.ContentSHA256, Size: resource.Size, MimeType: resource.MimeType, Kind: resource.Kind, Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs, ETag: resource.ETag, PlaybackStatus: resource.PlaybackStatus, PlaybackObjectKey: resource.PlaybackObjectKey, ThumbnailStatus: resource.ThumbnailStatus, ThumbnailMimeType: resource.ThumbnailMimeType, ThumbnailSize: resource.ThumbnailSize, ThumbnailWidth: resource.ThumbnailWidth, ThumbnailHeight: resource.ThumbnailHeight}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&object).Error; err != nil {
			return err
		}
		if err := tx.Model(&resource).Update("object_id", object.ID).Error; err != nil {
			return err
		}
	}
	return nil
}
