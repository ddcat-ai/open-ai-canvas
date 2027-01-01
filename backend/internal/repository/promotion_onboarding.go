package repository

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
	"yingce/backend/internal/model"
)

func (r *Repository) PromotionPayoutAccount(partner, id string, image bool) (*model.PromotionPayoutAccount, error) {
	var row model.PromotionPayoutAccount
	q := r.db.Where("partner_id = ?", partner)
	if id != "" {
		q = q.Where("id = ?", id)
	}
	if !image {
		q = q.Omit("image_data")
	}
	err := q.Order("version DESC").First(&row).Error
	return &row, err
}

func (r *Repository) SubmitPromotionPayout(partner string, expected int64, row model.PromotionPayoutAccount) (*model.PromotionPayoutAccount, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPromotionPartner(tx, partner); err != nil {
			return err
		}
		var p model.PromotionPartner
		if err := tx.First(&p, "user_id = ? AND enabled = ?", partner, true).Error; err != nil {
			return err
		}
		current, err := (&Repository{db: tx}).PromotionPayoutAccount(partner, "", false)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if current.Version != expected {
			return ErrPromotionConflict
		}
		row.ID, row.PartnerID, row.Version, row.Status = newRepositoryID(), partner, expected+1, "pending"
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: partner, TargetID: row.ID, Action: "payout.submit", Detail: fmt.Sprintf("version=%d method=%s", row.Version, row.Method)}).Error
	})
	row.ImageData = nil
	return &row, err
}

func (r *Repository) ReviewPromotionPayout(actor, partner, id, status, note string) (*model.PromotionPayoutAccount, error) {
	var row *model.PromotionPayoutAccount
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPromotionPartner(tx, partner); err != nil {
			return err
		}
		var err error
		row, err = (&Repository{db: tx}).PromotionPayoutAccount(partner, "", false)
		if err != nil {
			return err
		}
		if row.ID != id || row.Status != "pending" {
			return ErrPromotionConflict
		}
		now := time.Now().UTC()
		if err := tx.Model(&model.PromotionPayoutAccount{}).Where("id = ?", id).Updates(map[string]any{"status": status, "review_note": note, "reviewed_by": actor, "reviewed_at": now}).Error; err != nil {
			return err
		}
		row.Status, row.ReviewNote, row.ReviewedAt = status, note, &now
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actor, TargetID: id, Action: "payout.review", Detail: status}).Error
	})
	return row, err
}

type PromotionNotice struct {
	Token             string `json:"token"`
	level2            bool
	asOf              time.Time
	RateBasisPoints   int64      `json:"rateBasisPoints"`
	CapEnabled        bool       `json:"capEnabled"`
	ProfitBasisPoints int64      `json:"profitBasisPoints"`
	AcceptedAt        *time.Time `json:"acceptedAt"`
}

func (r *Repository) PromotionNotice(partner string) (*PromotionNotice, error) {
	return r.promotionNoticeAt(partner, time.Now().UTC())
}

func (r *Repository) promotionNoticeAt(partner string, now time.Time) (*PromotionNotice, error) {
	p, err := r.PromotionPartner(partner)
	if err != nil {
		return nil, err
	}
	if !p.Enabled {
		return nil, ErrPromotionConflict
	}
	cap, err := r.PromotionCapPolicy()
	if err != nil {
		return nil, err
	}
	n := &PromotionNotice{Token: fmt.Sprintf("1:%d:%d", p.Version, cap.Version), RateBasisPoints: p.RateBasisPoints, CapEnabled: cap.Enabled, ProfitBasisPoints: cap.ProfitBasisPoints}
	if p.Level == 2 {
		n.level2 = true
		n.asOf = now
		n.Token, n.RateBasisPoints, err = r.promotionL2NoticeTerms(p, cap, now)
		if err != nil {
			return nil, err
		}
	}
	var ack model.PromotionNoticeAcceptance
	err = r.db.Where("partner_id = ? AND token = ?", partner, n.Token).First(&ack).Error
	if err == nil {
		n.AcceptedAt = &ack.AcceptedAt
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	return n, nil
}

func (r *Repository) AcceptPromotionNotice(partner, token string) (*PromotionNotice, error) {
	return r.acceptPromotionNoticeAt(partner, token, time.Now)
}

func (r *Repository) acceptPromotionNoticeAt(partner, token string, clock func() time.Time) (*PromotionNotice, error) {
	var n *PromotionNotice
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPromotionPartner(tx, partner); err != nil {
			return err
		}
		var err error
		now := clock().UTC()
		n, err = (&Repository{db: tx}).promotionNoticeAt(partner, now)
		if err != nil {
			return err
		}
		if token != n.Token {
			return ErrPromotionConflict
		}
		if n.AcceptedAt != nil {
			return nil
		}
		// The acknowledgement timestamp is the same instant used to resolve its rules.
		ack := model.PromotionNoticeAcceptance{ID: newRepositoryID(), PartnerID: partner, Token: n.Token, RateBasisPoints: n.RateBasisPoints, CapEnabled: n.CapEnabled, ProfitBasisPoints: n.ProfitBasisPoints, TextVersion: 1, AcceptedAt: now}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ack).Error; err != nil {
			return err
		}
		n.AcceptedAt = &now
		return nil
	})
	return n, err
}
