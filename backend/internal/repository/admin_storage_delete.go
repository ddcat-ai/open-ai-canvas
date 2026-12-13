package repository

import (
	"errors"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAdminResourceDeleteChanged = errors.New("待删除的资源已变化，请刷新后重试")
var ErrAdminResourceStillReferenced = errors.New("资源仍被引用，无法删除")
var ErrAdminResourceAuditMismatch = errors.New("资源删除记录不一致，请刷新后重试")

func (r *Repository) AdminResourcesByIDs(ids []string) ([]model.Resource, error) {
	if len(ids) == 0 {
		return []model.Resource{}, nil
	}
	var resources []model.Resource
	err := r.db.Where("id IN ?", ids).Find(&resources).Error
	return resources, err
}

func (r *Repository) AnnouncementResourceReferences(resourceIDs []string) ([]ResourceDirectReference, error) {
	if len(resourceIDs) == 0 {
		return []ResourceDirectReference{}, nil
	}
	var announcements []model.Announcement
	if err := r.db.Where("image_resource_id IN ?", resourceIDs).Find(&announcements).Error; err != nil {
		return nil, err
	}
	result := make([]ResourceDirectReference, 0, len(announcements))
	for _, announcement := range announcements {
		result = append(result, ResourceDirectReference{Kind: "公告", ID: announcement.ID, Title: announcement.Title, ResourceID: announcement.ImageResourceID})
	}
	return result, nil
}

func (r *Repository) DeleteAdminResources(resources []model.Resource, deletionJobs []model.ResourceDeletionJob, audits []model.AdminAuditEvent) error {
	if len(resources) == 0 {
		return nil
	}
	if len(audits) != len(resources) {
		return ErrAdminResourceAuditMismatch
	}
	resourceIDs := make([]string, 0, len(resources))
	for _, resource := range resources {
		resourceIDs = append(resourceIDs, resource.ID)
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := New(tx).RequireNoCanvasHistoryReferences(resourceIDs); err != nil {
			return err
		}
		videoReferences, err := New(tx).VideoReplicationResourceReferences("", resourceIDs)
		if err != nil {
			return err
		}
		if len(videoReferences) > 0 {
			return ErrAdminResourceStillReferenced
		}
		logReferences, err := New(tx).APICallLogResourceReferences("", resourceIDs)
		if err != nil {
			return err
		}
		if len(logReferences) > 0 {
			return ErrAdminResourceStillReferenced
		}
		clipReferences, err := New(tx).ShopClipResourceReferences("", resourceIDs)
		if err != nil {
			return err
		}
		if len(clipReferences) > 0 {
			return ErrAdminResourceStillReferenced
		}
		var current []model.Resource
		query := tx.Where("id IN ?", resourceIDs)
		if r.Dialect() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := query.Find(&current).Error; err != nil {
			return err
		}
		if len(current) != len(resources) {
			return ErrAdminResourceDeleteChanged
		}
		if err := New(tx).requireNoTaskResourceReferences(current); err != nil {
			if errors.Is(err, ErrResourceCleanupStillReferenced) {
				return ErrAdminResourceStillReferenced
			}
			return err
		}
		for _, check := range []struct {
			model any
			query string
		}{
			{&model.Announcement{}, "image_resource_id IN ?"},
			{&model.AssetRepresentation{}, "resource_id IN ?"},
			{&model.VoiceProfile{}, "sample_resource_id IN ?"},
			{&model.ShotArtifact{}, "resource_id IN ?"},
		} {
			var count int64
			if err := tx.Model(check.model).Where(check.query, resourceIDs).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrAdminResourceStillReferenced
			}
		}
		if err := tx.Where("resource_id IN ?", resourceIDs).Delete(&model.ArkPrivateAssetBinding{}).Error; err != nil {
			return err
		}
		if err := tx.Where("resource_id IN ?", resourceIDs).Delete(&model.AnnouncementImageDraft{}).Error; err != nil {
			return err
		}
		if len(deletionJobs) > 0 {
			if err := tx.Create(&deletionJobs).Error; err != nil {
				return err
			}
		}
		deleted := tx.Where("id IN ?", resourceIDs).Delete(&model.Resource{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected != int64(len(resourceIDs)) {
			return ErrAdminResourceDeleteChanged
		}
		if len(audits) > 0 {
			if err := tx.Create(&audits).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
