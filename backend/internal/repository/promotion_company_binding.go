package repository

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Company names are snapshotted at bind time. List endpoints never traverse memberships.
type PromotionCompanySubject struct {
	CustomerType string `json:"customerType"`
	CompanyID    string `json:"companyId,omitempty"`
	CompanyName  string `json:"companyName,omitempty"`
}

func promotionCompanySubject(key, label string) PromotionCompanySubject {
	if company, ok := strings.CutPrefix(key, "co:"); ok && model.PromotionCompanyKey(company) == key {
		return PromotionCompanySubject{CustomerType: "company", CompanyID: company, CompanyName: label}
	}
	return PromotionCompanySubject{CustomerType: "personal"}
}

type PromotionCompanyOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (r *Repository) PromotionCompanyOptions() ([]PromotionCompanyOption, error) {
	items := []PromotionCompanyOption{}
	err := r.db.Model(&model.Team{}).Select("id, name").Where("parent_id = '' AND status = ?", model.TeamActive).Order("name, id").Scan(&items).Error
	if err != nil {
		return nil, err
	}
	valid := items[:0]
	for _, item := range items {
		if model.PromotionCompanyKey(item.ID) != "" {
			valid = append(valid, item)
		}
	}
	return valid, nil
}

// A write lock on the existing team serializes even the first bind, for which
// there is no binding or history row to lock. Always acquire it before user locks.
func lockPromotionCompany(tx *gorm.DB, id string) (*PromotionCompanyOption, error) {
	if model.PromotionCompanyKey(id) == "" {
		return nil, promotionRule("公司编号无效")
	}
	q := tx.Model(&model.Team{}).Where("id = ? AND parent_id = '' AND status = ?", id, model.TeamActive).UpdateColumn("id", id)
	if q.Error != nil {
		return nil, q.Error
	}
	if q.RowsAffected != 1 {
		return nil, promotionRule("请选择有效的顶级公司，不可选择小组")
	}
	var company PromotionCompanyOption
	err := tx.Model(&model.Team{}).Select("id, name").Where("id = ?", id).Take(&company).Error
	return &company, err
}

func lockPromotionCompanyTarget(tx *gorm.DB, partnerID string) error {
	if err := lockPromotionUsers(tx, partnerID); err != nil {
		return err
	}
	_, _, err := promotionTransferActor(tx, partnerID)
	return err
}

func (r *Repository) BindPromotionCompany(actorID, partnerID, companyID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		company, err := lockPromotionCompany(tx, companyID)
		if err != nil {
			return err
		}
		if err := lockPromotionCompanyTarget(tx, partnerID); err != nil {
			return err
		}
		key := model.PromotionCompanyKey(companyID)
		var count int64
		if err := tx.Model(&model.PromotionBinding{}).Where("user_id = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPromotionBinding
		}
		if err := tx.Model(&model.PromotionBindingHistory{}).Where("user_id = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPromotionBinding
		}
		return createPromotionBinding(tx, actorID, partnerID, key, company.Name)
	})
}

func (r *Repository) TransferPromotionCompany(actorID, companyID, expected, target, reason string) error {
	if expected == "" || target == "" || expected == target || strings.TrimSpace(reason) == "" {
		return promotionRule("必须选择不同的目标推广人并填写转移原因")
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := lockPromotionCompany(tx, companyID); err != nil {
			return err
		}
		if err := lockPromotionCompanyTarget(tx, target); err != nil {
			return err
		}
		key := model.PromotionCompanyKey(companyID)
		var binding model.PromotionBinding
		if err := tx.First(&binding, "user_id = ?", key).Error; err != nil {
			return err
		}
		rows, err := promotionCustomerTimeline(tx, key)
		if err != nil {
			return err
		}
		at := time.Now().UTC().Truncate(time.Microsecond)
		current := promotionCurrentOwnership(rows, at)
		if current == nil || current.PartnerID != expected || current.EndsAt != nil || !at.After(current.StartsAt) {
			return ErrPromotionTransferConflict
		}
		q := tx.Model(&model.PromotionBindingHistory{}).Where("id = ? AND partner_id = ? AND ends_at IS NULL", current.ID, expected).Update("ends_at", at)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return ErrPromotionTransferConflict
		}
		row := model.PromotionBindingHistory{ID: newRepositoryID(), UserID: key, PartnerID: target, StartsAt: at, Operator: actorID, Reason: "transfer:admin:" + reason, CreatedAt: at}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actorID, TargetID: key, Action: "company.transfer", Detail: "from=" + expected + " to=" + target + " history=" + row.ID}).Error
	})
}

type PromotionAdminCustomer struct {
	PromotionCompanySubject
	UserID        string    `json:"userId,omitempty"`
	PartnerID     string    `json:"partnerId"`
	CustomerLabel string    `json:"customerLabel"`
	ActorID       string    `json:"actorId"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (r *Repository) PromotionAdminCustomers(partnerID string) ([]PromotionAdminCustomer, error) {
	rows, err := r.PromotionCustomers(partnerID)
	if err != nil {
		return nil, err
	}
	items := make([]PromotionAdminCustomer, 0, len(rows))
	for _, row := range rows {
		subject := promotionCompanySubject(row.UserID, row.CustomerLabel)
		item := PromotionAdminCustomer{PromotionCompanySubject: subject, PartnerID: row.PartnerID, CustomerLabel: row.CustomerLabel, ActorID: row.ActorID, CreatedAt: row.CreatedAt}
		if subject.CompanyID == "" {
			item.UserID = row.UserID
		}
		items = append(items, item)
	}
	return items, nil
}
