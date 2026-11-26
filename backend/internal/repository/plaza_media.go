package repository

import (
	"encoding/json"
	"slices"

	"yingce/backend/internal/model"
)

// ReplacePlazaWorkResources runs in the same transaction that stores the submission.
func (r *Repository) ReplacePlazaWorkResources(work *model.PlazaWork) error {
	ids := []string{work.MediaResourceID, work.CoverResourceID}
	if work.SnapshotJSON != "" {
		var graph model.PlazaCanvasSnapshot
		if err := json.Unmarshal([]byte(work.SnapshotJSON), &graph); err != nil {
			return err
		}
		for _, id := range graph.MediaByNode {
			ids = append(ids, id)
		}
	}
	if err := r.db.Where("work_id = ?", work.ID).Delete(&model.PlazaWorkResource{}).Error; err != nil {
		return err
	}
	slices.Sort(ids)
	pins := make([]model.PlazaWorkResource, 0, len(ids))
	for _, id := range slices.Compact(ids) {
		if id != "" {
			pins = append(pins, model.PlazaWorkResource{WorkID: work.ID, ResourceID: id})
		}
	}
	if len(pins) == 0 {
		return nil
	}
	return r.db.CreateInBatches(pins, 100).Error
}
