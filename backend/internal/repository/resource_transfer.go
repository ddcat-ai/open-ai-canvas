package repository

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrTransferResourcePending = errors.New("导出资源尚未上传完成")

// ResourceTransferError 仅携带已鉴权批次的失败资源标识，供业务层生成节点定位与安全提示。
type ResourceTransferError struct {
	ResourceID string
	Cause      error
}

func (e *ResourceTransferError) Error() string { return e.Cause.Error() }
func (e *ResourceTransferError) Unwrap() error { return e.Cause }

func (r *Repository) StorageLocationsByIDs(ids []string) ([]model.StorageLocation, error) {
	var locations []model.StorageLocation
	if len(ids) == 0 {
		return locations, nil
	}
	err := r.db.Where("id IN ?", ids).Find(&locations).Error
	return locations, err
}

// BindUntrackedResourceStorages 只批量修复已证明属于同一平台位置的空绑定，逐行条件固定原物理身份。
func (r *Repository) BindUntrackedResourceStorages(resources []model.Resource, locationID string) error {
	if locationID == "" {
		return ErrResourceObjectStorageUnknown
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(resources); start += 200 {
			batch := resources[start:min(start+200, len(resources))]
			conditions, args := []string{}, []any{}
			for _, row := range batch {
				conditions = append(conditions, "(id = ? AND user_id = ? AND provider = ? AND endpoint = ? AND bucket = ? AND object_key = ? AND status = ? AND COALESCE(storage_setting_id, '') = '' AND COALESCE(object_id, '') = '')")
				args = append(args, row.ID, row.UserID, row.Provider, row.Endpoint, row.Bucket, row.ObjectKey, model.ResourceStatusReady)
			}
			updated := tx.Model(&model.Resource{}).Where(strings.Join(conditions, " OR "), args...).Update("storage_setting_id", locationID)
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != int64(len(batch)) {
				return &ResourceTransferError{batch[0].ID, ErrResourceObjectUnavailable}
			}
		}
		return nil
	})
}

// ResourcesForTransfer 批量校验导出归属；站内导出同时准备共享对象，失败时整批回滚。
func (r *Repository) ResourcesForTransfer(userID string, ids []string, internal bool) ([]model.Resource, error) {
	unique := map[string]bool{}
	ordered := []string{}
	for _, id := range ids {
		if !unique[id] {
			unique[id] = true
			ordered = append(ordered, id)
		}
	}
	sort.Strings(ordered)
	// A concurrent thumbnail write can invalidate SQLite's read snapshot.
	// Retry the entire rolled-back transaction with a fresh result slice.
	for attempt := 0; ; attempt++ {
		rows, err := r.transferResourceBatch(userID, ordered, internal)
		var busy sqlite3.Error
		if err == nil || attempt >= 5 || r.Dialect() != "sqlite" || !errors.As(err, &busy) || (busy.Code != sqlite3.ErrBusy && busy.Code != sqlite3.ErrLocked) {
			return rows, err
		}
		time.Sleep(time.Duration(20*(1<<attempt)) * time.Millisecond)
	}
}

func (r *Repository) transferResourceBatch(userID string, ordered []string, internal bool) ([]model.Resource, error) {
	resources := []model.Resource{}
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 分块限制 SQL 参数数量，查询次数随批次数增长，不随单个文件增长。
		const batchSize = 200
		for start := 0; start < len(ordered); start += batchSize {
			batch := ordered[start:min(start+batchSize, len(ordered))]
			rows, err := New(tx).ResourcesForUserIDs(userID, batch)
			if err != nil {
				return err
			}
			if len(rows) != len(batch) {
				found := map[string]bool{}
				for _, row := range rows {
					found[row.ID] = true
				}
				for _, id := range batch {
					if !found[id] {
						return &ResourceTransferError{id, gorm.ErrRecordNotFound}
					}
				}
			}
			for _, row := range rows {
				if row.Status != model.ResourceStatusReady {
					return &ResourceTransferError{row.ID, ErrTransferResourcePending}
				}
			}
			resources = append(resources, rows...)
		}
		// 不同账号的资源 ID 不同，但物理对象可能相同；跨批次也按物理身份固定锁顺序。
		identity := func(resource *model.Resource) string {
			if resource.ObjectID != "" {
				return resource.ObjectID
			}
			return ResourceObjectIdentity(resource)
		}
		sort.Slice(resources, func(i, j int) bool { return identity(&resources[i]) < identity(&resources[j]) })
		for start := 0; start < len(resources); start += batchSize {
			if err := prepareTransferObjects(tx, resources[start:min(start+batchSize, len(resources))], internal); err != nil {
				return err
			}
		}
		return nil
	})
	return resources, err
}

func prepareTransferObjects(tx *gorm.DB, rows []model.Resource, internal bool) error {
	objectIDs := map[string]bool{}
	newObjects := map[string]model.ResourceObject{}
	locations, localKeys := []string{}, []string{}
	for _, row := range rows {
		if row.ObjectID != "" {
			objectIDs[row.ObjectID] = true
		} else if internal {
			if row.ObjectKey == "" {
				return &ResourceTransferError{row.ID, ErrResourceObjectUnavailable}
			}
			object := resourceObjectFromResource(&row)
			newObjects[object.ID] = *object
			objectIDs[object.ID] = true
			if firstResourceProvider(row.Provider) == "local" {
				localKeys = append(localKeys, row.ObjectKey)
			} else {
				locations = append(locations, row.StorageSettingID)
			}
		}
	}
	if len(locations) > 0 {
		var storage []model.StorageLocation
		if err := tx.Where("id IN ?", locations).Find(&storage).Error; err != nil {
			return err
		}
		allowed := map[string]string{}
		for _, location := range storage {
			allowed[location.ID] = location.Scope
		}
		for _, row := range rows {
			if row.ObjectID != "" || firstResourceProvider(row.Provider) == "local" {
				continue
			}
			if allowed[row.StorageSettingID] == "user" {
				return &ResourceTransferError{row.ID, ErrResourceObjectNotTransferable}
			}
			if allowed[row.StorageSettingID] != "platform" {
				return &ResourceTransferError{row.ID, ErrResourceObjectStorageUnknown}
			}
		}
	}
	if len(localKeys) > 0 && tx.Migrator().HasTable(&model.ResourceOffloadJob{}) {
		var pending []string
		if err := tx.Model(&model.ResourceOffloadJob{}).Where("local_object_key IN ? AND status IN ?", localKeys, []model.ResourceOffloadStatus{model.ResourceOffloadStatusPending, model.ResourceOffloadStatusProcessing, model.ResourceOffloadStatusFailed}).Distinct().Pluck("local_object_key", &pending).Error; err != nil {
			return err
		}
		for _, key := range pending {
			for _, row := range rows {
				if row.ObjectID == "" && row.ObjectKey == key && firstResourceProvider(row.Provider) == "local" {
					return &ResourceTransferError{row.ID, ErrResourceObjectOffloadPending}
				}
			}
		}
	}
	ids := make([]string, 0, len(objectIDs))
	for id := range objectIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil
	}
	created := []model.ResourceObject{}
	for _, id := range ids {
		if object, ok := newObjects[id]; ok {
			created = append(created, object)
		}
	}
	if len(created) > 0 {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&created).Error; err != nil {
			return err
		}
	}
	var objects []model.ResourceObject
	query := tx.Where("id IN ?", ids).Order("id")
	if internal {
		// 固定锁顺序，并与删除、领取使用相同的对象行锁。
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Find(&objects).Error; err != nil {
		return err
	}
	if internal {
		locked := tx.Model(&model.ResourceObject{}).Where("id IN ? AND status = ?", ids, "ready").Update("updated_at", time.Now())
		if locked.Error != nil {
			return locked.Error
		}
		if locked.RowsAffected != int64(len(ids)) {
			for _, row := range rows {
				id := row.ObjectID
				if id == "" {
					id = ResourceObjectIdentity(&row)
				}
				ready := false
				for _, object := range objects {
					if object.ID == id && object.Status == "ready" {
						ready = true
						break
					}
				}
				if !ready {
					return &ResourceTransferError{row.ID, ErrResourceObjectUnavailable}
				}
			}
			return ErrResourceObjectUnavailable
		}
	}
	byID := map[string]*model.ResourceObject{}
	for i := range objects {
		byID[objects[i].ID] = &objects[i]
	}
	bindIDs, arguments := []string{}, []any{}
	bindConditions, bindArguments := []string{}, []any{}
	var expression strings.Builder
	expression.WriteString("CASE id")
	for i := range rows {
		id := rows[i].ObjectID
		if id == "" && internal {
			id = ResourceObjectIdentity(&rows[i])
			bindIDs = append(bindIDs, rows[i].ID)
			expression.WriteString(" WHEN ? THEN ?")
			arguments = append(arguments, rows[i].ID, id)
			// 使用投影前的读取快照做逐行 CAS，迁移或重新绑定后不能再挂回旧文件。
			row := rows[i]
			bindConditions = append(bindConditions, "(id = ? AND user_id = ? AND COALESCE(provider, '') = ? AND COALESCE(endpoint, '') = ? AND COALESCE(bucket, '') = ? AND object_key = ? AND COALESCE(storage_setting_id, '') = ? AND status = ? AND COALESCE(object_id, '') = '')")
			bindArguments = append(bindArguments, row.ID, row.UserID, row.Provider, row.Endpoint, row.Bucket, row.ObjectKey, row.StorageSettingID, model.ResourceStatusReady)
		}
		if id != "" {
			object := byID[id]
			if object == nil {
				return &ResourceTransferError{rows[i].ID, ErrResourceObjectUnavailable}
			}
			if err := applyResourceObject(&rows[i], object); err != nil {
				return &ResourceTransferError{rows[i].ID, err}
			}
		}
	}
	if len(bindIDs) > 0 {
		expression.WriteString(" ELSE object_id END")
		bound := tx.Model(&model.Resource{}).Where(strings.Join(bindConditions, " OR "), bindArguments...).Update("object_id", gorm.Expr(expression.String(), arguments...))
		if bound.Error != nil {
			return bound.Error
		}
		if bound.RowsAffected != int64(len(bindIDs)) {
			return ErrResourceObjectUnavailable
		}
	}
	return nil
}

// PinResourceObjects 在共享删除锁下批量保留对象，避免导出对每个文件单独往返数据库。
func (r *Repository) PinResourceObjects(pins []model.ResourceObjectPin) error {
	ids := []string{}
	seen := map[string]bool{}
	for _, pin := range pins {
		if pin.ID == "" || pin.ObjectID == "" || pin.OwnerID == "" || !pin.ExpiresAt.After(time.Now()) {
			return ErrResourceObjectUnavailable
		}
		if !seen[pin.ObjectID] {
			seen[pin.ObjectID] = true
			ids = append(ids, pin.ObjectID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	return r.db.Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(ids); start += 200 {
			batch := ids[start:min(start+200, len(ids))]
			var objects []model.ResourceObject
			if err := tx.Select("id").Where("id IN ?", batch).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&objects).Error; err != nil {
				return err
			}
			locked := tx.Model(&model.ResourceObject{}).Where("id IN ? AND status = ?", batch, "ready").Update("updated_at", time.Now())
			if locked.Error != nil {
				return locked.Error
			}
			if locked.RowsAffected != int64(len(batch)) {
				return ErrResourceObjectUnavailable
			}
		}
		return tx.CreateInBatches(&pins, 200).Error
	})
}
