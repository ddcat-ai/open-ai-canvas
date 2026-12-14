package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrResourceObjectNotTransferable = errors.New("资源不属于可转交的平台托管存储")
var ErrResourceObjectUnavailable = errors.New("物理文件正在回收或已不可用")
var ErrResourceObjectRetained = errors.New("物理文件仍有有效保留引用")
var ErrResourceObjectOffloadPending = errors.New("资源正在补传到平台存储，请稍后重试站内导出")
var ErrResourceObjectStorageUnknown = errors.New("无法确认资源的托管存储归属")

func ResourceObjectIdentity(resource *model.Resource) string {
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	if provider == "" {
		provider = "local"
	}
	// 凭据版本不改变物理文件身份；同一桶和对象键必须共用删除锁。
	digest := sha256.Sum256([]byte(strings.Join([]string{provider, strings.TrimRight(strings.TrimSpace(resource.Endpoint), "/"), strings.TrimSpace(resource.Bucket), resource.ObjectKey}, "\x00")))
	return hex.EncodeToString(digest[:])
}

func (r *Repository) ResourceObject(id string) (*model.ResourceObject, error) {
	var object model.ResourceObject
	err := r.db.First(&object, "id = ?", id).Error
	return &object, err
}

// BindUntrackedResourceStorage 仅补齐同一物理文件的空归属，不覆盖并发上传、迁移或已有共享对象的绑定。
func (r *Repository) BindUntrackedResourceStorage(source *model.Resource, locationID string) (*model.Resource, error) {
	err := r.db.Model(&model.Resource{}).
		Where("id = ? AND user_id = ? AND provider = ? AND endpoint = ? AND bucket = ? AND object_key = ? AND status = ? AND COALESCE(storage_setting_id, '') = '' AND COALESCE(object_id, '') = ''", source.ID, source.UserID, source.Provider, source.Endpoint, source.Bucket, source.ObjectKey, model.ResourceStatusReady).
		Update("storage_setting_id", locationID).Error
	if err != nil {
		return nil, err
	}
	return r.ResourceForUser(source.UserID, source.ID)
}

// EnsureResourceObject 仅接受调用方已完成归属与再分发校验的资源，事务内再次确认资源未被删除。
func (r *Repository) EnsureResourceObject(resource *model.Resource) (*model.ResourceObject, error) {
	if resource == nil {
		return nil, ErrResourceObjectNotTransferable
	}
	var object *model.ResourceObject
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var source model.Resource
		if err := tx.First(&source, "id = ? AND user_id = ?", resource.ID, resource.UserID).Error; err != nil {
			return err
		}
		if source.Status != model.ResourceStatusReady || source.ObjectKey == "" {
			return ErrResourceObjectUnavailable
		}
		if source.ObjectID != "" {
			if err := lockReadyResourceObject(tx, source.ObjectID); err != nil {
				return err
			}
			var err error
			object, err = New(tx).ResourceObject(source.ObjectID)
			return err
		}
		provider := strings.ToLower(strings.TrimSpace(source.Provider))
		if provider == "" || provider == "local" {
			if tx.Migrator().HasTable(&model.ResourceOffloadJob{}) {
				var pending int64
				if err := tx.Model(&model.ResourceOffloadJob{}).Where("local_object_key = ? AND status IN ?", source.ObjectKey, []model.ResourceOffloadStatus{model.ResourceOffloadStatusPending, model.ResourceOffloadStatusProcessing, model.ResourceOffloadStatusFailed}).Count(&pending).Error; err != nil {
					return err
				}
				if pending > 0 {
					return ErrResourceObjectOffloadPending
				}
			}
		}
		if provider != "" && provider != "local" {
			if source.StorageSettingID == "" {
				return ErrResourceObjectStorageUnknown
			}
			var location model.StorageLocation
			if err := tx.First(&location, "id = ?", source.StorageSettingID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrResourceObjectStorageUnknown
				}
				return err
			}
			if location.Scope == "user" {
				return ErrResourceObjectNotTransferable
			}
			if location.Scope != "platform" {
				return ErrResourceObjectStorageUnknown
			}
		}
		object = resourceObjectFromResource(&source)
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(object).Error; err != nil {
			return err
		}
		if err := lockReadyResourceObject(tx, object.ID); err != nil {
			return err
		}
		if err := tx.Model(&source).Update("object_id", object.ID).Error; err != nil {
			return err
		}
		return tx.First(object, "id = ?", object.ID).Error
	})
	if err == nil {
		resource.ObjectID = object.ID
	}
	return object, err
}

func resourceObjectFromResource(source *model.Resource) *model.ResourceObject {
	return &model.ResourceObject{ID: ResourceObjectIdentity(source), Status: "ready", ResourceID: source.ID, Provider: source.Provider, Endpoint: source.Endpoint, Bucket: source.Bucket, StorageSettingID: source.StorageSettingID, ObjectKey: source.ObjectKey, ContentSHA256: source.ContentSHA256, Size: source.Size, MimeType: source.MimeType, Kind: source.Kind, Width: source.Width, Height: source.Height, DurationMs: source.DurationMs, ETag: source.ETag, PlaybackStatus: source.PlaybackStatus, PlaybackObjectKey: source.PlaybackObjectKey, ThumbnailStatus: source.ThumbnailStatus, ThumbnailMimeType: source.ThumbnailMimeType, ThumbnailSize: source.ThumbnailSize, ThumbnailWidth: source.ThumbnailWidth, ThumbnailHeight: source.ThumbnailHeight}
}

// 写入同一行使 SQLite 和 PostgreSQL 都把领取、保留与删除串行裁决；不能仅先读后写。
func lockReadyResourceObject(tx *gorm.DB, id string) error {
	result := tx.Model(&model.ResourceObject{}).Where("id = ? AND status = ?", id, "ready").Update("updated_at", time.Now())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrResourceObjectUnavailable
	}
	return nil
}

func (r *Repository) CloneResourceObjectForUser(source *model.Resource, userID, newResourceID string) (*model.Resource, error) {
	if source == nil || source.ObjectID == "" {
		return nil, ErrResourceObjectUnavailable
	}
	return r.CloneResourceObject(userID, newResourceID, source.ObjectID)
}

// CloneResourceObject 只能由已验证快照／保留引用的业务事务调用，不是通过任意对象 ID 领取的公共接口。
func (r *Repository) CloneResourceObject(userID, newResourceID, objectID string) (*model.Resource, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(newResourceID) == "" {
		return nil, ErrResourceObjectUnavailable
	}
	var resource *model.Resource
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockReadyResourceObject(tx, objectID); err != nil {
			return err
		}
		object, err := New(tx).ResourceObject(objectID)
		if err != nil {
			return err
		}
		resource = ResourceFromObject(object)
		resource.ID = newResourceID
		resource.UserID = userID
		return tx.Create(resource).Error
	})
	return resource, err
}

func ResourceFromObject(object *model.ResourceObject) *model.Resource {
	return &model.Resource{ID: object.ResourceID, ObjectID: object.ID, Status: model.ResourceStatusReady, Provider: firstResourceProvider(object.Provider), Endpoint: object.Endpoint, Bucket: object.Bucket, StorageSettingID: object.StorageSettingID, ObjectKey: object.ObjectKey, ContentSHA256: object.ContentSHA256, Size: object.Size, MimeType: object.MimeType, Kind: object.Kind, Width: object.Width, Height: object.Height, DurationMs: object.DurationMs, ETag: object.ETag, PlaybackStatus: object.PlaybackStatus, PlaybackObjectKey: object.PlaybackObjectKey, ThumbnailStatus: object.ThumbnailStatus, ThumbnailMimeType: object.ThumbnailMimeType, ThumbnailSize: object.ThumbnailSize, ThumbnailWidth: object.ThumbnailWidth, ThumbnailHeight: object.ThumbnailHeight}
}

// ResolveResourceObject 保留资源的业务 ID 和归属，只替换可信物理位置与派生文件信息。
func (r *Repository) ResolveResourceObject(resource *model.Resource) error {
	if resource == nil || resource.ObjectID == "" {
		return nil
	}
	object, err := r.ResourceObject(resource.ObjectID)
	if err != nil {
		return err
	}
	return applyResourceObject(resource, object)
}

func applyResourceObject(resource *model.Resource, object *model.ResourceObject) error {
	if object.Status != "ready" {
		return ErrResourceObjectUnavailable
	}
	id, owner, created, updated, uploadKey := resource.ID, resource.UserID, resource.CreatedAt, resource.UpdatedAt, resource.UploadKey
	*resource = *ResourceFromObject(object)
	resource.ID, resource.UserID, resource.CreatedAt, resource.UpdatedAt, resource.UploadKey = id, owner, created, updated, uploadKey
	return nil
}

func (r *Repository) PinResourceObject(pin *model.ResourceObjectPin) error {
	if pin == nil {
		return ErrResourceObjectUnavailable
	}
	return r.PinResourceObjects([]model.ResourceObjectPin{*pin})
}

func (r *Repository) ReleaseResourceObjectPins(ownerID string, ids []string) error {
	return r.db.Where("owner_id = ? AND id IN ?", ownerID, ids).Delete(&model.ResourceObjectPin{}).Error
}

// WithResourceObjectDeletion 先在对象锁内检查全局引用并提交 deleting，再执行存储删除。
// 崩溃或部分文件删除失败时保持 deleting，允许 worker 重试，但绝不重新开放领取已缺字节的对象。
// 无 ObjectID 的旧测试／私人 OSS 仍沿用原路径；已对象化的旧 Outbox 也通过稳定身份找到对象。
func (r *Repository) WithResourceObjectDeletion(resource *model.Resource, remove func(*model.Resource) error) error {
	if resource == nil {
		return ErrResourceObjectUnavailable
	}
	if resource.ObjectID == "" && !r.db.Migrator().HasTable(&model.ResourceObject{}) {
		count, err := r.ResourceStorageReferenceCount(resource, []string{resource.ID})
		if err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		return remove(resource)
	}
	var pending *model.Resource
	var deletingID string
	err := r.db.Transaction(func(tx *gorm.DB) error {
		objectID := resource.ObjectID
		if objectID == "" {
			objectID = ResourceObjectIdentity(resource)
		}
		var object model.ResourceObject
		err := tx.First(&object, "id = ?", objectID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && resource.ObjectID == "" {
			// 迁移前排队的派生文件任务没有对象 ID，也必须归并到原片的对象锁。
			err = tx.Where("endpoint = ? AND bucket = ? AND COALESCE(NULLIF(provider, ''), 'local') = ?", resource.Endpoint, resource.Bucket, firstResourceProvider(resource.Provider)).Where("object_key = ? OR object_key = ? OR playback_object_key = ?", resource.ObjectKey, strings.TrimSuffix(resource.ObjectKey, ".thumb-v1.jpg"), resource.ObjectKey).First(&object).Error
			if err == nil {
				objectID = object.ID
			}
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if resource.ObjectID != "" {
				return ErrResourceObjectUnavailable
			}
			count, countErr := New(tx).ResourceStorageReferenceCount(resource, []string{resource.ID})
			if countErr != nil {
				return countErr
			}
			if count > 0 {
				return nil
			}
			pending = resource
			return nil
		}
		if err != nil {
			return err
		}
		if object.Status == "deleted" {
			return nil
		}
		locked := tx.Model(&model.ResourceObject{}).Where("id = ? AND status IN ?", objectID, []string{"ready", "deleting"}).Update("updated_at", time.Now())
		if locked.Error != nil {
			return locked.Error
		}
		if locked.RowsAffected != 1 {
			return ErrResourceObjectUnavailable
		}
		source := ResourceFromObject(&object)
		count, err := New(tx).ResourceStorageReferenceCount(source, []string{resource.ID})
		if err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		var pins int64
		if err := tx.Model(&model.ResourceObjectPin{}).Where("object_id = ? AND expires_at > ?", objectID, time.Now()).Count(&pins).Error; err != nil {
			return err
		}
		if pins > 0 {
			return ErrResourceObjectRetained
		}
		if err := tx.Model(&object).Update("status", "deleting").Error; err != nil {
			return err
		}
		pending = source
		deletingID = objectID
		return nil
	})
	if err != nil || pending == nil {
		return err
	}
	if err := remove(pending); err != nil {
		return err
	}
	if deletingID == "" {
		return nil
	}
	return r.db.Model(&model.ResourceObject{}).Where("id = ? AND status = ?", deletingID, "deleting").Update("status", "deleted").Error
}

func firstResourceProvider(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return "local"
	}
	return provider
}
