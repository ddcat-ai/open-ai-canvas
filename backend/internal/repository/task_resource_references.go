package repository

import (
	"strings"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"

	"gorm.io/gorm/clause"
)

// The caller must own the task write transaction. Backfill only projects an
// existing document; a live write also protects newly attached resources.
func (r *Repository) syncTaskResourceReferences(task *model.Task, protect bool) error {
	references := make([]model.TaskResourceReference, 0)
	resourceIDs := make(map[string]struct{})
	for _, source := range []struct{ role, raw string }{
		{model.TaskResourceInput, task.InputJSON}, {model.TaskResourceResult, task.ResultJSON},
	} {
		found, err := assets.CollectDocumentResourceReferences(source.raw)
		if err != nil {
			// The existing reader accepts a standalone locator as well as JSON.
			if id := assets.ResourceID(strings.TrimSpace(source.raw)); id != "" {
				found = []assets.DocumentResourceReference{{ResourceID: id}}
			} else {
				return err
			}
		}
		seen := make(map[string]struct{}, len(found))
		for _, reference := range found {
			id := reference.ResourceID
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			resourceIDs[id] = struct{}{}
			references = append(references, model.TaskResourceReference{TaskID: task.ID, ResourceID: id, Role: source.role})
		}
	}
	if protect && len(resourceIDs) > 0 && r.Dialect() == "postgres" {
		// Some task sources validate media in the worker. Protect the resources
		// visible at admission while preserving the behavior for absent locators.
		var visible []string
		if err := r.db.Model(&model.Resource{}).Where("id IN ?", assets.SortedIDs(resourceIDs)).Pluck("id", &visible).Error; err != nil {
			return err
		}
		if len(visible) > 0 {
			var locked []string
			if err := r.db.Model(&model.Resource{}).Where("id IN ?", visible).Order("id").
				Clauses(clause.Locking{Strength: "UPDATE"}).Pluck("id", &locked).Error; err != nil {
				return err
			}
			if len(locked) != len(visible) {
				return ErrResourceCleanupSetChanged
			}
		}
	}
	if err := r.db.Where("task_id = ?", task.ID).Delete(&model.TaskResourceReference{}).Error; err != nil {
		return err
	}
	if len(references) > 0 {
		if err := r.db.CreateInBatches(references, 100).Error; err != nil {
			return err
		}
	}
	return r.db.Exec("UPDATE tasks SET resource_references_indexed = ? WHERE id = ?", true, task.ID).Error
}

func (r *Repository) resyncTaskResourceReferences(taskID string) error {
	var task model.Task
	if err := r.db.Select("id", "input_json", "result_json").First(&task, "id = ?", taskID).Error; err != nil {
		return err
	}
	return r.syncTaskResourceReferences(&task, true)
}

func (r *Repository) BackfillTaskResourceReferences(limit int) error {
	return r.Transaction(func(tx *Repository) error {
		var tasks []model.Task
		query := tx.db.Select("id", "input_json", "result_json").Where("resource_references_indexed = false").Order("id").Limit(limit)
		if tx.Dialect() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		if err := query.Find(&tasks).Error; err != nil {
			return err
		}
		for i := range tasks {
			if err := tx.syncTaskResourceReferences(&tasks[i], false); err != nil {
				return err
			}
		}
		return nil
	})
}

// Read indexed and pending tasks in one statement so a backfill commit cannot
// move a task from one branch to the other between reads.
func (r *Repository) taskResourceReferences(userID string, resourceIDs []string) ([]ResourceDirectReference, error) {
	if len(resourceIDs) == 0 {
		return nil, nil
	}
	type candidate struct {
		ID, Title, ResourceID, TaskResourceRole, InputJSON, ResultJSON string
		TaskStatus                                                     model.TaskStatus
	}
	var rows []candidate
	err := r.db.Raw(`
		SELECT t.id, t.prompt AS title, t.status AS task_status, ref.resource_id, ref.role AS task_resource_role,
		       '' AS input_json, '' AS result_json
		FROM task_resource_references ref JOIN tasks t ON t.id = ref.task_id
		WHERE t.user_id = ? AND t.resource_references_indexed = true AND ref.resource_id IN ?
		UNION ALL
		SELECT id, prompt AS title, status AS task_status, '', '', COALESCE(input_json, ''), COALESCE(result_json, '')
		FROM tasks WHERE user_id = ? AND resource_references_indexed = false`, userID, resourceIDs, userID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(resourceIDs))
	for _, id := range resourceIDs {
		wanted[id] = struct{}{}
	}
	var result []ResourceDirectReference
	for _, row := range rows {
		ref := ResourceDirectReference{Kind: "任务", ID: row.ID, Title: row.Title, TaskStatus: row.TaskStatus, ResourceID: row.ResourceID, TaskResourceRole: row.TaskResourceRole}
		if row.ResourceID != "" {
			result = append(result, ref)
			continue
		}
		for _, source := range []struct{ role, raw string }{
			{model.TaskResourceInput, row.InputJSON}, {model.TaskResourceResult, row.ResultJSON},
		} {
			for id := range assets.DocumentReferencedIDs(source.raw, wanted) {
				ref.ResourceID, ref.TaskResourceRole = id, source.role
				result = append(result, ref)
			}
		}
	}
	return result, nil
}

func (reference ResourceDirectReference) BlocksAssetDelete() bool {
	switch reference.TaskStatus {
	case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
		return reference.TaskResourceRole != model.TaskResourceResult
	default:
		return true
	}
}

func (r *Repository) requireNoTaskResourceReferences(resources []model.Resource) error {
	resourceIDsByUser := make(map[string][]string)
	for _, resource := range resources {
		resourceIDsByUser[resource.UserID] = append(resourceIDsByUser[resource.UserID], resource.ID)
	}
	for userID, ids := range resourceIDsByUser {
		references, err := r.taskResourceReferences(userID, ids)
		if err != nil {
			return err
		}
		if len(references) > 0 {
			return ErrResourceCleanupStillReferenced
		}
	}
	return nil
}
