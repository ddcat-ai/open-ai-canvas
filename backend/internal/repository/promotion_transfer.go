package repository

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

var ErrPromotionTransferConflict = errors.New("客户转接请求冲突，请刷新后重试")

// All partners' intervals must be checked together, including future intervals.
func promotionCustomerTimeline(tx *gorm.DB, userID string) ([]model.PromotionBindingHistory, error) {
	rows := []model.PromotionBindingHistory{}
	if err := tx.Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].StartsAt.Before(rows[j].StartsAt) })
	for i, row := range rows {
		if row.EndsAt != nil && !row.EndsAt.After(row.StartsAt) {
			return nil, promotionRule("推广归属历史无效")
		}
		if i > 0 && (rows[i-1].EndsAt == nil || rows[i-1].EndsAt.After(row.StartsAt)) {
			return nil, promotionRule("推广归属历史重叠")
		}
	}
	return rows, nil
}

func promotionCurrentOwnership(rows []model.PromotionBindingHistory, now time.Time) *model.PromotionBindingHistory {
	for i := range rows {
		if (promotionOwnership{StartsAt: rows[i].StartsAt, EndsAt: rows[i].EndsAt}).contains(now) {
			return &rows[i]
		}
	}
	return nil
}

// A scoped request ID lives in the existing history primary key, so replay is
// durable without a second scheduling table. Only transfer rows use this prefix.
func promotionTransferID(actor, request string) string {
	digest := sha256.Sum256([]byte(actor + "\x00" + request))
	return fmt.Sprintf("tr%x", digest[:16])
}

func promotionTransferActor(tx *gorm.DB, actorID string) (*model.PromotionPartner, string, error) {
	var user model.User
	if err := tx.First(&user, "id = ?", actorID).Error; err != nil {
		return nil, "", err
	}
	if user.Status != model.UserStatusActive {
		return nil, "", promotionRule("账号不可用")
	}
	var actor model.PromotionPartner
	if err := tx.First(&actor, "user_id = ?", actorID).Error; err != nil {
		return nil, "", err
	}
	if !actor.Enabled {
		return nil, "", promotionRule("推广资格未开启")
	}
	root := actor.UserID
	if actor.Level == 2 && actor.ParentPartnerID != nil {
		root = *actor.ParentPartnerID
	} else if actor.Level != 1 || actor.ParentPartnerID != nil {
		return nil, "", promotionRule("推广关系无效")
	}
	if _, err := activeLevel1(tx, root); err != nil {
		return nil, "", err
	}
	return &actor, root, nil
}

func promotionTransferPermission(tx *gorm.DB, actor *model.PromotionPartner, root, source, target string) error {
	if source == target {
		return promotionRule("客户已经属于目标推广人")
	}
	if actor.Level == 2 {
		if source != actor.UserID || target != root {
			return promotionRule("二级推广人只能将自己的客户转回上级")
		}
	} else if !((source == root && target != root) || (source != root && target == root)) {
		return promotionRule("一级推广人只能下放直属客户或收回自己的二级客户")
	}
	for _, id := range []string{source, target} {
		if id == root {
			continue
		}
		var partner model.PromotionPartner
		if err := tx.First(&partner, "user_id = ?", id).Error; err != nil {
			return err
		}
		if partner.Level != 2 || partner.ParentPartnerID == nil || *partner.ParentPartnerID != root {
			return promotionRule("客户与目标必须属于同一一级推广人")
		}
		// Disabled L2 customers can be reclaimed by their L1, but cannot be assigned to a disabled target.
		if id == target && !partner.Enabled {
			return promotionRule("目标推广资格未开启")
		}
	}
	var user model.User
	if err := tx.First(&user, "id = ?", target).Error; err != nil {
		return err
	}
	if user.Status != model.UserStatusActive {
		return promotionRule("目标账号不可用")
	}
	return nil
}

func (r *Repository) TransferPromotionCustomer(actorID, userID, targetID, requestID, reason string, now time.Time) (*model.PromotionBindingHistory, error) {
	if strings.HasPrefix(userID, "co:") {
		return nil, promotionRule("公司客户仅可由管理员转移")
	}
	var result model.PromotionBindingHistory
	err := r.db.Transaction(func(tx *gorm.DB) error {
		_, root, err := promotionTransferActor(tx, actorID)
		if err != nil {
			return err
		}
		rows, err := promotionCustomerTimeline(tx, userID)
		if err != nil {
			return err
		}
		current := promotionCurrentOwnership(rows, now)
		source := ""
		if current != nil {
			source = current.PartnerID
		}
		ids := []string{actorID, root, userID, targetID}
		if source != "" {
			ids = append(ids, source)
		}
		if err := lockPromotionUsers(tx, ids...); err != nil {
			return err
		}
		actor, lockedRoot, err := promotionTransferActor(tx, actorID)
		if err != nil {
			return err
		}
		if root != lockedRoot {
			return ErrPromotionTransferConflict
		}
		rows, err = promotionCustomerTimeline(tx, userID)
		if err != nil {
			return err
		}
		current = promotionCurrentOwnership(rows, now)
		id := promotionTransferID(actorID, requestID)
		var existing model.PromotionBindingHistory
		err = tx.First(&existing, "id = ?", id).Error
		kind := fmt.Sprintf("transfer:l%d:", actor.Level)
		if err == nil {
			if existing.UserID != userID || existing.PartnerID != targetID || existing.Operator != actorID || existing.Reason != kind+reason {
				return ErrPromotionTransferConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if current == nil || current.PartnerID != source {
			return ErrPromotionTransferConflict
		}
		if err := promotionTransferPermission(tx, actor, root, source, targetID); err != nil {
			return err
		}
		for _, row := range rows {
			if row.StartsAt.After(now) {
				return ErrPromotionTransferConflict
			}
		}
		if current.EndsAt != nil {
			return ErrPromotionTransferConflict
		}
		effective := PromotionNextDayStart(now)
		if actor.Level == 2 {
			// Quota belongs to the customer across all L2 actors, in the effective Beijing month.
			month := effective.In(time.FixedZone("Asia/Shanghai", 8*60*60))
			for _, row := range rows {
				at := row.StartsAt.In(month.Location())
				if promotionIsL2Transfer(row) && at.Year() == month.Year() && at.Month() == month.Month() {
					return promotionRule("该客户本月已由二级推广人转出一次")
				}
			}
		}
		update := tx.Model(&model.PromotionBindingHistory{}).Where("id = ? AND ends_at IS NULL", current.ID).Update("ends_at", effective)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrPromotionTransferConflict
		}
		result = model.PromotionBindingHistory{ID: id, UserID: userID, PartnerID: targetID, StartsAt: effective, Operator: actorID, Reason: kind + reason, CreatedAt: now.UTC()}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		if _, err := promotionCustomerTimeline(tx, userID); err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: userID, Action: "customer.transfer", Detail: fmt.Sprintf("from=%s to=%s effective=%s history=%s", source, targetID, effective.Format(time.RFC3339), id)}).Error
	})
	if isPromotionOpenHistoryConflict(err) {
		err = ErrPromotionTransferConflict
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// This deliberately contains no account, contact, cost, markup or rate data.
type PromotionTransferCustomer struct {
	PromotionCompanySubject
	CustomerID       string     `json:"customerId,omitempty"`
	CustomerLabel    string     `json:"customerLabel"`
	PartnerID        string     `json:"partnerId"`
	PendingPartnerID string     `json:"pendingPartnerId,omitempty"`
	EffectiveAt      *time.Time `json:"effectiveAt,omitempty"`
	CanTransfer      bool       `json:"canTransfer"`
	DisabledReason   string     `json:"disabledReason"`
	NextEffectiveAt  time.Time  `json:"nextEffectiveAt"`
}

func (r *Repository) PromotionTransferCustomers(actorID string, now time.Time) ([]PromotionTransferCustomer, error) {
	items := []PromotionTransferCustomer{}
	err := r.db.Transaction(func(tx *gorm.DB) error {
		actor, root, err := promotionTransferActor(tx, actorID)
		if err != nil {
			return err
		}
		partners := []string{actorID}
		hasActiveDownline := false
		if actor.Level == 1 {
			options, err := (&Repository{db: tx}).PromotionActiveDownlines(root)
			if err != nil {
				return err
			}
			hasActiveDownline = len(options) > 0
			var children []model.PromotionPartner
			if err := tx.Where("parent_partner_id = ? AND level = ?", root, 2).Find(&children).Error; err != nil {
				return err
			}
			for _, child := range children {
				partners = append(partners, child.UserID)
			}
		}
		allowed := map[string]bool{}
		for _, id := range partners {
			allowed[id] = true
		}
		var users []string
		if err := tx.Model(&model.PromotionBindingHistory{}).Distinct("user_id").Where("partner_id IN ?", partners).Pluck("user_id", &users).Error; err != nil {
			return err
		}
		sort.Strings(users)
		for _, user := range users {
			rows, err := promotionCustomerTimeline(tx, user)
			if err != nil {
				return err
			}
			current := promotionCurrentOwnership(rows, now)
			if current == nil || !allowed[current.PartnerID] {
				continue
			}
			var binding model.PromotionBinding
			if err := tx.First(&binding, "user_id = ?", user).Error; err != nil {
				return err
			}
			subject := promotionCompanySubject(user, binding.CustomerLabel)
			item := PromotionTransferCustomer{PromotionCompanySubject: subject, CustomerID: user, CustomerLabel: binding.CustomerLabel, PartnerID: current.PartnerID}
			item.CanTransfer, item.DisabledReason, item.NextEffectiveAt = promotionTransferAvailability(rows, actor.Level, now)
			if current.EndsAt != nil {
				item.CanTransfer = false
				if item.DisabledReason == "" {
					item.DisabledReason = "已有归属变更安排"
				}
			}
			if item.CanTransfer && actor.Level == 1 && current.PartnerID == root && !hasActiveDownline {
				item.CanTransfer = false
				item.DisabledReason = "暂无可接收的二级推广人"
			}
			if subject.CompanyID != "" {
				item.CustomerID = ""
				item.CanTransfer = false
				item.DisabledReason = "公司客户仅可由管理员转移"
			}
			for _, row := range rows {
				if row.StartsAt.After(now) {
					item.PendingPartnerID = row.PartnerID
					at := row.StartsAt
					item.EffectiveAt = &at
					break
				}
			}
			items = append(items, item)
		}
		return nil
	})
	return items, err
}

// Binding rows retain stable labels and the original bind metadata. Ownership
// consumers must resolve history at the read time, never the stale partner_id.
func (r *Repository) promotionCustomersAt(partnerID string, now time.Time) ([]model.PromotionBinding, error) {
	items := []model.PromotionBinding{}
	var users []string
	if err := r.db.Model(&model.PromotionBindingHistory{}).Distinct("user_id").Where("partner_id = ?", partnerID).Pluck("user_id", &users).Error; err != nil {
		return nil, err
	}
	for _, user := range users {
		rows, err := promotionCustomerTimeline(r.db, user)
		if err != nil {
			return nil, err
		}
		current := promotionCurrentOwnership(rows, now)
		if current == nil || current.PartnerID != partnerID {
			continue
		}
		var binding model.PromotionBinding
		if err := r.db.First(&binding, "user_id = ?", user).Error; err != nil {
			return nil, err
		}
		binding.PartnerID = current.PartnerID
		items = append(items, binding)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	return items, nil
}

// Keep quota markers machine-readable independently of the operator's note.
func promotionIsL2Transfer(row model.PromotionBindingHistory) bool {
	return strings.HasPrefix(row.Reason, "transfer:l2:")
}
