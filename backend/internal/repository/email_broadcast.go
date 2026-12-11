package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) EmailBatchByKey(actorID, key string) (*model.EmailBatch, error) {
	var batch model.EmailBatch
	err := r.db.Where("actor_id = ? AND idempotency_key = ?", actorID, key).First(&batch).Error
	return &batch, err
}

func (r *Repository) CreateEmailBatch(batch *model.EmailBatch, recipients []model.EmailBatchRecipient) (*model.EmailBatch, bool, error) {
	stored := *batch
	created := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "actor_id"}, {Name: "idempotency_key"}}, DoNothing: true}).Create(&stored)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			stored = model.EmailBatch{}
			return tx.Where("actor_id = ? AND idempotency_key = ?", batch.ActorID, batch.IdempotencyKey).Take(&stored).Error
		}
		rows := append([]model.EmailBatchRecipient(nil), recipients...)
		for i := range rows {
			rows[i].BatchID = stored.ID
			rows[i].Status = "pending"
		}
		if len(rows) > 0 {
			if err := tx.CreateInBatches(&rows, 100).Error; err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	return &stored, created, err
}

func (r *Repository) EmailBatch(id string) (*model.EmailBatch, error) {
	var batch model.EmailBatch
	err := r.db.First(&batch, "id = ?", id).Error
	return &batch, err
}

func (r *Repository) EmailBatches(limit, offset int) ([]model.EmailBatch, int64, error) {
	var total int64
	if err := r.db.Model(&model.EmailBatch{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []model.EmailBatch{}
	err := r.db.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, total, err
}

func (r *Repository) EmailBatchCounts(batchIDs []string) (map[string]map[string]int64, error) {
	counts := make(map[string]map[string]int64, len(batchIDs))
	if len(batchIDs) == 0 {
		return counts, nil
	}
	for _, id := range batchIDs {
		counts[id] = map[string]int64{}
	}
	var rows []struct {
		BatchID string
		Status  string
		Count   int64
	}
	err := r.db.Model(&model.EmailBatchRecipient{}).Select("batch_id, status, count(*) AS count").Where("batch_id IN ?", batchIDs).Group("batch_id, status").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.BatchID][row.Status] = row.Count
	}
	return counts, nil
}

func (r *Repository) EmailBatchRecipients(batchID string, limit, offset int) ([]model.EmailBatchRecipient, int64, error) {
	query := r.db.Model(&model.EmailBatchRecipient{}).Where("batch_id = ?", batchID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []model.EmailBatchRecipient{}
	err := query.Order("email, id").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, total, err
}

func (r *Repository) PendingEmailBatchRecipients(limit int) ([]model.EmailBatchRecipient, error) {
	rows := []model.EmailBatchRecipient{}
	err := r.db.Model(&model.EmailBatchRecipient{}).
		Select("email_batch_recipients.*").
		Joins("JOIN email_batches ON email_batches.id = email_batch_recipients.batch_id").
		Where("email_batch_recipients.status = ? AND email_batches.completed_at IS NULL", "pending").
		Order("email_batches.created_at, email_batch_recipients.id").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *Repository) ClaimEmailBatchRecipient(id string, now time.Time) (bool, error) {
	result := r.db.Model(&model.EmailBatchRecipient{}).Where("id = ? AND status = ?", id, "pending").Updates(map[string]any{"status": "sending", "started_at": now})
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) FinishEmailBatchRecipient(id, status, reason string, now time.Time) error {
	return r.db.Model(&model.EmailBatchRecipient{}).Where("id = ? AND status = ?", id, "sending").Updates(map[string]any{"status": status, "reason": reason, "completed_at": now}).Error
}

func (r *Repository) RecoverEmailBatchRecipients(before, now time.Time) error {
	// A stopped process may have handed the message to SMTP; never resend it automatically.
	return r.db.Model(&model.EmailBatchRecipient{}).Where("status = ? AND started_at < ?", "sending", before).
		Updates(map[string]any{"status": "unknown", "reason": "发送中断，投递结果待核对", "completed_at": now}).Error
}

func (r *Repository) CompleteFinishedEmailBatches(now time.Time) error {
	return r.db.Model(&model.EmailBatch{}).
		Where("completed_at IS NULL AND NOT EXISTS (SELECT 1 FROM email_batch_recipients WHERE email_batch_recipients.batch_id = email_batches.id AND email_batch_recipients.status IN ?)", []string{"pending", "sending"}).
		Update("completed_at", now).Error
}

func (r *Repository) EmailRecipientUsers(userIDs []string) ([]model.User, error) {
	rows := []model.User{}
	query := r.db.Model(&model.User{}).Select("id", "email")
	if len(userIDs) > 0 {
		query = query.Where("id IN ?", userIDs)
	}
	err := query.Order("id").Find(&rows).Error
	return rows, err
}
