package repository

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"time"
	"yingce/backend/internal/model"
)

// Only explicit caller/settlement ownership mismatches use this sentinel.
var ErrPromotionRefundOwner = errors.New("该订单结算时不属于此推广人")

func (r *Repository) beginPromotionDiagnostic(partnerID string) (int64, error) {
	row := model.PromotionDailyDiagnostic{PartnerID: partnerID, Revision: 1, Status: "unknown"}
	err := r.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "partner_id"}}, DoUpdates: clause.Assignments(map[string]any{"revision": gorm.Expr("promotion_daily_diagnostics.revision + 1")})}, clause.Returning{}).Create(&row).Error
	return row.Revision, err
}

// Hold the database partner lock across the skip decision, revision and accounting.
// Only accounting rolls back on failure; the committed revision still owns the
// independent diagnostic write after the lock is released.
func (r *Repository) runPromotionDailyAttempt(partner model.PromotionPartner, now time.Time) (int64, string, error) {
	accountingCtx := r.db.Statement.Context
	var revision int64
	failedMonth := ""
	var accountingErr error
	// Queries retain the caller context. The enclosing transaction must survive
	// its cancellation long enough to roll back accounting and commit the revision.
	controlCtx, cancel := context.WithCancel(context.WithoutCancel(accountingCtx))
	defer cancel()
	// Also bound connection acquisition and transaction cleanup after cancellation.
	stop := context.AfterFunc(accountingCtx, func() { time.AfterFunc(3*time.Second, cancel) })
	defer stop()
	err := r.db.WithContext(controlCtx).Transaction(func(control *gorm.DB) error {
		tx := control.WithContext(accountingCtx)
		if err := lockPromotionPartner(tx, partner.UserID); err != nil {
			return err
		}
		var job model.PromotionJob
		if err := tx.Where("id = ?", partner.UserID).Limit(1).Find(&job).Error; err != nil {
			return err
		}
		day := now.In(promotionZone).Format("2006-01-02")
		if job.CompletedDay == day {
			return nil
		}
		// A failed diagnostic UPSERT must not poison a PostgreSQL transaction.
		if err := tx.Exec("SAVEPOINT promotion_diagnostic_revision").Error; err != nil {
			return err
		}
		var diagnosticErr error
		revision, diagnosticErr = (&Repository{db: tx}).beginPromotionDiagnostic(partner.UserID)
		if diagnosticErr != nil {
			revision = 0
			if err := control.Exec("ROLLBACK TO SAVEPOINT promotion_diagnostic_revision").Error; err != nil {
				return errors.Join(diagnosticErr, err)
			}
			logPromotionDiagnosticFailure(partner.UserID, diagnosticErr)
		}
		if err := tx.Exec("SAVEPOINT promotion_daily_accounting").Error; err != nil {
			return err
		}
		accountingErr = func() error {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.PromotionJob{ID: partner.UserID}).Error; err != nil {
				return err
			}
			first := partner.CreatedAt.In(promotionZone)
			month := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, promotionZone)
			for !month.After(now) {
				failedMonth = month.Format("2006-01")
				if _, err := promotionRefreshLocked(tx, partner.UserID, failedMonth, promotionDayStart(now)); err != nil {
					return err
				}
				month = month.AddDate(0, 1, 0)
			}
			failedMonth = ""
			if err := tx.Model(&model.PromotionJob{}).Where("id = ?", partner.UserID).Updates(map[string]any{"completed_day": day, "updated_at": now.UTC()}).Error; err != nil {
				return err
			}
			return accountingCtx.Err()
		}()
		if accountingErr != nil {
			cleanupCtx, cleanupCancel := context.WithTimeout(controlCtx, 3*time.Second)
			defer cleanupCancel()
			return control.WithContext(cleanupCtx).Exec("ROLLBACK TO SAVEPOINT promotion_daily_accounting").Error
		}
		return nil
	})
	if err != nil {
		// Never publish a revision that did not commit (it may be reused).
		return 0, failedMonth, errors.Join(accountingErr, err)
	}
	return revision, failedMonth, accountingErr
}

func (r *Repository) finishPromotionDiagnostic(partnerID string, revision int64, attempted time.Time, day, month string, failure error) error {
	status, reason, summary := "succeeded", "", ""
	if failure != nil {
		status, reason, summary = "failed", "summary_failed", "汇总失败，请查服务端日志"
		if errors.Is(failure, context.DeadlineExceeded) {
			reason, summary = "timeout", "汇总超时，等待下一次重试"
		}
		if errors.Is(failure, context.Canceled) {
			reason, summary = "cancelled", "汇总中断，等待下一次重试"
		}
	} else {
		month = ""
	}
	// The accounting context may already have timed out; diagnostics have their own bounded lifetime.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return r.db.WithContext(ctx).Model(&model.PromotionDailyDiagnostic{}).Where("partner_id = ? AND revision = ?", partnerID, revision).Updates(map[string]any{"attempted_at": attempted.UTC(), "target_day": day, "failed_month": month, "status": status, "reason": reason, "summary": summary}).Error
}

func logPromotionDiagnosticFailure(partnerID string, err error) {
	slog.Error("promotion daily diagnostic persistence failed", "partner_id", partnerID, "error", err)
}

// DTO is deliberately separate from the stored record and does not expose revisions or raw errors.
type PromotionDailyStatus struct {
	CompletedDay string     `json:"completedDay"`
	AttemptedAt  *time.Time `json:"attemptedAt"`
	TargetDay    string     `json:"targetDay"`
	FailedMonth  string     `json:"failedMonth"`
	Status       string     `json:"status"`
	Reason       string     `json:"reason"`
	Summary      string     `json:"summary"`
}

func (r *Repository) PromotionDailyStatus(partnerID string) (*PromotionDailyStatus, error) {
	var partner model.PromotionPartner
	if err := r.db.First(&partner, "user_id = ?", partnerID).Error; err != nil {
		return nil, err
	}
	var job model.PromotionJob
	if err := r.db.Where("id = ?", partnerID).Limit(1).Find(&job).Error; err != nil {
		return nil, err
	}
	var row model.PromotionDailyDiagnostic
	if err := r.db.Where("partner_id = ?", partnerID).Limit(1).Find(&row).Error; err != nil {
		return nil, err
	}
	result := &PromotionDailyStatus{CompletedDay: job.CompletedDay, AttemptedAt: row.AttemptedAt, TargetDay: row.TargetDay, FailedMonth: row.FailedMonth, Status: "unknown"}
	// Derive messages from a fixed allowlist even if stored data is malformed.
	switch row.Status {
	case "succeeded":
		result.Status = "succeeded"
	case "failed":
		result.Status = "failed"
		result.Reason = "summary_failed"
		result.Summary = "汇总失败，请查服务端日志"
		switch row.Reason {
		case "timeout":
			result.Reason = "timeout"
			result.Summary = "汇总超时，等待下一次重试"
		case "cancelled":
			result.Reason = "cancelled"
			result.Summary = "汇总中断，等待下一次重试"
		}
	}
	return result, nil
}
