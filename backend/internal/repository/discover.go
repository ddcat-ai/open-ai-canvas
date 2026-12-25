package repository

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DiscoverCanvasFilter struct {
	Category string
	Query    string
	Status   string
	Sort     string
}

func discoverCanvasFilteredQuery(query *gorm.DB, filter DiscoverCanvasFilter, publishedOnly bool) *gorm.DB {
	query = query.Where("deleted_at IS NULL")
	if publishedOnly {
		query = query.Where("status = ?", model.DiscoverCanvasStatusPublished)
	} else if status := strings.TrimSpace(filter.Status); status != "" && status != "all" {
		query = query.Where("status = ?", status)
	}
	if category := strings.TrimSpace(filter.Category); category != "" && category != "all" && category != "全部" {
		query = query.Where("category = ?", category)
	}
	if value := strings.ToLower(strings.TrimSpace(filter.Query)); value != "" {
		pattern := "%" + escapeLikeValue(value) + "%"
		query = query.Where("LOWER(title) LIKE ? ESCAPE '\\' OR LOWER(description) LIKE ? ESCAPE '\\' OR LOWER(tags_json) LIKE ? ESCAPE '\\'", pattern, pattern, pattern)
	}
	return query
}

func discoverOrderClause(sortKey string, publishedOnly bool) string {
	switch strings.TrimSpace(sortKey) {
	case "clones":
		return "clone_count DESC, sort_order DESC, published_at DESC, created_at DESC"
	case "likes":
		return "like_count DESC, sort_order DESC, published_at DESC, created_at DESC"
	case "latest":
		if publishedOnly {
			return "published_at DESC, created_at DESC"
		}
		return "updated_at DESC, created_at DESC"
	default:
		if publishedOnly {
			return "sort_order DESC, published_at DESC, created_at DESC"
		}
		return "sort_order DESC, updated_at DESC, created_at DESC"
	}
}

func (r *Repository) DiscoverCanvasesPage(page int, pageSize int, filter DiscoverCanvasFilter, publishedOnly bool) ([]model.DiscoverCanvas, int64, error) {
	var items []model.DiscoverCanvas
	var total int64
	query := discoverCanvasFilteredQuery(r.db.Model(&model.DiscoverCanvas{}), filter, publishedOnly)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order(discoverOrderClause(filter.Sort, publishedOnly)).
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error
	return items, total, err
}

func (r *Repository) DiscoverCanvasCategories(publishedOnly bool) ([]UserAssetFacetRow, error) {
	var rows []UserAssetFacetRow
	query := discoverCanvasFilteredQuery(r.db.Model(&model.DiscoverCanvas{}), DiscoverCanvasFilter{}, publishedOnly)
	err := query.Select("category AS key, COUNT(*) AS count").Group("category").Scan(&rows).Error
	return rows, err
}

func (r *Repository) DiscoverCanvasByID(id string) (*model.DiscoverCanvas, error) {
	var item model.DiscoverCanvas
	if err := r.db.Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repository) CreateDiscoverCanvas(item *model.DiscoverCanvas) error {
	return r.db.Create(item).Error
}

var allowedDiscoverCanvasUpdateColumns = map[string]struct{}{
	"title":                      {},
	"description":                {},
	"category":                   {},
	"tags_json":                  {},
	"snapshot_payload_json":      {},
	"snapshot_resource_ids_json": {},
	"node_count":                 {},
	"asset_count":                {},
	"total_bytes":                {},
	"cover_resource_id":          {},
	"sort_order":                 {},
	"status":                     {},
	"published_at":               {},
	"updated_at":                 {},
}

func (r *Repository) UpdateDiscoverCanvasFields(id string, fields map[string]any) error {
	if len(fields) == 0 {
		return errors.New("no discover canvas fields to update")
	}
	for key := range fields {
		if _, ok := allowedDiscoverCanvasUpdateColumns[key]; !ok {
			return fmt.Errorf("discover canvas field %q is not updatable", key)
		}
	}
	res := r.db.Model(&model.DiscoverCanvas{}).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) SoftDeleteDiscoverCanvas(id string, deletedAt time.Time) error {
	res := r.db.Model(&model.DiscoverCanvas{}).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(map[string]any{"deleted_at": &deletedAt, "updated_at": deletedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) IncrementDiscoverCanvasViews(id string) error {
	return r.db.Model(&model.DiscoverCanvas{}).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error
}

func (r *Repository) DiscoverLikedMap(userID string, discoverIDs []string) (map[string]bool, error) {
	result := make(map[string]bool, len(discoverIDs))
	if strings.TrimSpace(userID) == "" || len(discoverIDs) == 0 {
		return result, nil
	}
	var rows []model.DiscoverCanvasLike
	if err := r.db.Select("discover_id").Where("user_id = ? AND discover_id IN ?", userID, discoverIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.DiscoverID] = true
	}
	return result, nil
}

func (r *Repository) ToggleDiscoverCanvasLike(discoverID string, userID string, newLikeID string) (bool, int64, error) {
	var liked bool
	var likeCount int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var item model.DiscoverCanvas
		if err := tx.Where("id = ? AND status = ? AND deleted_at IS NULL", discoverID, model.DiscoverCanvasStatusPublished).First(&item).Error; err != nil {
			return err
		}
		var existing model.DiscoverCanvasLike
		findErr := tx.Where("discover_id = ? AND user_id = ?", discoverID, userID).First(&existing).Error
		switch {
		case findErr == nil:
			res := tx.Delete(&existing)
			if res.Error != nil {
				return res.Error
			}
			liked = false
			if res.RowsAffected > 0 {
				if err := tx.Model(&model.DiscoverCanvas{}).
					Where("id = ?", discoverID).
					UpdateColumn("like_count", gorm.Expr("CASE WHEN like_count > 0 THEN like_count - 1 ELSE 0 END")).Error; err != nil {
					return err
				}
			}
		case errors.Is(findErr, gorm.ErrRecordNotFound):
			like := &model.DiscoverCanvasLike{
				ID:         newLikeID,
				DiscoverID: discoverID,
				UserID:     userID,
				CreatedAt:  time.Now().UTC(),
			}
			res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "discover_id"}, {Name: "user_id"}}, DoNothing: true}).Create(like)
			if res.Error != nil {
				return res.Error
			}
			liked = true
			if res.RowsAffected > 0 {
				if err := tx.Model(&model.DiscoverCanvas{}).
					Where("id = ?", discoverID).
					UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error; err != nil {
					return err
				}
			}
		default:
			return findErr
		}
		return tx.Model(&model.DiscoverCanvas{}).Select("like_count").Where("id = ?", discoverID).Scan(&likeCount).Error
	})
	return liked, likeCount, err
}

func (r *Repository) DiscoverProtectedResourceIDs() (map[string]struct{}, error) {
	var rows []model.DiscoverCanvas
	if err := r.db.Select("cover_resource_id", "snapshot_resource_ids_json").Where("deleted_at IS NULL").Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make(map[string]struct{})
	for _, row := range rows {
		if id := strings.TrimSpace(row.CoverResourceID); id != "" {
			ids[id] = struct{}{}
		}
		for _, id := range model.DecodeDiscoverStringSlice(row.SnapshotResourceIDsJSON) {
			if id != "" {
				ids[id] = struct{}{}
			}
		}
	}
	return ids, nil
}

func (r *Repository) CreateDiscoverCanvasClone(clone *model.DiscoverCanvasClone) error {
	return r.db.Create(clone).Error
}

func (r *Repository) UpdateDiscoverCanvasCloneFields(id string, fields map[string]any) error {
	res := r.db.Model(&model.DiscoverCanvasClone{}).Where("id = ?", strings.TrimSpace(id)).Updates(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) DiscoverCanvasCloneForUser(userID string, cloneID string) (*model.DiscoverCanvasClone, error) {
	var clone model.DiscoverCanvasClone
	if err := r.db.Where("id = ? AND user_id = ?", strings.TrimSpace(cloneID), strings.TrimSpace(userID)).First(&clone).Error; err != nil {
		return nil, err
	}
	return &clone, nil
}

func (r *Repository) CanvasProjectByID(id string) (*model.CanvasProject, error) {
	var project model.CanvasProject
	if err := r.db.Where("id = ?", strings.TrimSpace(id)).First(&project).Error; err != nil {
		return nil, err
	}
	return &project, nil
}

func (r *Repository) AdminListSourceCanvasProjects(queryText string, limit int) ([]model.CanvasProject, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	query := r.db.Model(&model.CanvasProject{}).Select("id", "user_id", "title", "revision", "created_at", "updated_at")
	if value := strings.ToLower(strings.TrimSpace(queryText)); value != "" {
		pattern := "%" + escapeLikeValue(value) + "%"
		query = query.Where("LOWER(title) LIKE ? ESCAPE '\\' OR LOWER(id) LIKE ? ESCAPE '\\'", pattern, pattern)
	}
	var projects []model.CanvasProject
	err := query.Order("updated_at DESC").Limit(limit).Find(&projects).Error
	return projects, err
}

func (r *Repository) CommitDiscoverCloneSuccess(
	discoverID string,
	cloneID string,
	newCanvasID string,
	assetsToCreate []*model.Asset,
	versionsToCreate []*model.AssetVersion,
	repsToCreate []*model.AssetRepresentation,
	project *model.CanvasProject,
	copiedBytes int64,
	copiedAssetIDsJSON string,
	validateFn func(*Repository) error,
) error {
	return r.Transaction(func(tx *Repository) error {
		for _, asset := range assetsToCreate {
			if err := tx.db.Create(asset).Error; err != nil {
				return err
			}
		}
		for _, version := range versionsToCreate {
			if err := tx.db.Create(version).Error; err != nil {
				return err
			}
		}
		for _, rep := range repsToCreate {
			if err := tx.db.Create(rep).Error; err != nil {
				return err
			}
		}
		if validateFn != nil {
			if err := validateFn(tx); err != nil {
				return err
			}
		}
		if err := tx.upsertCanvasProject(project); err != nil {
			return err
		}
		if err := tx.db.Model(&model.DiscoverCanvas{}).
			Where("id = ? AND deleted_at IS NULL", discoverID).
			UpdateColumn("clone_count", gorm.Expr("clone_count + 1")).Error; err != nil {
			return err
		}
		return tx.db.Model(&model.DiscoverCanvasClone{}).
			Where("id = ?", cloneID).
			Updates(map[string]any{
				"status":                model.DiscoverCloneStatusSucceeded,
				"progress":              100,
				"stage":                 "画布与素材已复刻完成",
				"new_canvas_id":         newCanvasID,
				"copied_asset_count":    len(assetsToCreate),
				"copied_bytes":          copiedBytes,
				"copied_asset_ids_json": copiedAssetIDsJSON,
				"updated_at":            time.Now().UTC(),
			}).Error
	})
}
