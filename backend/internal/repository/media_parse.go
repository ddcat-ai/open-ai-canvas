package repository

import (
	"errors"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrParseSubmitted   = errors.New("duplicate parse submission")
	ErrParseConcurrency = errors.New("parse concurrency exhausted")
	ErrParseDaily       = errors.New("parse daily limit reached")
)

func parseDayStart() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

// BeginMediaParse 在同一事务里登记请求和预留积分，调用外部服务期间不占用数据库锁。
func (r *Repository) BeginMediaParse(log *model.MediaParseLog, order *model.BillingOrder, concurrency, daily int) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, "id = ?", log.UserID).Error; err != nil {
			return err
		}
		ins := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(log)
		if ins.Error != nil {
			return ins.Error
		}
		if ins.RowsAffected == 0 {
			return ErrParseSubmitted
		}
		var active, total int64
		if err := tx.Model(&model.MediaParseLog{}).Where("user_id = ? AND status = ?", log.UserID, "pending").Count(&active).Error; err != nil {
			return err
		}
		if active > int64(concurrency) {
			return ErrParseConcurrency
		}
		if err := tx.Model(&model.MediaParseLog{}).Where("user_id = ? AND created_at >= ?", log.UserID, parseDayStart()).Count(&total).Error; err != nil {
			return err
		}
		if total > int64(daily) {
			return ErrParseDaily
		}
		if order != nil {
			return reserveBillingOrder(tx, order)
		}
		return nil
	})
}

func (r *Repository) FinishMediaParse(log model.MediaParseLog) error {
	return r.Transaction(func(tx *Repository) error {
		updated := tx.db.Model(&model.MediaParseLog{}).Where("id = ? AND status = ?", log.ID, "pending").Updates(map[string]any{"status": log.Status, "media": log.Media, "failure": log.Failure, "elapsed_ms": log.ElapsedMs, "charged_microcredits": log.ChargedMicrocredits})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrBillingStateConflict
		}
		if log.OrderID == "" {
			return nil
		}
		if log.Status == "success" && log.ChargedMicrocredits > 0 {
			return tx.SettleBillingOrder(log.OrderID, "")
		}
		reason := log.Failure
		if reason == "" {
			reason = "仅返回试听片段，免收积分"
		}
		return tx.RefundBillingOrder(log.OrderID, reason)
	})
}

// RecoverMediaParses 独立回收中断的解析请求，不受通用账单自动退款开关影响。
func (r *Repository) RecoverMediaParses(before time.Time) error {
	var rows []model.MediaParseLog
	if err := r.db.Where("status = ? AND created_at < ?", "pending", before).Order("created_at").Limit(100).Find(&rows).Error; err != nil {
		return err
	}
	var failed error
	for _, row := range rows {
		row.Status = "failed"
		row.Failure = "请求中断或超时"
		row.ElapsedMs = time.Since(row.CreatedAt).Milliseconds()
		if err := r.FinishMediaParse(row); err != nil && !errors.Is(err, ErrBillingStateConflict) {
			failed = err
		}
	}
	return failed
}

type MediaParseEntry struct {
	model.MediaParseLog
	Username string `json:"username"`
}
type MediaParseHistory struct {
	Items     []MediaParseEntry `json:"items" gorm:"-"`
	Total     int64             `json:"total"`
	Today     int64             `json:"today"`
	Succeeded int64             `json:"succeeded"`
	Credits   int64             `json:"credits"`
}

func (r *Repository) MediaParseHistory(page int, user, platform, status string) (MediaParseHistory, error) {
	var result MediaParseHistory
	err := r.db.Model(&model.MediaParseLog{}).Where("created_at >= ?", parseDayStart()).
		Select("COUNT(*) AS today, COUNT(CASE WHEN status='success' THEN 1 END) AS succeeded, COALESCE(SUM(charged_microcredits),0) AS credits").Scan(&result).Error
	if err != nil {
		return result, err
	}
	q := r.db.Table("media_parse_logs AS logs").Joins("LEFT JOIN users ON users.id = logs.user_id")
	if user != "" {
		q = q.Where("users.username LIKE ? OR logs.user_id = ?", "%"+user+"%", user)
	}
	if platform != "" {
		q = q.Where("logs.platform = ?", platform)
	}
	if status != "" {
		q = q.Where("logs.status = ?", status)
	}
	if err = q.Count(&result.Total).Error; err != nil {
		return result, err
	}
	err = q.Select("logs.*,users.username").Order("logs.created_at DESC, logs.id DESC").Limit(20).Offset((page - 1) * 20).Scan(&result.Items).Error
	return result, err
}
