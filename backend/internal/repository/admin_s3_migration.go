package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

const (
	s3MigrationDefaultLimit      = 20
	s3MigrationMaxLimit          = 50
	resourceObjectStatusMigrated = "migrated"
)

var (
	ErrS3MigrationSourceChanged        = errors.New("来源对象绑定已变化，请重新扫描")
	ErrS3MigrationSourceBusy           = errors.New("来源对象仍有保留、删除或派生文件任务")
	ErrS3MigrationTargetChanged        = errors.New("平台 S3 目标存储已变化，请重新扫描")
	ErrS3MigrationTargetObjectConflict = errors.New("目标物理对象已被其他绑定占用")
)

type S3MigrationTotals struct {
	ObjectCount        int64 `json:"objectCount" gorm:"column:object_count"`
	ReadyResourceCount int64 `json:"readyResourceCount" gorm:"column:ready_resource_count"`
	Bytes              int64 `json:"bytes" gorm:"column:bytes"`
}

type S3MigrationSwitchParams struct {
	SourceObjectID           string
	TargetLocationID         string
	TargetProvider           string
	TargetEndpoint           string
	TargetBucket             string
	TargetLocationDigest     string
	TargetTestedDigest       string
	TargetETag               string
	ExpectedProvider         string
	ExpectedEndpoint         string
	ExpectedBucket           string
	ExpectedStorageSettingID string
	ExpectedObjectKey        string
	ExpectedSize             int64
	ExpectedContentSHA256    string
	Audit                    model.AdminAuditEvent
	Now                      time.Time
}

type S3MigrationSwitchResult struct {
	SourceObjectID string
	TargetObjectID string
	ResourceIDs    []string
	ResourceCount  int
}

func normalizeS3MigrationLimit(limit int) int {
	if limit <= 0 {
		return s3MigrationDefaultLimit
	}
	if limit > s3MigrationMaxLimit {
		return s3MigrationMaxLimit
	}
	return limit
}

func s3MigrationTargetValues(provider string, endpoint string, bucket string) (string, string, string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		provider = "s3"
	}
	return provider, strings.TrimRight(strings.TrimSpace(endpoint), "/"), strings.TrimSpace(bucket)
}

func (r *Repository) S3MigrationCandidates(cursor string, limit int, targetProvider string, targetEndpoint string, targetBucket string) ([]model.ResourceObject, bool, error) {
	limit = normalizeS3MigrationLimit(limit)
	provider, endpoint, bucket := s3MigrationTargetValues(targetProvider, targetEndpoint, targetBucket)
	query := r.db.Model(&model.ResourceObject{}).
		Where("status = ?", "ready").
		Where("COALESCE(object_key, '') <> ''").
		Where(`NOT (COALESCE(NULLIF(LOWER(TRIM(provider)), ''), 'local') = ? AND RTRIM(TRIM(COALESCE(endpoint, '')), '/') = ? AND TRIM(COALESCE(bucket, '')) = ?)`, provider, endpoint, bucket).
		Where("EXISTS (SELECT 1 FROM resources r WHERE r.object_id = resource_objects.id)")
	if cursor != "" {
		query = query.Where("id > ?", cursor)
	}
	var objects []model.ResourceObject
	if err := query.Order("id asc").Limit(limit + 1).Find(&objects).Error; err != nil {
		return nil, false, err
	}
	hasMore := len(objects) > limit
	if hasMore {
		objects = objects[:limit]
	}
	return objects, hasMore, nil
}

func (r *Repository) S3MigrationTotals(targetProvider string, targetEndpoint string, targetBucket string) (S3MigrationTotals, error) {
	provider, endpoint, bucket := s3MigrationTargetValues(targetProvider, targetEndpoint, targetBucket)
	var objectRow struct {
		ObjectCount int64 `gorm:"column:object_count"`
		Bytes       int64 `gorm:"column:bytes"`
	}
	if err := r.db.Raw(`
		SELECT COUNT(*) AS object_count, COALESCE(SUM(o.size), 0) AS bytes
		FROM resource_objects o
		WHERE o.status = 'ready'
		  AND COALESCE(o.object_key, '') <> ''
		  AND NOT (COALESCE(NULLIF(LOWER(TRIM(o.provider)), ''), 'local') = ? AND RTRIM(TRIM(COALESCE(o.endpoint, '')), '/') = ? AND TRIM(COALESCE(o.bucket, '')) = ?)
		  AND EXISTS (SELECT 1 FROM resources r0 WHERE r0.object_id = o.id)
	`, provider, endpoint, bucket).Scan(&objectRow).Error; err != nil {
		return S3MigrationTotals{}, err
	}
	var resourceRow struct {
		ReadyResourceCount int64 `gorm:"column:ready_resource_count"`
	}
	if err := r.db.Raw(`
		SELECT COUNT(*) AS ready_resource_count
		FROM resources r
		JOIN resource_objects o ON o.id = r.object_id
		WHERE r.status = ?
		  AND o.status = 'ready'
		  AND COALESCE(o.object_key, '') <> ''
		  AND NOT (COALESCE(NULLIF(LOWER(TRIM(o.provider)), ''), 'local') = ? AND RTRIM(TRIM(COALESCE(o.endpoint, '')), '/') = ? AND TRIM(COALESCE(o.bucket, '')) = ?)
	`, model.ResourceStatusReady, provider, endpoint, bucket).Scan(&resourceRow).Error; err != nil {
		return S3MigrationTotals{}, err
	}
	return S3MigrationTotals{ObjectCount: objectRow.ObjectCount, ReadyResourceCount: resourceRow.ReadyResourceCount, Bytes: objectRow.Bytes}, nil
}

func (r *Repository) ResourceObjectsByIDs(ids []string) ([]model.ResourceObject, error) {
	if len(ids) == 0 {
		return []model.ResourceObject{}, nil
	}
	var objects []model.ResourceObject
	err := r.db.Where("id IN ?", ids).Find(&objects).Error
	return objects, err
}

func (r *Repository) ResourcesByObjectIDs(objectIDs []string) ([]model.Resource, error) {
	if len(objectIDs) == 0 {
		return []model.Resource{}, nil
	}
	var resources []model.Resource
	err := r.db.Where("object_id IN ?", objectIDs).Order("id asc").Find(&resources).Error
	return resources, err
}

func (r *Repository) ActiveResourceObjectPins(objectIDs []string, now time.Time) (map[string]int64, error) {
	result := map[string]int64{}
	if len(objectIDs) == 0 || !r.db.Migrator().HasTable(&model.ResourceObjectPin{}) {
		return result, nil
	}
	var rows []struct {
		ObjectID string `gorm:"column:object_id"`
		Count    int64  `gorm:"column:count"`
	}
	err := r.db.Model(&model.ResourceObjectPin{}).
		Select("object_id, COUNT(*) AS count").
		Where("object_id IN ? AND expires_at > ?", objectIDs, now).
		Group("object_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ObjectID] = row.Count
	}
	return result, nil
}

// ActiveResourceDeletionReferences 返回仍挂在对象或资源上的删除任务键，用于阻止迁移与物理回收并发。
func (r *Repository) ActiveResourceDeletionReferences(objectIDs []string, resourceIDs []string) (map[string]bool, error) {
	result := map[string]bool{}
	if !r.db.Migrator().HasTable(&model.ResourceDeletionJob{}) {
		return result, nil
	}
	query := r.db.Model(&model.ResourceDeletionJob{}).Select("object_id, resource_id")
	switch {
	case len(objectIDs) > 0 && len(resourceIDs) > 0:
		query = query.Where("(object_id IN ? OR resource_id IN ?)", objectIDs, resourceIDs)
	case len(objectIDs) > 0:
		query = query.Where("object_id IN ?", objectIDs)
	case len(resourceIDs) > 0:
		query = query.Where("resource_id IN ?", resourceIDs)
	default:
		return result, nil
	}
	var jobs []model.ResourceDeletionJob
	if err := query.Find(&jobs).Error; err != nil {
		return nil, err
	}
	for _, job := range jobs {
		if job.ObjectID != "" {
			result[job.ObjectID] = true
		}
		if job.ResourceID != "" {
			result[job.ResourceID] = true
		}
	}
	return result, nil
}

func (r *Repository) SwitchS3MigrationObject(params S3MigrationSwitchParams) (*S3MigrationSwitchResult, error) {
	now := params.Now
	if now.IsZero() {
		now = time.Now()
	}
	provider, endpoint, bucket := s3MigrationTargetValues(params.TargetProvider, params.TargetEndpoint, params.TargetBucket)
	var result *S3MigrationSwitchResult
	err := r.db.Transaction(func(tx *gorm.DB) error {
		targetQuery := tx.Where("id = ? AND scope = ? AND owner_id = ? AND provider = ? AND active = ?", params.TargetLocationID, "platform", "", provider, true)
		if r.Dialect() == "postgres" {
			targetQuery = targetQuery.Clauses(clause.Locking{Strength: "SHARE"})
		}
		var target model.StorageLocation
		if err := targetQuery.First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrS3MigrationTargetChanged
			}
			return err
		}
		if target.TestedAt == nil || params.TargetLocationDigest == "" || params.TargetTestedDigest == "" ||
			target.LocationDigest != params.TargetLocationDigest || target.TestedDigest != params.TargetTestedDigest {
			return ErrS3MigrationTargetChanged
		}

		var object model.ResourceObject
		if err := tx.First(&object, "id = ?", params.SourceObjectID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrS3MigrationSourceChanged
			}
			return err
		}
		if object.Status != "ready" || !s3MigrationSnapshotMatches(&object, params) {
			return ErrS3MigrationSourceChanged
		}
		locked := tx.Model(&model.ResourceObject{}).
			Where("id = ? AND status = ? AND provider = ? AND endpoint = ? AND bucket = ? AND storage_setting_id = ? AND object_key = ? AND size = ? AND COALESCE(content_sha256, '') = ?",
				object.ID, "ready", object.Provider, object.Endpoint, object.Bucket, object.StorageSettingID, object.ObjectKey, object.Size, object.ContentSHA256).
			Updates(map[string]any{"updated_at": now})
		if locked.Error != nil {
			return locked.Error
		}
		if locked.RowsAffected != 1 {
			return ErrS3MigrationSourceChanged
		}
		if err := tx.First(&object, "id = ?", object.ID).Error; err != nil {
			return ErrS3MigrationSourceChanged
		}

		newObject := object
		newObject.ID = ResourceObjectIdentity(&model.Resource{Provider: provider, Endpoint: endpoint, Bucket: bucket, ObjectKey: object.ObjectKey})
		if newObject.ID == object.ID {
			return ErrS3MigrationSourceChanged
		}

		if tx.Migrator().HasTable(&model.ResourceObjectPin{}) {
			var pins int64
			if err := tx.Model(&model.ResourceObjectPin{}).Where("object_id = ? AND expires_at > ?", object.ID, now).Count(&pins).Error; err != nil {
				return err
			}
			if pins > 0 {
				return ErrS3MigrationSourceBusy
			}
		}

		resourceQuery := tx.Where("object_id = ?", object.ID)
		if r.Dialect() == "postgres" {
			resourceQuery = resourceQuery.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var resources []model.Resource
		if err := resourceQuery.Order("id asc").Find(&resources).Error; err != nil {
			return err
		}
		if len(resources) == 0 {
			return ErrS3MigrationSourceChanged
		}
		if S3MigrationBindingBusy(&object, resources) {
			return ErrS3MigrationSourceBusy
		}
		if tx.Migrator().HasTable(&model.ResourceDeletionJob{}) {
			resourceIDs := make([]string, 0, len(resources))
			for _, resource := range resources {
				resourceIDs = append(resourceIDs, resource.ID)
			}
			jobQuery := tx.Model(&model.ResourceDeletionJob{}).Where("object_id = ?", object.ID)
			jobQuery = jobQuery.Or("resource_id IN ?", resourceIDs)
			var jobs int64
			if err := jobQuery.Count(&jobs).Error; err != nil {
				return err
			}
			if jobs > 0 {
				return ErrS3MigrationSourceBusy
			}
		}

		newObject.Status = "ready"
		newObject.Provider = provider
		newObject.Endpoint = endpoint
		newObject.Bucket = bucket
		newObject.StorageSettingID = params.TargetLocationID
		newObject.ETag = params.TargetETag
		newObject.CreatedAt = now
		newObject.UpdatedAt = now
		created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&newObject)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 0 {
			// 已存在的目标对象可能正被并发回收；复用同包行锁与删除/领取事务串行，锁后重查状态。
			if err := lockReadyResourceObject(tx, newObject.ID); err != nil {
				if errors.Is(err, ErrResourceObjectUnavailable) {
					return ErrS3MigrationTargetObjectConflict
				}
				return err
			}
			var existing model.ResourceObject
			if err := tx.First(&existing, "id = ?", newObject.ID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrS3MigrationTargetObjectConflict
				}
				return err
			}
			if !s3MigrationTargetObjectCompatible(&existing, &newObject) {
				return ErrS3MigrationTargetObjectConflict
			}
			newObject = existing
		}

		retired := tx.Model(&model.ResourceObject{}).
			Where("id = ? AND status = ?", object.ID, "ready").
			Updates(map[string]any{"status": resourceObjectStatusMigrated, "updated_at": now})
		if retired.Error != nil {
			return retired.Error
		}
		if retired.RowsAffected != 1 {
			return ErrS3MigrationSourceChanged
		}

		resourceIDs := make([]string, 0, len(resources))
		for _, resource := range resources {
			resourceIDs = append(resourceIDs, resource.ID)
		}
		updated := tx.Model(&model.Resource{}).
			Where("object_id = ? AND status = ?", object.ID, model.ResourceStatusReady).
			Updates(map[string]any{
				"object_id":          newObject.ID,
				"provider":           provider,
				"endpoint":           endpoint,
				"bucket":             bucket,
				"storage_setting_id": params.TargetLocationID,
				"e_tag":              params.TargetETag,
				"updated_at":         now,
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != int64(len(resourceIDs)) {
			return ErrS3MigrationSourceChanged
		}
		if params.Audit.ID != "" {
			audit := params.Audit
			if err := tx.Create(&audit).Error; err != nil {
				return err
			}
		}
		result = &S3MigrationSwitchResult{
			SourceObjectID: object.ID,
			TargetObjectID: newObject.ID,
			ResourceIDs:    resourceIDs,
			ResourceCount:  len(resourceIDs),
		}
		return nil
	})
	return result, err
}

func s3MigrationSnapshotMatches(object *model.ResourceObject, params S3MigrationSwitchParams) bool {
	return firstResourceProvider(object.Provider) == firstResourceProvider(params.ExpectedProvider) &&
		strings.TrimRight(strings.TrimSpace(object.Endpoint), "/") == strings.TrimRight(strings.TrimSpace(params.ExpectedEndpoint), "/") &&
		strings.TrimSpace(object.Bucket) == strings.TrimSpace(params.ExpectedBucket) &&
		object.StorageSettingID == params.ExpectedStorageSettingID &&
		object.ObjectKey == params.ExpectedObjectKey &&
		object.Size == params.ExpectedSize &&
		strings.EqualFold(strings.TrimSpace(object.ContentSHA256), strings.TrimSpace(params.ExpectedContentSHA256))
}

func S3MigrationBindingBusy(object *model.ResourceObject, resources []model.Resource) bool {
	for index := range resources {
		if resources[index].Status != model.ResourceStatusReady {
			return true
		}
	}
	return S3MigrationThumbnailBusy(object, resources) || S3MigrationPlaybackBusy(object, resources)
}

func S3MigrationThumbnailBusy(object *model.ResourceObject, resources []model.Resource) bool {
	if object.ThumbnailStatus == model.ThumbnailStatusReady ||
		(object.ThumbnailStatus == "" && assets.ThumbnailEligible(object.Kind, object.MimeType, object.ObjectKey, object.Size)) {
		return true
	}
	for index := range resources {
		resource := &resources[index]
		if resource.ThumbnailStatus == model.ThumbnailStatusReady ||
			(resource.ThumbnailStatus == "" && assets.ThumbnailEligible(resource.Kind, resource.MimeType, resource.ObjectKey, resource.Size)) {
			return true
		}
	}
	return false
}

func S3MigrationPlaybackBusy(object *model.ResourceObject, resources []model.Resource) bool {
	if s3MigrationPlaybackBusy(object.PlaybackStatus, object.PlaybackObjectKey, object.ObjectKey) {
		return true
	}
	for index := range resources {
		resource := &resources[index]
		if s3MigrationPlaybackBusy(resource.PlaybackStatus, resource.PlaybackObjectKey, resource.ObjectKey) {
			return true
		}
	}
	return false
}

func s3MigrationPlaybackBusy(status string, playbackKey string, objectKey string) bool {
	if status == model.PlaybackStatusProcessing {
		return true
	}
	return status == model.PlaybackStatusReady && playbackKey != "" && playbackKey != objectKey
}

func s3MigrationTargetObjectCompatible(existing *model.ResourceObject, expected *model.ResourceObject) bool {
	if existing.Status != "ready" {
		return false
	}
	return firstResourceProvider(existing.Provider) == firstResourceProvider(expected.Provider) &&
		strings.TrimRight(strings.TrimSpace(existing.Endpoint), "/") == strings.TrimRight(strings.TrimSpace(expected.Endpoint), "/") &&
		strings.TrimSpace(existing.Bucket) == strings.TrimSpace(expected.Bucket) &&
		existing.StorageSettingID == expected.StorageSettingID &&
		existing.ObjectKey == expected.ObjectKey &&
		existing.Size == expected.Size &&
		strings.EqualFold(strings.TrimSpace(existing.ContentSHA256), strings.TrimSpace(expected.ContentSHA256)) &&
		existing.MimeType == expected.MimeType &&
		existing.Kind == expected.Kind
}
