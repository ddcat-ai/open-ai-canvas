package repository

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Bound orders use the immutable settlement decision, not the employee or a
// later binding. Only an unambiguously personal historical order may consult
// binding history. In particular an empty team_id alone is not proof.
const promotionPersonalSQL = `COALESCE(b.team_id, '') = '' AND COALESCE(b.membership_id, '') = '' AND b.user_id <> '' AND substr(b.user_id,1,3) <> 'co:' AND (COALESCE(b.billing_account_id, '') = '' OR b.billing_account_id = 'personal:' || b.user_id)`
const promotionLegacySQL = `COALESCE(b.promotion_attribution_state, '') = '' AND COALESCE(b.promotion_subject_key,'') = '' AND COALESCE(b.promotion_partner_id,'') = '' AND (` + promotionPersonalSQL + `)`
const promotionBoundSQL = `b.promotion_attribution_state = 'bound' AND b.promotion_partner_id <> '' AND ((` + promotionPersonalSQL + ` AND b.promotion_subject_key = b.user_id) OR (b.team_id <> '' AND length(b.promotion_subject_key) = 35 AND substr(b.promotion_subject_key,1,3) = 'co:'))`
const promotionReportSubjectSQL = `CASE WHEN b.promotion_attribution_state = 'bound' THEN b.promotion_subject_key ELSE b.user_id END`

func promotionReportIdentity(o model.BillingOrder) (subject, partner string) {
	personal := o.UserID != "" && !strings.HasPrefix(o.UserID, "co:") && o.TeamID == "" && o.MembershipID == "" && (o.BillingAccountID == "" || o.BillingAccountID == model.PersonalCreditAccountID(o.UserID))
	switch o.PromotionAttributionState {
	case "":
		if personal && o.PromotionPartnerID == "" && o.PromotionSubjectKey == "" {
			return o.UserID, ""
		}
	case "bound":
		if o.PromotionPartnerID != "" && ((personal && o.PromotionSubjectKey == o.UserID) || (o.TeamID != "" && validPromotionCompanySubject(o.PromotionSubjectKey))) {
			return o.PromotionSubjectKey, o.PromotionPartnerID
		}
	}
	return "", ""
}

// Historical ownership and frozen ownership are disjoint inputs. Generate
// windows once per distinct frozen subject (not once per order); the current
// binding is read only for its label. Both paths can then group an old and a
// new personal order into the same statement row.
func promotionReportingIntervals(tx *gorm.DB, partner string, start, end time.Time) ([]promotionOwnership, error) {
	history, err := promotionOwnershipIntervals(tx, partner)
	if err != nil {
		return nil, err
	}
	var frozen []promotionOwnership
	err = tx.Table("billing_orders b").Select("DISTINCT b.promotion_subject_key AS user_id, b.promotion_partner_id AS snapshot_partner, COALESCE(label.customer_label, '') AS customer_label").Joins("LEFT JOIN promotion_bindings label ON label.user_id = b.promotion_subject_key").Where(promotionBoundSQL).Where("b.promotion_partner_id = ? AND b.status = ? AND b.settled_at_ns >= ? AND b.settled_at_ns < ?", partner, model.BillingStatusSettled, start.UnixNano(), end.UnixNano()).Scan(&frozen).Error
	for _, owner := range frozen {
		if !strings.HasPrefix(owner.UserID, "co:") || validPromotionCompanySubject(owner.UserID) {
			history = append(history, owner)
		}
	}
	return history, err
}

func validPromotionCompanySubject(key string) bool {
	id, ok := strings.CutPrefix(key, "co:")
	return ok && model.PromotionCompanyKey(id) == key
}

func promotionWindowFilter(batch []promotionWindow) (string, []any) {
	clauses := make([]string, 0, len(batch))
	args := make([]any, 0, 4*len(batch))
	for _, w := range batch {
		clauses = append(clauses, "(report_subject = ? AND report_partner = ? AND settled_at_ns >= ? AND settled_at_ns < ?)")
		args = append(args, w.user, w.snapshotPartner, w.from, w.to)
	}
	return strings.Join(clauses, " OR "), args
}
