// 对象存储配置、存储位置、上传配额与资源（Resource）记录。
//
// 资源的物理删除不在这里做：业务删除写入 resource_deletion_jobs（Outbox），
// 由后台 worker 幂等清理，见 resource_deletion.go。

package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) LatestUserOSSSetting(userID string) (*model.UserOSSSetting, error) {
	var setting model.UserOSSSetting
	if err := r.db.Where("user_id = ?", userID).Order("created_at desc, id desc").First(&setting).Error; err != nil {
		return nil, err
	}
	return &setting, nil
}

func (r *Repository) UserOSSSettingsForUser(userID string) ([]model.UserOSSSetting, error) {
	var settings []model.UserOSSSetting
	err := r.db.Where("user_id = ?", userID).Order("created_at desc, id desc").Find(&settings).Error
	return settings, err
}

func (r *Repository) UserOSSSettingForUser(userID string, id string) (*model.UserOSSSetting, error) {
	var setting model.UserOSSSetting
	if err := r.db.First(&setting, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &setting, nil
}

func (r *Repository) CreateUserOSSSetting(setting *model.UserOSSSetting) error {
	return r.db.Create(setting).Error
}

func (r *Repository) StorageLocation(id string) (*model.StorageLocation, error) {
	var location model.StorageLocation
	if err := r.db.First(&location, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &location, nil
}

func (r *Repository) StorageLocationByDigest(scope string, ownerID string, provider string, digest string) (*model.StorageLocation, error) {
	var location model.StorageLocation
	if err := r.db.First(&location, "scope = ? AND owner_id = ? AND provider = ? AND location_digest = ?", scope, ownerID, provider, digest).Error; err != nil {
		return nil, err
	}
	return &location, nil
}

func (r *Repository) StorageLocationHistoryCount(scope string, ownerID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.StorageLocation{}).Where("scope = ? AND owner_id = ?", scope, ownerID).Count(&count).Error
	return count, err
}

func (r *Repository) StorageLocationResourceCount(id string) (int64, error) {
	var count int64
	err := r.db.Model(&model.Resource{}).Where("storage_setting_id = ?", id).Count(&count).Error
	if err == nil && r.db.Migrator().HasTable(&model.ResourceObject{}) {
		var objects int64
		err = r.db.Model(&model.ResourceObject{}).Where("storage_setting_id = ? AND status <> ?", id, "deleted").Where("id NOT IN (?)", r.db.Model(&model.Resource{}).Select("object_id").Where("storage_setting_id = ? AND object_id <> ''", id)).Count(&objects).Error
		count += objects
	}
	return count, err
}

func (r *Repository) CreateStorageLocation(location *model.StorageLocation) error {
	return r.db.Create(location).Error
}

func (r *Repository) SaveStorageLocation(location *model.StorageLocation) error {
	return r.db.Save(location).Error
}

func (r *Repository) ActivateStorageLocation(scope string, ownerID string, id string, active bool) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.StorageLocation{}).Where("scope = ? AND owner_id = ? AND active = ?", scope, ownerID, true).Update("active", false).Error; err != nil {
			return err
		}
		if !active {
			return nil
		}
		result := tx.Model(&model.StorageLocation{}).Where("id = ? AND scope = ? AND owner_id = ?", id, scope, ownerID).Update("active", true)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (r *Repository) ReserveDailyUpload(userID string, day string, size int64, limit int64) error {
	usage := model.UserDailyUploadUsage{ID: userID + ":" + day, UserID: userID, Day: day}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&usage).Error; err != nil {
			return err
		}
		result := tx.Model(&model.UserDailyUploadUsage{}).
			Where("id = ? AND bytes + ? < ?", usage.ID, size, limit).
			Updates(map[string]any{"bytes": gorm.Expr("bytes + ?", size), "updated_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrDailyUploadLimitExceeded
		}
		return nil
	})
}

func (r *Repository) ReleaseDailyUpload(userID string, day string, size int64) error {
	id := userID + ":" + day
	return r.db.Model(&model.UserDailyUploadUsage{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"bytes":      gorm.Expr("CASE WHEN bytes >= ? THEN bytes - ? ELSE 0 END", size, size),
			"updated_at": time.Now(),
		}).Error
}

func (r *Repository) UserStoredFileBytes(userID string) (int64, error) {
	var total int64
	if r.db.Migrator().HasTable(&model.ResourceObjectPin{}) {
		// 有效导出包独占保留的对象继续计入归属方；同一账号的资源和多个保留引用只算一次。
		err := r.db.Raw(`SELECT COALESCE(SUM(files.size), 0) FROM (
			SELECT identity, MAX(size) AS size FROM (
				SELECT COALESCE(NULLIF(object_id, ''), COALESCE(NULLIF(provider, ''), 'local') || ':' || endpoint || ':' || bucket || ':' || object_key) AS identity, size
				FROM resources WHERE user_id = ? AND status = ?
				UNION ALL
				SELECT objects.id AS identity, objects.size FROM resource_objects AS objects
				JOIN resource_object_pins AS pins ON pins.object_id = objects.id
				WHERE pins.owner_id = ? AND pins.expires_at > ? AND objects.status = 'ready'
			) AS held_files GROUP BY identity
		) AS files`, userID, model.ResourceStatusReady, userID, time.Now()).Scan(&total).Error
		return total, err
	}
	err := r.db.Raw(`
		SELECT
			COALESCE((
				SELECT SUM(physical_resources.size)
				FROM (
					SELECT MAX(size) AS size
					FROM resources
					WHERE user_id = ? AND status = ?
					GROUP BY COALESCE(NULLIF(object_id, ''), COALESCE(NULLIF(provider, ''), 'local') || ':' || endpoint || ':' || bucket || ':' || object_key)
				) AS physical_resources
			), 0)
	`, userID, model.ResourceStatusReady).Scan(&total).Error
	return total, err
}

func (r *Repository) DailyUploadBytes(userID string, day string) (int64, error) {
	var total int64
	err := r.db.Model(&model.UserDailyUploadUsage{}).Select("COALESCE(bytes, 0)").Where("user_id = ? AND day = ?", userID, day).Scan(&total).Error
	return total, err
}

func (r *Repository) CreateResource(resource *model.Resource) error {
	return r.db.Create(resource).Error
}

func (r *Repository) SaveResource(resource *model.Resource) error {
	if resource.ObjectID != "" {
		return r.db.Transaction(func(tx *gorm.DB) error {
			if err := lockReadyResourceObject(tx, resource.ObjectID); err != nil {
				return err
			}
			object, err := New(tx).ResourceObject(resource.ObjectID)
			if err != nil {
				return err
			}
			if ResourceObjectIdentity(resource) != object.ID {
				return ErrResourceObjectUnavailable
			}
			// 共享派生状态由各自的专用写入口维护，普通资源保存不能回写调用方的旧快照。
			return tx.Omit("PlaybackStatus", "PlaybackObjectKey", "PlaybackError", "ThumbnailStatus", "ThumbnailMimeType", "ThumbnailSize", "ThumbnailWidth", "ThumbnailHeight").Save(resource).Error
		})
	}
	return r.db.Save(resource).Error
}

// SaveResourcePlayback 仅保存播放判定与转码结果，不覆盖并行生成的缩略图或资源元数据。
func (r *Repository) SaveResourcePlayback(resource *model.Resource) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var current model.Resource
		if err := tx.First(&current, "id = ? AND user_id = ?", resource.ID, resource.UserID).Error; err != nil {
			return err
		}
		if ResourceObjectIdentity(&current) != ResourceObjectIdentity(resource) {
			return ErrResourceObjectUnavailable
		}
		if current.ObjectID != "" {
			if err := lockReadyResourceObject(tx, current.ObjectID); err != nil {
				return err
			}
			if err := tx.Model(&model.ResourceObject{}).Where("id = ?", current.ObjectID).Updates(map[string]any{"playback_status": resource.PlaybackStatus, "playback_object_key": resource.PlaybackObjectKey}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&current).Updates(map[string]any{"playback_status": resource.PlaybackStatus, "playback_object_key": resource.PlaybackObjectKey, "playback_error": resource.PlaybackError}).Error
	})
}

func (r *Repository) UpdateResourceThumbnail(source *model.Resource, values map[string]any) (bool, error) {
	if source.ObjectID != "" {
		updated := false
		err := r.db.Transaction(func(tx *gorm.DB) error {
			if err := lockReadyResourceObject(tx, source.ObjectID); err != nil {
				return err
			}
			legacy := *source
			legacy.ObjectID = ""
			var err error
			updated, err = New(tx).UpdateResourceThumbnail(&legacy, values)
			if err != nil || !updated {
				return err
			}
			return tx.Model(&model.ResourceObject{}).Where("id = ?", source.ObjectID).UpdateColumns(values).Error
		})
		return updated, err
	}
	previousStatuses := []string{""}
	if values["thumbnail_status"] == model.ThumbnailStatusReady {
		previousStatuses = append(previousStatuses, model.ThumbnailStatusFailed)
	}
	result := r.db.Model(&model.Resource{}).
		Where("id = ? AND user_id = ? AND status = ?", source.ID, source.UserID, model.ResourceStatusReady).
		Where("provider = ? AND endpoint = ? AND bucket = ? AND object_key = ?", source.Provider, source.Endpoint, source.Bucket, source.ObjectKey).
		Where("thumbnail_status IS NULL OR thumbnail_status IN ?", previousStatuses).
		UpdateColumns(values)
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) ResourceByUploadKey(userID string, uploadKey string) (*model.Resource, error) {
	var resource model.Resource
	if err := r.db.First(&resource, "user_id = ? AND upload_key = ?", userID, uploadKey).Error; err != nil {
		return nil, err
	}
	return &resource, nil
}

func (r *Repository) ClaimFailedResourceUpload(userID string, id string) (bool, error) {
	result := r.db.Model(&model.Resource{}).
		Where("id = ? AND user_id = ? AND status = ?", id, userID, model.ResourceStatusFailed).
		Updates(map[string]any{"status": model.ResourceStatusPending, "error": "", "updated_at": time.Now()})
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) DeleteResource(userID string, id string) error {
	return r.db.Delete(&model.Resource{}, "id = ? AND user_id = ?", id, userID).Error
}

func (r *Repository) Resource(id string) (*model.Resource, error) {
	var resource model.Resource
	if err := r.db.First(&resource, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &resource, r.ResolveResourceObject(&resource)
}

func (r *Repository) ResourceForUser(userID string, id string) (*model.Resource, error) {
	var resource model.Resource
	if err := r.db.First(&resource, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &resource, r.ResolveResourceObject(&resource)
}

func (r *Repository) Resources(userID string, limit int) ([]model.Resource, error) {
	var resources []model.Resource
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	err := r.db.Order("created_at desc").Limit(limit).Find(&resources, "user_id = ?", userID).Error
	return resources, err
}

// PlaybackPendingVideos 返回本地存储、就绪但尚无播放副本判定结果的视频
// （H.264 需标记 none、H.265 需触发转码）。
func (r *Repository) PlaybackPendingVideos(limit int) ([]model.Resource, error) {
	return r.localVideosWithPlaybackStatus("", limit)
}

// PlaybackNoneVideos 返回存量本地视频中旧逻辑遗留、停在 none 的行
// （规则变更前 H.265/MPEG-4 Part 2 曾被误判为浏览器可播并落 none）。
// 服务启动回填时对它们重新按 codec 判定，让判定规则变更覆盖规则变更前已导入的文件。
func (r *Repository) PlaybackNoneVideos(limit int) ([]model.Resource, error) {
	return r.localVideosWithPlaybackStatus(model.PlaybackStatusNone, limit)
}

// RemotePlaybackCandidates 返回对象存储上就绪、体积达到阈值且尚未生成轻量预览副本的视频。
// 跳过 playback_error 非空的记录（含“压缩收益不足已跳过”标记），避免进程重启后重复拉取。
func (r *Repository) RemotePlaybackCandidates(minBytes int64, limit int) ([]model.Resource, error) {
	var resources []model.Resource
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := r.db.Model(&model.Resource{}).
		Where("kind = ? AND status = ? AND provider <> ? AND size >= ?", "video", model.ResourceStatusReady, "local", minBytes).
		Where("COALESCE(playback_error, '') = ''")
	if r.db.Migrator().HasTable(&model.ResourceObject{}) {
		query = query.Where(`(COALESCE(object_id, '') = '' AND COALESCE(playback_status, '') IN ('', ?)) OR EXISTS (
			SELECT 1 FROM resource_objects AS playback_object
			WHERE playback_object.id = resources.object_id AND playback_object.status = 'ready'
			AND COALESCE(playback_object.playback_status, '') IN ('', ?)
		)`, model.PlaybackStatusNone, model.PlaybackStatusNone)
	} else {
		query = query.Where("COALESCE(playback_status, '') IN ('', ?)", model.PlaybackStatusNone)
	}
	if err := query.Order("created_at desc, id desc").Limit(limit).Find(&resources).Error; err != nil {
		return nil, err
	}
	return r.hydrateResourceObjectsBatch(resources)
}

func (r *Repository) hydrateResourceObjectsBatch(resources []model.Resource) ([]model.Resource, error) {
	objectIDs := make([]string, 0, len(resources))
	seen := make(map[string]bool, len(resources))
	for _, resource := range resources {
		if resource.ObjectID != "" && !seen[resource.ObjectID] {
			seen[resource.ObjectID] = true
			objectIDs = append(objectIDs, resource.ObjectID)
		}
	}
	if len(objectIDs) == 0 {
		return resources, nil
	}
	var objects []model.ResourceObject
	if err := r.db.Where("id IN ?", objectIDs).Find(&objects).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]*model.ResourceObject, len(objects))
	for index := range objects {
		byID[objects[index].ID] = &objects[index]
	}
	for index := range resources {
		if resources[index].ObjectID == "" {
			continue
		}
		object := byID[resources[index].ObjectID]
		if object == nil {
			return nil, gorm.ErrRecordNotFound
		}
		if err := applyResourceObject(&resources[index], object); err != nil {
			return nil, err
		}
	}
	return resources, nil
}

func (r *Repository) localVideosWithPlaybackStatus(status string, limit int) ([]model.Resource, error) {
	var resources []model.Resource
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := r.db.Model(&model.Resource{}).Where("kind = ? AND status = ? AND provider = ?", "video", model.ResourceStatusReady, "local")
	if r.db.Migrator().HasTable(&model.ResourceObject{}) {
		// 接收方行可能保留领取时的 processing／空状态；筛选和返回值都以对象为准，
		// 否则启动回填会不断选中同一条已经完成、又无法抢占转码的资源。
		query = query.Where(`(COALESCE(object_id, '') = '' AND COALESCE(playback_status, '') = ?) OR EXISTS (
			SELECT 1 FROM resource_objects AS playback_object
			WHERE playback_object.id = resources.object_id AND playback_object.status = 'ready'
			AND COALESCE(playback_object.playback_status, '') = ?
		)`, status, status)
	} else {
		query = query.Where("COALESCE(playback_status, '') = ?", status)
	}
	if err := query.Order("created_at asc, id asc").Limit(limit).Find(&resources).Error; err != nil {
		return nil, err
	}
	objectIDs := make([]string, 0, len(resources))
	seen := make(map[string]bool, len(resources))
	for _, resource := range resources {
		if resource.ObjectID != "" && !seen[resource.ObjectID] {
			seen[resource.ObjectID] = true
			objectIDs = append(objectIDs, resource.ObjectID)
		}
	}
	if len(objectIDs) == 0 {
		return resources, nil
	}
	// 同一物理视频可能有多个账号副本；整批只读取一次对象表，再保留每条资源的业务身份。
	var objects []model.ResourceObject
	if err := r.db.Where("id IN ?", objectIDs).Find(&objects).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]*model.ResourceObject, len(objects))
	for index := range objects {
		byID[objects[index].ID] = &objects[index]
	}
	for index := range resources {
		if resources[index].ObjectID == "" {
			continue
		}
		object := byID[resources[index].ObjectID]
		if object == nil {
			return nil, gorm.ErrRecordNotFound
		}
		if err := applyResourceObject(&resources[index], object); err != nil {
			return nil, err
		}
	}
	return resources, nil
}

// ClaimPlaybackTranscode 原子地把待判定（空/none）视频置为 processing，返回是否抢占成功。
// 多实例或多 goroutine 并发转同一资源时仅一个能成功置位，其余返回 false 直接放弃，
// 避免重复转码同一份文件。
func (r *Repository) ClaimPlaybackTranscode(id string) (bool, error) {
	resource, err := r.Resource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if resource.ObjectID != "" {
		claimed := false
		err := r.db.Transaction(func(tx *gorm.DB) error {
			now := time.Now()
			result := tx.Model(&model.ResourceObject{}).Where("id = ? AND status = ? AND (playback_status IS NULL OR playback_status IN ?)", resource.ObjectID, "ready", []string{"", model.PlaybackStatusNone}).Updates(map[string]any{"playback_status": model.PlaybackStatusProcessing, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			claimed = result.RowsAffected == 1
			if !claimed {
				return nil
			}
			return tx.Model(&model.Resource{}).Where("id = ? AND object_id = ?", id, resource.ObjectID).Updates(map[string]any{"playback_status": model.PlaybackStatusProcessing, "playback_error": "", "updated_at": now}).Error
		})
		return claimed, err
	}
	res := r.db.Model(&model.Resource{}).
		Where("id = ? AND (playback_status = ? OR playback_status IS NULL OR playback_status = ?)",
			id, "", model.PlaybackStatusNone).
		Updates(map[string]any{"playback_status": model.PlaybackStatusProcessing, "playback_error": "", "updated_at": time.Now()})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ResetStuckPlaybackTranscodes 只重置早于 olderThan 的 processing 记录。多实例部署下，
// 新启动的实例不能把其他实例仍在进行的转码抢回待判定；崩溃遗留的旧记录超过租约后才回收。
func (r *Repository) ResetStuckPlaybackTranscodes(olderThan time.Time) error {
	if r.db.Migrator().HasTable(&model.ResourceObject{}) {
		if err := r.db.Model(&model.ResourceObject{}).Where("status = ? AND playback_status = ? AND updated_at <= ?", "ready", model.PlaybackStatusProcessing, olderThan).Updates(map[string]any{"playback_status": "", "updated_at": time.Now()}).Error; err != nil {
			return err
		}
	}
	return r.db.Model(&model.Resource{}).
		Where("playback_status = ? AND updated_at <= ?", model.PlaybackStatusProcessing, olderThan).
		Updates(map[string]any{"playback_status": "", "playback_error": ""}).Error
}

func (r *Repository) ResourceCleanupCandidates(incompleteBefore time.Time, readyBefore time.Time, limit int) ([]model.Resource, error) {
	var resources []model.Resource
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	err := r.db.Where(
		"(status IN ? AND updated_at <= ?) OR (status = ? AND created_at <= ?)",
		[]model.ResourceStatus{model.ResourceStatusPending, model.ResourceStatusFailed}, incompleteBefore,
		model.ResourceStatusReady, readyBefore,
	).Order("created_at asc, id asc").Limit(limit).Find(&resources).Error
	return resources, err
}
