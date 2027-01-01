package repository

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"yingce/backend/internal/assets"
	canvasdoc "yingce/backend/internal/canvas/document"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrCanvasHistoryResourceMissing = errors.New("画布历史引用的资源不存在")
var ErrCanvasHistoryResourceReferenced = errors.New("资源仍被画布历史引用，无法删除")

type CanvasHistoryResourceMissingError struct {
	ResourceIDs []string
	References  []assets.DocumentResourceReference
}

func (e *CanvasHistoryResourceMissingError) Error() string {
	return fmt.Sprintf("canvas history resources missing: %v", e.ResourceIDs)
}

func (e *CanvasHistoryResourceMissingError) Unwrap() error {
	return ErrCanvasHistoryResourceMissing
}

const canvasSnapshotSummaryColumns = "id, canvas_id, user_id, revision, title, node_count, connection_count, payload_bytes, reason, content_updated_at, created_at"

func (r *Repository) CanvasProjectMetadata(userID, id string) (*model.CanvasProject, error) {
	var project model.CanvasProject
	err := r.db.Omit("payload_json").Where("id = ? AND user_id = ?", id, userID).First(&project).Error
	return &project, err
}

func (r *Repository) CanvasSnapshots(userID, canvasID string, limit int) ([]model.CanvasSnapshot, error) {
	items := []model.CanvasSnapshot{}
	err := r.db.Select(canvasSnapshotSummaryColumns).Where("user_id = ? AND canvas_id = ?", userID, canvasID).
		Order("revision DESC").Limit(limit).Find(&items).Error
	return items, err
}

func (r *Repository) CanvasSnapshot(userID, canvasID, id string) (*model.CanvasSnapshot, error) {
	var item model.CanvasSnapshot
	err := r.db.Where("id = ? AND user_id = ? AND canvas_id = ?", id, userID, canvasID).First(&item).Error
	return &item, err
}

// The successful CAS takes the canvas row lock before inspecting the history.
// Snapshot creation, reference protection and retention commit with the content.
func (r *Repository) SaveCanvasWithSnapshot(project *model.CanvasProject, snapshot *model.CanvasSnapshot, resourceIDs, currentResourceIDs []string, cutoff time.Time, limit int, force bool) error {
	next := *project
	var err error
	if snapshot, err = canonicalizeCanvasSnapshot(snapshot); err != nil {
		return err
	}
	err = r.Transaction(func(repo *Repository) error {
		tx := repo.db
		retained, err := resolveRetainedCanvasResources(repo, project.UserID, project.ID, currentResourceIDs, resourceIDs)
		if err != nil {
			return err
		}
		if err := repo.UpsertCanvasProject(&next); err != nil {
			return err
		}
		capture, err := canvasSnapshotCapture(tx, project.ID, snapshot, cutoff, force)
		if err != nil {
			return err
		}
		resourceIDs, err = verifyCanvasSnapshotResources(tx, repo, project, currentResourceIDs, resourceIDs, retained, capture, snapshot)
		if err != nil {
			return err
		}
		if !capture {
			return nil
		}
		if err := tx.Create(snapshot).Error; err != nil {
			return err
		}
		refs := make([]model.CanvasSnapshotResource, 0, len(resourceIDs))
		for _, id := range resourceIDs {
			refs = append(refs, model.CanvasSnapshotResource{SnapshotID: snapshot.ID, ResourceID: id})
		}
		if len(refs) > 0 {
			if err := tx.CreateInBatches(refs, 200).Error; err != nil {
				return err
			}
		}
		return pruneCanvasSnapshots(tx, project.ID, limit)
	})
	if err == nil {
		*project = next
	}
	return err
}

func canonicalizeCanvasSnapshot(snapshot *model.CanvasSnapshot) (*model.CanvasSnapshot, error) {
	if snapshot == nil {
		return nil, nil
	}
	canonical, changed, err := canvasdoc.Canonicalize([]byte(snapshot.PayloadJSON))
	if err != nil {
		return nil, err
	}
	if !changed {
		return snapshot, nil
	}
	copy := *snapshot
	copy.PayloadJSON, copy.PayloadBytes = string(canonical), len(canonical)
	return &copy, nil
}

func resolveRetainedCanvasResources(repo *Repository, userID, projectID string, currentResourceIDs, resourceIDs []string) (map[string]bool, error) {
	retained := make(map[string]bool)
	candidates := append(slices.Clone(currentResourceIDs), resourceIDs...)
	owned, err := repo.ResourcesForUserIDs(userID, candidates)
	if err != nil {
		return nil, err
	}
	ownedIDs := make(map[string]bool, len(owned))
	for _, resource := range owned {
		ownedIDs[resource.ID] = true
	}
	for _, id := range candidates {
		if ownedIDs[id] || retained[id] {
			continue
		}
		allowed, err := repo.RetainedCanvasOfficialResource(userID, projectID, id)
		if err != nil {
			return nil, err
		}
		retained[id] = allowed
	}
	return retained, nil
}

func canvasSnapshotCapture(tx *gorm.DB, projectID string, snapshot *model.CanvasSnapshot, cutoff time.Time, force bool) (bool, error) {
	if snapshot == nil {
		return false, nil
	}
	var last model.CanvasSnapshot
	err := tx.Select("id", "revision", "created_at").Where("canvas_id = ?", projectID).Order("revision DESC").First(&last).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	return err != nil || (last.Revision != snapshot.Revision && (force || !last.CreatedAt.After(cutoff))), nil
}

func verifyCanvasSnapshotResources(tx *gorm.DB, repo *Repository, project *model.CanvasProject, currentResourceIDs, snapshotResourceIDs []string, retained map[string]bool, capture bool, snapshot *model.CanvasSnapshot) ([]string, error) {
	requiredIDs := append([]string{}, currentResourceIDs...)
	if capture {
		requiredIDs = append(requiredIDs, snapshotResourceIDs...)
	}
	slices.Sort(requiredIDs)
	requiredIDs = slices.Compact(requiredIDs)
	if len(requiredIDs) == 0 {
		return snapshotResourceIDs, nil
	}
	found, err := findAvailableCanvasResources(tx, repo, project.UserID, requiredIDs, retained)
	if err != nil {
		return nil, err
	}
	allowDamagedPreimage := snapshot != nil && (snapshot.Reason == "before_resource_repair" || snapshot.Reason == "before_restore" || snapshot.Reason == "before_node_remove" || snapshot.Reason == "operations")
	missingIDs := make([]string, 0)
	for _, id := range requiredIDs {
		if _, exists := found[id]; exists {
			continue
		}
		if allowDamagedPreimage && !slices.Contains(currentResourceIDs, id) {
			continue
		}
		missingIDs = append(missingIDs, id)
	}
	if len(missingIDs) > 0 {
		missingErr, err := buildCanvasHistoryMissingError(project, snapshot, capture, missingIDs)
		if err != nil {
			return nil, err
		}
		return nil, missingErr
	}
	if allowDamagedPreimage {
		return slices.DeleteFunc(slices.Clone(snapshotResourceIDs), func(id string) bool {
			_, exists := found[id]
			return !exists
		}), nil
	}
	return snapshotResourceIDs, nil
}

func findAvailableCanvasResources(tx *gorm.DB, repo *Repository, userID string, requiredIDs []string, retained map[string]bool) (map[string]struct{}, error) {
	var resources []model.Resource
	query := tx.Select("id").Where("id IN ? AND user_id = ? AND status = ?", requiredIDs, userID, model.ResourceStatusReady).Order("id")
	if repo.Dialect() == "postgres" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Find(&resources).Error; err != nil {
		return nil, err
	}
	found := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		found[resource.ID] = struct{}{}
	}
	for _, id := range requiredIDs {
		if _, exists := found[id]; exists {
			continue
		}
		if retained[id] {
			found[id] = struct{}{}
			continue
		}
		published, err := repo.PublishedOfficialResource(id)
		if err != nil {
			return nil, err
		}
		if published {
			found[id] = struct{}{}
		}
	}
	return found, nil
}

func buildCanvasHistoryMissingError(project *model.CanvasProject, snapshot *model.CanvasSnapshot, capture bool, missingIDs []string) (*CanvasHistoryResourceMissingError, error) {
	missingSet := make(map[string]struct{}, len(missingIDs))
	for _, id := range missingIDs {
		missingSet[id] = struct{}{}
	}
	missingRefs := make([]assets.DocumentResourceReference, 0)
	documents := map[string]string{"current": project.PayloadJSON}
	if capture && snapshot != nil {
		documents["history"] = snapshot.PayloadJSON
	}
	for _, source := range []string{"current", "history"} {
		refs, err := assets.CollectDocumentResourceReferences(documents[source])
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			if _, missing := missingSet[ref.ResourceID]; missing {
				ref.Source = source
				missingRefs = append(missingRefs, ref)
			}
		}
	}
	for _, id := range missingIDs {
		if !containsResourceReference(missingRefs, id) {
			missingRefs = append(missingRefs, assets.DocumentResourceReference{ResourceID: id, Path: "history", ReferenceType: "snapshot"})
		}
	}
	return &CanvasHistoryResourceMissingError{ResourceIDs: missingIDs, References: missingRefs}, nil
}

func pruneCanvasSnapshots(tx *gorm.DB, canvasID string, limit int) error {
	var expired []string
	if err := tx.Model(&model.CanvasSnapshot{}).Where("canvas_id = ?", canvasID).Order("revision DESC").Offset(limit).Limit(100).Pluck("id", &expired).Error; err != nil {
		return err
	}
	return deleteCanvasSnapshots(tx, expired)
}

func (r *Repository) CanvasHistoryReferencesObject(resource *model.Resource) (bool, error) {
	var count int64
	aliases := r.db.Model(&model.Resource{}).Select("id").Where("endpoint = ? AND bucket = ? AND object_key = ?", resource.Endpoint, resource.Bucket, resource.ObjectKey)
	err := r.db.Model(&model.CanvasSnapshotResource{}).
		Where("resource_id = ? OR resource_id IN (?)", resource.ID, aliases).
		Count(&count).Error
	return count > 0, err
}

func containsResourceReference(references []assets.DocumentResourceReference, resourceID string) bool {
	for _, reference := range references {
		if reference.ResourceID == resourceID {
			return true
		}
	}
	return false
}

func deleteCanvasSnapshots(tx *gorm.DB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := tx.Where("snapshot_id IN ?", ids).Delete(&model.CanvasSnapshotResource{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", ids).Delete(&model.CanvasSnapshot{}).Error
}

func (r *Repository) CanvasHistoryResourceReferences(resourceIDs []string) ([]ResourceDirectReference, error) {
	refs := []ResourceDirectReference{}
	if len(resourceIDs) == 0 {
		return refs, nil
	}
	err := r.db.Table("canvas_snapshot_resources AS refs").
		Select("'画布历史版本' AS kind, snapshots.canvas_id AS id, snapshots.title, refs.resource_id").
		Joins("JOIN canvas_snapshots AS snapshots ON snapshots.id = refs.snapshot_id").
		Where("refs.resource_id IN ?", resourceIDs).Distinct().Scan(&refs).Error
	return refs, err
}

func (r *Repository) RequireNoCanvasHistoryReferences(resourceIDs []string) error {
	if len(resourceIDs) == 0 {
		return nil
	}
	var resources []model.Resource
	query := r.db.Select("id").Where("id IN ?", resourceIDs).Order("id")
	if r.Dialect() == "postgres" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Find(&resources).Error; err != nil {
		return err
	}
	refs, err := r.CanvasHistoryResourceReferences(resourceIDs)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return ErrCanvasHistoryResourceReferenced
	}
	return nil
}
