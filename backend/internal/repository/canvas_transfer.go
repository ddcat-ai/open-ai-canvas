package repository

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) TransferInstanceID(candidate string) (string, error) {
	encoded, _ := json.Marshal(candidate)
	setting := model.SystemSetting{Key: "canvas_transfer_instance_id", ValueJSON: string(encoded)}
	if err := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&setting).Error; err != nil {
		return "", err
	}
	value, err := r.SystemSetting(setting.Key)
	if err != nil {
		return "", err
	}
	var instanceID string
	if err := json.Unmarshal([]byte(value.ValueJSON), &instanceID); err != nil || instanceID == "" {
		return "", gorm.ErrInvalidData
	}
	return instanceID, nil
}

func (r *Repository) CanvasTransferExport(id string, lock bool) (*model.CanvasTransferExport, error) {
	var record model.CanvasTransferExport
	query := r.db.Where("id = ?", id)
	if lock && r.Dialect() == "postgres" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if lock && r.Dialect() != "postgres" {
		if err := query.Model(&model.CanvasTransferExport{}).UpdateColumn("enabled", gorm.Expr("enabled")).Error; err != nil {
			return nil, err
		}
	}
	if err := query.First(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func (r *Repository) CanvasTransferImport(userID, id string, lock bool) (*model.CanvasTransferImport, error) {
	var record model.CanvasTransferImport
	query := r.db.Where("id = ? AND user_id = ?", id, userID)
	if lock && r.Dialect() == "postgres" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if lock && r.Dialect() != "postgres" {
		if err := query.Model(&model.CanvasTransferImport{}).UpdateColumn("status", gorm.Expr("status")).Error; err != nil {
			return nil, err
		}
	}
	if err := query.First(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func (r *Repository) CanvasTransferImportByRequest(userID, requestID string) (*model.CanvasTransferImport, error) {
	var record model.CanvasTransferImport
	if err := r.db.Where("user_id = ? AND request_id = ?", userID, requestID).First(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func (r *Repository) CanvasTransferImports(userID string) ([]model.CanvasTransferImport, error) {
	var records []model.CanvasTransferImport
	err := r.db.Where("user_id = ? AND expires_at > ?", userID, time.Now()).Order("created_at DESC").Limit(30).Find(&records).Error
	return records, err
}

// 仅释放本导出包的 pin，不能按账号清空其他导出包和正在导入的预留。
func (r *Repository) DisableCanvasTransferExport(userID, id string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		repo := New(tx)
		record, err := repo.CanvasTransferExport(id, true)
		if err != nil {
			return err
		}
		if record.UserID != userID {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Model(record).Update("enabled", false).Error; err != nil {
			return err
		}
		var snapshot struct {
			Projects []map[string]any `json:"projects"`
		}
		if err := json.Unmarshal([]byte(record.SnapshotJSON), &snapshot); err != nil {
			return err
		}
		projects := []map[string]any{}
		for _, project := range snapshot.Projects {
			projects = append(projects, map[string]any{"id": project["id"], "title": project["title"]})
		}
		compact, _ := json.Marshal(map[string]any{"projects": projects, "assets": []any{}, "files": []any{}})
		if err := tx.Model(record).Updates(map[string]any{"snapshot_json": string(compact), "resources_json": "{}"}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&model.ResourceObjectPin{}) {
			return tx.Where("owner_id = ? AND id LIKE ?", userID, id+":%").Delete(&model.ResourceObjectPin{}).Error
		}
		return nil
	})
}

func (r *Repository) TransferAssetVersion(assetID, versionID string) (*model.AssetVersion, error) {
	var record model.AssetVersion
	if err := r.db.Where("id = ? AND asset_id = ?", versionID, assetID).First(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func (r *Repository) TransferVersionsForUserIDs(userID string, assetIDs, ids []string) ([]model.AssetVersion, error) {
	var records []model.AssetVersion
	if len(ids) == 0 || len(assetIDs) == 0 {
		return records, nil
	}
	err := r.db.Model(&model.AssetVersion{}).Select("asset_versions.*").Joins("JOIN assets ON assets.id = asset_versions.asset_id").Where("assets.user_id = ? AND asset_versions.asset_id IN ? AND asset_versions.id IN ?", userID, assetIDs, ids).Order("asset_versions.asset_id, asset_versions.version").Find(&records).Error
	return records, err
}

func (r *Repository) TransferVoiceBindingsByVersionIDs(ids []string) ([]model.CharacterVoiceBinding, error) {
	var records []model.CharacterVoiceBinding
	if len(ids) == 0 {
		return records, nil
	}
	err := r.db.Where("asset_version_id IN ?", ids).Find(&records).Error
	return records, err
}

func (r *Repository) UpdateCanvasTransferImport(record *model.CanvasTransferImport) error {
	return r.db.Model(&model.CanvasTransferImport{}).Where("id = ? AND user_id = ?", record.ID, record.UserID).Updates(map[string]any{"status": record.Status, "snapshot_json": record.SnapshotJSON, "resources_json": record.ResourcesJSON, "identity_json": record.IdentityJSON, "result_json": record.ResultJSON, "error": record.Error, "error_reason": record.ErrorReason, "target_json": record.TargetJSON, "updated_at": time.Now()}).Error
}

func (r *Repository) TransferImportsForExport(exportID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.CanvasTransferImport{}).Where("export_id = ? AND status = ?", strings.TrimSpace(exportID), "succeeded").Count(&count).Error
	return count, err
}

func (r *Repository) WithCanvasTransferStorageLock(userID string, fn func(*Repository) error) error {
	return r.Transaction(func(tx *Repository) error {
		if err := lockUploadStorage(tx.db, userID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (r *Repository) CanvasTransferExports(userID string) ([]model.CanvasTransferExport, error) {
	var records []model.CanvasTransferExport
	err := r.db.Where("user_id = ? AND expires_at > ?", userID, time.Now()).Order("created_at DESC").Limit(30).Find(&records).Error
	return records, err
}

func (r *Repository) CountActiveCanvasTransferImports(userID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.CanvasTransferImport{}).Where("user_id = ? AND expires_at > ? AND status IN ?", userID, time.Now(), []string{"prepared", "importing", "failed"}).Count(&count).Error
	return count, err
}

func (r *Repository) CanvasTransferMetadataBytes(userID string) (int64, error) {
	length := func(field string) string {
		if r.Dialect() == "postgres" {
			return "octet_length(COALESCE(" + field + ", ''))"
		}
		return "length(CAST(COALESCE(" + field + ", '') AS BLOB))"
	}
	var total int64
	query := `SELECT (SELECT COALESCE(SUM(` + length("snapshot_json") + ` + ` + length("resources_json") + `),0) FROM canvas_transfer_exports WHERE user_id = ? AND expires_at > ?) + (SELECT COALESCE(SUM(` + length("snapshot_json") + ` + ` + length("identity_json") + ` + ` + length("result_json") + `),0) FROM canvas_transfer_imports WHERE user_id = ? AND expires_at > ?)`
	err := r.db.Raw(query, userID, time.Now(), userID, time.Now()).Scan(&total).Error
	return total, err
}

func (r *Repository) CleanupCanvasTransfers(before time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for _, entity := range []any{&model.CanvasTransferExport{}, &model.CanvasTransferImport{}} {
			if tx.Migrator().HasTable(entity) {
				if err := tx.Where("expires_at <= ?", before).Delete(entity).Error; err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable(&model.ResourceObjectPin{}) {
			return tx.Where("expires_at <= ?", time.Now()).Delete(&model.ResourceObjectPin{}).Error
		}
		return nil
	})
}
