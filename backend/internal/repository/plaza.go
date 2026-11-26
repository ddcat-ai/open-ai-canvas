package repository

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"time"
	"yingce/backend/internal/model"
)

func (r *Repository) PlazaOriginCredits(projectID string) ([]model.PlazaCredit, error) {
	var origin model.PlazaCanvasOrigin
	err := r.db.First(&origin, "canvas_id = ?", projectID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var source model.PlazaWork
	if err := r.db.Select("original_credits").First(&source, "id = ?", origin.WorkID).Error; err != nil {
		return nil, err
	}
	credit := model.PlazaCredit{Author: origin.Author, SourcePlatform: origin.SourcePlatform, SourceURL: origin.SourceURL}
	if !slices.Contains(source.OriginalCredits, credit) {
		source.OriginalCredits = append(source.OriginalCredits, credit)
	}
	return source.OriginalCredits, nil
}

func (r *Repository) PlazaWork(id string, lock bool) (*model.PlazaWork, error) {
	query := r.db
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var work model.PlazaWork
	err := query.First(&work, "id = ?", id).Error
	return &work, err
}

func (r *Repository) PublishedPlazaWork(id string) (*model.PlazaWork, error) {
	var work model.PlazaWork
	err := r.db.Omit("SnapshotJSON").First(&work, "id = ? AND status = ?", id, "published").Error
	return &work, err
}

func (r *Repository) ListPlazaWorks(status, submitter string) ([]model.PlazaWork, error) {
	rows := []model.PlazaWork{}
	query := r.db.Omit("SnapshotJSON")
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if submitter != "" {
		query = query.Where("submitter_id = ?", submitter)
	}
	if status == "published" {
		query = query.Order("featured DESC, published_at DESC")
	}
	err := query.Order("updated_at DESC, id").Find(&rows).Error
	return rows, err
}

func (r *Repository) SavePlazaWork(work *model.PlazaWork) error { return r.db.Save(work).Error }

func (r *Repository) MarkPlazaPreviewed(id string) error {
	result := r.db.Model(&model.PlazaWork{}).Where("id = ? AND status = ?", id, "pending").Update("previewed", true)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) UpsertPlazaCandidates(records []model.PlazaCandidate) (int64, error) {
	insert := r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(records, 50)
	if insert.Error != nil || insert.RowsAffected == int64(len(records)) {
		return insert.RowsAffected, insert.Error
	}
	updated := r.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "source_id"}}, DoUpdates: clause.AssignmentColumns([]string{"source_url", "title", "author", "description", "cover_url", "media_url", "project_uuid", "snapshot_id", "updated_at"})}).CreateInBatches(records, 50)
	return insert.RowsAffected, updated.Error
}

func (r *Repository) PlazaCandidate(id string, lock bool) (*model.PlazaCandidate, error) {
	var row model.PlazaCandidate
	query := r.db
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.First(&row, "id = ?", id).Error
	return &row, err
}

func (r *Repository) LinkPlazaCandidate(id, workID string) error {
	result := r.db.Model(&model.PlazaCandidate{}).Where("id = ? AND work_id = ?", id, "").Updates(map[string]any{"work_id": workID, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) ListPlazaCandidates() ([]model.PlazaCandidate, error) {
	rows := []model.PlazaCandidate{}
	err := r.db.Order("created_at DESC, id").Find(&rows).Error
	return rows, err
}
func (r *Repository) CountPlazaCandidates() (int64, error) {
	var count int64
	err := r.db.Model(&model.PlazaCandidate{}).Count(&count).Error
	return count, err
}
