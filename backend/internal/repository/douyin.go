package repository

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

func (r *Repository) DouyinBoard(board int) (rows []model.DouyinVideo, err error) {
	err = r.db.Where("board = ?", board).Order("rank asc").Find(&rows).Error
	return
}
func (r *Repository) DouyinConfig() (cfg model.DouyinSetting, err error) {
	err = r.db.First(&cfg, 1).Error
	return
}
func (r *Repository) DouyinHistory(id string) (points []model.DouyinPoint, err error) {
	err = r.db.Where("id=? AND collected>=?", id, time.Now().Add(-91*24*time.Hour).Unix()).Order("collected ASC").Find(&points).Error
	return
}
func (r *Repository) SaveDouyinConfig(board, pages int, auto bool, hours int) error {
	return r.db.Model(&model.DouyinSetting{}).Where("id=1").Updates(map[string]any{"board": board, "max_pages": pages, "auto": auto, "interval_hours": hours, "next_at": time.Now().Add(time.Duration(hours) * time.Hour).Unix()}).Error
}
func (r *Repository) ClaimDouyin(cfg model.DouyinSetting, token string, auto bool) (bool, error) {
	now := time.Now().Unix()
	q := r.db.Model(&model.DouyinSetting{}).Where("id=1 AND lease <= ? AND board=? AND max_pages=?", now, cfg.Board, cfg.MaxPages)
	change := map[string]any{"token": token, "lease": now + 120}
	if auto {
		q = q.Where("auto = ? AND next_at <= ?", true, now)
		change["next_at"] = now + 86400
		if cfg.IntervalHours == 1 {
			change["next_at"] = now + 3600
		}
	}
	res := q.Updates(change)
	return res.RowsAffected == 1, res.Error
}
func (r *Repository) ReleaseDouyin(token string) error {
	return r.db.Model(&model.DouyinSetting{}).Where("id=1 AND token=?", token).Updates(map[string]any{"token": "", "lease": time.Now().Unix() + 10}).Error
}
func (r *Repository) DouyinStart(c *model.DouyinCall) error { return r.db.Create(c).Error }
func (r *Repository) DouyinFinish(id, problem string, n int) error {
	state := "staged"
	if problem != "" {
		state = "failed"
	}
	return r.db.Model(&model.DouyinCall{}).Where("id=?", id).Updates(map[string]any{"status": state, "count": n, "problem": problem}).Error
}
func (r *Repository) PublishDouyin(token string, board int, rows []model.DouyinVideo, ids []string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.DouyinSetting{}).Where("id=1 AND token=? AND lease>?", token, time.Now().Unix()).Update("lease", time.Now().Unix()+120)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("expired")
		}
		var reviewed []model.DouyinVideo
		if err := tx.Where("board=? AND reviewed=?", board, true).Find(&reviewed).Error; err != nil {
			return err
		}
		byID := map[string]model.DouyinVideo{}
		for _, v := range reviewed {
			byID[v.ID] = v
		}
		for i, v := range rows {
			if old, ok := byID[v.ID]; ok && old.Title == v.Title && v.Industry == "未分类" {
				rows[i].Industry, rows[i].Tag, rows[i].Reviewed = old.Industry, old.Tag, true
			}
		}
		if err := tx.Where("board=?", board).Delete(&model.DouyinVideo{}).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(rows, 40).Error; err != nil {
			return err
		}
		points := make([]model.DouyinPoint, 0, len(rows))
		for _, v := range rows {
			points = append(points, model.DouyinPoint{ID: v.ID, Collected: v.Collected, Plays: v.Plays, Likes: v.Likes, Rate: v.Rate, Fans: v.Fans})
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(points, 60).Error; err != nil {
			return err
		}
		if err := tx.Where("collected < ?", time.Now().Add(-91*24*time.Hour).Unix()).Delete(&model.DouyinPoint{}).Error; err != nil {
			return err
		}
		return tx.Model(&model.DouyinCall{}).Where("id IN ?", ids).Update("status", "published").Error
	})
}

func (r *Repository) SaveDouyinLabels(rows []model.DouyinVideo) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for _, v := range rows {
			res := tx.Model(&model.DouyinVideo{}).Where("board=? AND id=? AND collected=? AND reviewed=?", v.Board, v.ID, v.Collected, false).Updates(map[string]any{"reviewed": true, "industry": v.Industry, "tag": v.Tag})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("stale board")
			}
		}
		return nil
	})
}

type DouyinStats struct {
	Calls, Failed, Succeeded, Videos int64
	Recent, Errors                   []model.DouyinCall `gorm:"-"`
}

func (r *Repository) DouyinStats() (s DouyinStats, err error) {
	if err = r.db.Model(&model.DouyinCall{}).Select("count(*) as calls, count(case when status='failed' then 1 end) as failed, count(case when status='published' then 1 end) as succeeded, coalesce(sum(case when status='published' then count else 0 end),0) as videos").Scan(&s).Error; err != nil {
		return
	}
	if err = r.db.Order("created_at desc").Limit(15).Find(&s.Recent).Error; err != nil {
		return
	}
	err = r.db.Where("status = ?", "failed").Order("created_at desc").Limit(5).Find(&s.Errors).Error
	return
}

// Search only persisted snapshots. User input is literal, including SQL wildcard characters.
func (r *Repository) DouyinSearch(q string, boards []int) (rows []model.DouyinVideo, err error) {
	db := r.db.Model(&model.DouyinVideo{})
	if len(boards) > 0 {
		db = db.Where("board IN ?", boards)
	}
	if q != "" {
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q)) + "%"
		db = db.Where("(lower(title) LIKE ? ESCAPE '!' OR lower(nick) LIKE ? ESCAPE '!' OR lower(industry) = ?)", pattern, pattern, strings.ToLower(q))
	}
	err = db.Order("coalesce(plays,0) DESC, collected DESC, board ASC, rank ASC").Limit(4500).Find(&rows).Error
	return
}
func (r *Repository) ClaimTrend(id string, now int64) (string, bool, error) {
	var row model.DouyinTrend
	if e := r.db.Where("id=?", id).Limit(1).Find(&row).Error; e != nil {
		return "", false, e
	}
	if row.NextAt > now {
		return row.Payload, false, nil
	}
	res := r.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.Assignments(map[string]any{"next_at": now + 900}), Where: clause.Where{Exprs: []clause.Expression{gorm.Expr("douyin_trends.next_at<=?", now)}}}).Create(&model.DouyinTrend{ID: id, NextAt: now + 900})
	return row.Payload, res.RowsAffected == 1, res.Error
}
func (r *Repository) SaveTrend(id, payload, call string, until int64) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Model(&model.DouyinTrend{}).Where("id=?", id).Updates(map[string]any{"payload": payload, "next_at": until}).Error; e != nil {
			return e
		}
		return tx.Model(&model.DouyinCall{}).Where("id=?", call).Update("status", "published").Error
	})
}
