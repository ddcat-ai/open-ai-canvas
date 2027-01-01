package repository

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

var ErrPromotionConflict = errors.New("推广配置已变化，请刷新后重试")
var ErrPromotionBinding = errors.New("客户已绑定、属于推广人或与推广人相同，不能绑定")

func (r *Repository) PromotionPartner(userID string) (*model.PromotionPartner, error) {
	if !r.db.Migrator().HasTable(&model.PromotionPartner{}) {
		return nil, gorm.ErrRecordNotFound
	}
	var partner model.PromotionPartner
	err := r.db.First(&partner, "user_id = ?", userID).Error
	return &partner, err
}

func (r *Repository) HasPromotionBinding(userID string) (bool, error) {
	if !r.db.Migrator().HasTable(&model.PromotionBinding{}) {
		return false, nil
	}
	var count int64
	if err := r.db.Model(&model.PromotionBinding{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Repository) PromotionPartners() ([]model.PromotionPartner, error) {
	items := []model.PromotionPartner{}
	err := r.db.Order("created_at DESC").Find(&items).Error
	return items, err
}

func (r *Repository) SavePromotionPartner(actorID, userID string, enabled bool, rate, version int64) error {
	if rate < 0 || rate > 10000 || version < 0 {
		return errors.New("推广比例或版本无效")
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.First(&user, "id = ?", userID).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", userID).UpdateColumn("id", userID).Error; err != nil {
			return err
		}
		var bound int64
		if err := tx.Model(&model.PromotionBinding{}).Where("user_id = ?", userID).Count(&bound).Error; err != nil {
			return err
		}
		if bound != 0 {
			return ErrPromotionBinding
		}
		now := time.Now().UTC()
		var current model.PromotionPartner
		err := tx.First(&current, "user_id = ?", userID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if version != 0 {
				return ErrPromotionConflict
			}
			current = model.PromotionPartner{UserID: userID, Enabled: enabled, RateBasisPoints: rate, Version: 1}
			if err := tx.Create(&current).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if current.Level == promotionLevel2 {
				// L2 rate and cap are bounded by the parent; they only change through
				// the L2 rate change flow, never through the generic partner setting.
				return promotionRule("二级推广人的参数需通过二级参数申请调整")
			}
			result := tx.Model(&model.PromotionPartner{}).Where("user_id = ? AND version = ?", userID, version).
				Updates(map[string]any{"enabled": enabled, "rate_basis_points": rate, "version": version + 1, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrPromotionConflict
			}
		}
		if err := tx.Model(&model.PromotionRate{}).Where("partner_id = ? AND ends_at IS NULL", userID).Update("ends_at", now).Error; err != nil {
			return err
		}
		if enabled {
			if err := tx.Create(&model.PromotionRate{ID: newRepositoryID(), PartnerID: userID, RateBasisPoints: rate, StartsAt: now, ActorID: actorID}).Error; err != nil {
				return err
			}
		} else if err := revokePromotionInvitationsOnDisable(tx, actorID, userID, now); err != nil {
			// A disabled L1 cannot take on new L2s: cancel what is still open.
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: userID, Action: "partner.configure", Detail: fmt.Sprintf("enabled=%t rateBPS=%d version=%d", enabled, rate, version+1)}).Error
	})
}

func (r *Repository) BindPromotionCustomer(actorID, partnerID, userID, label string) error {
	if partnerID == userID || strings.HasPrefix(userID, "co:") {
		return ErrPromotionBinding
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		// Lock both user rows in a stable order, also serializing against partner authorization.
		if err := lockPromotionUsers(tx, partnerID, userID); err != nil {
			return err
		}
		var partner model.PromotionPartner
		if err := tx.First(&partner, "user_id = ? AND enabled = ?", partnerID, true).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.PromotionPartner{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPromotionBinding
		}
		if err := tx.Model(&model.PromotionBinding{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPromotionBinding
		}
		return createPromotionBinding(tx, actorID, partnerID, userID, label)
	})
}

func createPromotionBinding(tx *gorm.DB, actorID, partnerID, userID, label string) error {
	now := time.Now().UTC()
	if err := tx.Create(&model.PromotionBinding{UserID: userID, PartnerID: partnerID, CustomerLabel: label, ActorID: actorID, CreatedAt: now}).Error; err != nil {
		return err
	}
	// Settlement reads ownership from history; the open interval starts at the
	// binding time, preserving the old "settled at or after binding" rule.
	if err := tx.Create(&model.PromotionBindingHistory{ID: newRepositoryID(), UserID: userID, PartnerID: partnerID, StartsAt: now, Operator: actorID, Reason: PromotionBindingHistoryBindReason, CreatedAt: now}).Error; err != nil {
		// An open interval without a binding row means inconsistent ownership;
		// report it as the existing binding conflict, and roll back the binding.
		if isPromotionOpenHistoryConflict(err) {
			return ErrPromotionBinding
		}
		return err
	}
	return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: userID, Action: "customer.bind", Detail: partnerID}).Error
}

func (r *Repository) PromotionCustomers(partnerID string) ([]model.PromotionBinding, error) {
	return r.promotionCustomersAt(partnerID, time.Now())
}

type PromotionConsumption struct {
	CustomerID      string `json:"customerId"`
	CustomerLabel   string `json:"customerLabel"`
	RateBasisPoints int64  `json:"rateBasisPoints"`
	Microcredits    int64  `json:"microcredits"`
	OrderCount      int64  `json:"orderCount"`
}

// Read existing final billing amounts, never reserves or preauthorization refunds.
// Monthly reads add no synchronous writes to model calls. This is a
// preview, not a payable statement until linked post-settlement refunds exist.
func (r *Repository) PromotionConsumption(partnerID string, start, end time.Time) ([]PromotionConsumption, error) {
	items := []PromotionConsumption{}
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var rates []model.PromotionRate
		if err := tx.Where("partner_id = ?", partnerID).Find(&rates).Error; err != nil {
			return err
		}
		ownership, err := promotionOwnershipIntervals(tx, partnerID)
		if err != nil {
			return err
		}
		byUser := map[string][]promotionOwnership{}
		for _, o := range ownership {
			byUser[o.UserID] = append(byUser[o.UserID], o)
		}
		// Historical SQLite timestamps can mix UTC and local offsets. The indexed
		// coarse window covers timezone offsets; exact comparisons use time.Time,
		// preserving sub-millisecond rate boundaries without SQLite date rounding.
		// One query reads orders of every customer that ever belonged to the
		// partner; ownership at settlement time is checked per order in memory.
		rows, err := tx.Table("billing_orders AS b").
			Select(promotionReportSubjectSQL+", COALESCE(b.promotion_attribution_state,''), COALESCE(label.customer_label,''), b.actual_amount_microcredits, b.settled_at").
			Joins("LEFT JOIN promotion_bindings label ON label.user_id = b.promotion_subject_key").
			Where("("+promotionBoundSQL+" AND b.promotion_partner_id = ?) OR ("+promotionLegacySQL+" AND b.user_id IN (?))", partnerID, promotionCustomerHistoryUsers(tx, partnerID)).
			Where("b.status = ? AND b.actual_amount_microcredits > 0 AND b.settled_at >= ? AND b.settled_at < ?", model.BillingStatusSettled, start.Add(-24*time.Hour), end.Add(24*time.Hour)).Rows()
		if err != nil {
			return err
		}
		defer rows.Close()
		type key struct {
			user string
			rate int64
		}
		grouped := map[key]*PromotionConsumption{}
		for rows.Next() {
			var user, state, label string
			var amount int64
			var settled time.Time
			if err := rows.Scan(&user, &state, &label, &amount, &settled); err != nil {
				return err
			}
			if settled.Before(start) || !settled.Before(end) {
				continue
			}
			owned := state == "bound"
			if owned && strings.HasPrefix(user, "co:") && !validPromotionCompanySubject(user) {
				continue
			}
			if !owned {
				for _, o := range byUser[user] {
					if o.contains(settled) {
						label, owned = o.CustomerLabel, true
						break
					}
				}
			}
			if !owned {
				continue
			}
			var matched *model.PromotionRate
			for i := range rates {
				v := &rates[i]
				if settled.Before(v.StartsAt) || (v.EndsAt != nil && !settled.Before(*v.EndsAt)) {
					continue
				}
				if matched != nil {
					return errors.New("推广比例历史存在重叠，停止试算")
				}
				matched = v
			}
			if matched == nil {
				continue
			}
			k := key{user, matched.RateBasisPoints}
			item := grouped[k]
			if item == nil {
				item = &PromotionConsumption{CustomerID: user, CustomerLabel: label, RateBasisPoints: k.rate}
				grouped[k] = item
			}
			if amount > math.MaxInt64-item.Microcredits {
				return errors.New("推广消费汇总超过整数上限")
			}
			item.Microcredits += amount
			item.OrderCount++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, item := range grouped {
			items = append(items, *item)
		}
		return nil
	})
	sort.Slice(items, func(i, j int) bool {
		if items[i].CustomerID == items[j].CustomerID {
			return items[i].RateBasisPoints < items[j].RateBasisPoints
		}
		return items[i].CustomerID < items[j].CustomerID
	})
	return items, err
}
