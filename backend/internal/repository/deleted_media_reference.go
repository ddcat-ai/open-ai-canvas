package repository

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrOriginalMediaDeleted = errors.New("原作品素材已彻底删除")

func recordDeletedMedia(tx *gorm.DB, userID string, assetIDs, resourceIDs []string) error {
	rows := make([]model.DeletedMediaReference, 0, len(assetIDs)+len(resourceIDs))
	for _, id := range assetIDs {
		rows = append(rows, model.DeletedMediaReference{UserID: userID, Kind: model.DeletedMediaAsset, ID: id})
	}
	for _, id := range resourceIDs {
		rows = append(rows, model.DeletedMediaReference{UserID: userID, Kind: model.DeletedMediaResource, ID: id})
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 100).Error
}

func (r *Repository) RequireOriginalMediaNotDeleted(userID, assetID, resourceID string) error {
	var deleted model.DeletedMediaReference
	err := r.db.Where("user_id = ? AND ((kind = ? AND id = ?) OR (kind = ? AND id = ?))", userID,
		model.DeletedMediaAsset, assetID, model.DeletedMediaResource, resourceID).Take(&deleted).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrOriginalMediaDeleted
}

func (r *Repository) CreateRecoveredResource(resource *model.Resource, assetID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, resource.UserID); err != nil {
			return err
		}
		if err := New(tx).RequireOriginalMediaNotDeleted(resource.UserID, assetID, resource.ID); err != nil {
			return err
		}
		return tx.Create(resource).Error
	})
}

// Hold the deletion lock while a recovered local file is published at its existing object key.
func (r *Repository) PublishRecoveredResourceObject(resource *model.Resource, assetID string, publish func() error) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, resource.UserID); err != nil {
			return err
		}
		if err := New(tx).RequireOriginalMediaNotDeleted(resource.UserID, assetID, resource.ID); err != nil {
			return err
		}
		var existing model.Resource
		if err := tx.Take(&existing, "id = ? AND user_id = ? AND status = ? AND provider = ? AND object_key = ?", resource.ID, resource.UserID, model.ResourceStatusReady, "local", resource.ObjectKey).Error; err != nil {
			return err
		}
		return publish()
	})
}
