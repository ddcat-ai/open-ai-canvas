package model

import "time"

// PromotionPartner is explicit authorization, not an automatically granted user feature.
// Level 1 partners have no parent; level 2 partners belong to exactly one level 1 partner.
// Level/ParentPartnerID stay out of JSON until the L2 API step defines the views.
type PromotionPartner struct {
	UserID          string    `json:"userId" gorm:"primaryKey;size:36"`
	Enabled         bool      `json:"enabled"`
	RateBasisPoints int64     `json:"rateBasisPoints"`
	Level           int       `json:"-" gorm:"not null;default:1"`
	ParentPartnerID *string   `json:"-" gorm:"size:36;index"`
	Version         int64     `json:"version"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// Rates are half-open time intervals: a change closes the active interval and
// appends a new one. CapBasisPoints is the level 2 personal margin cap; it is
// NULL for level 1 rows, which keep using the global cap policy.
type PromotionRate struct {
	ID              string     `json:"id" gorm:"primaryKey;size:36"`
	PartnerID       string     `json:"partnerId" gorm:"size:36;index:idx_promotion_rate_period,priority:1"`
	RateBasisPoints int64      `json:"rateBasisPoints"`
	CapBasisPoints  *int64     `json:"-"`
	StartsAt        time.Time  `json:"startsAt" gorm:"index:idx_promotion_rate_period,priority:2"`
	EndsAt          *time.Time `json:"endsAt"`
	ActorID         string     `json:"actorId" gorm:"size:36"`
}

// Binding is immutable in v1. Paid-account/team ownership can be added without
// exposing customers' prompts or media to their referral partner.
type PromotionBinding struct {
	UserID        string    `json:"userId" gorm:"primaryKey;size:36"`
	PartnerID     string    `json:"partnerId" gorm:"size:36;index"`
	CustomerLabel string    `json:"customerLabel" gorm:"size:120"`
	ActorID       string    `json:"actorId" gorm:"size:36"`
	CreatedAt     time.Time `json:"createdAt"`
}

// PromotionBindingHistory records which partner owned a customer over a
// half-open interval [StartsAt, EndsAt). The open interval (EndsAt NULL) mirrors
// the current PromotionBinding row.
type PromotionBindingHistory struct {
	ID        string     `json:"id" gorm:"primaryKey;size:36"`
	UserID    string     `json:"userId" gorm:"size:36;not null;index:idx_promotion_binding_history_user,priority:1"`
	PartnerID string     `json:"partnerId" gorm:"size:36;not null;index:idx_promotion_binding_history_partner,priority:1"`
	StartsAt  time.Time  `json:"startsAt" gorm:"not null;index:idx_promotion_binding_history_user,priority:2;index:idx_promotion_binding_history_partner,priority:2"`
	EndsAt    *time.Time `json:"endsAt"`
	Operator  string     `json:"operator" gorm:"size:36"`
	Reason    string     `json:"reason" gorm:"size:200"`
	CreatedAt time.Time  `json:"createdAt"`
}

const (
	PromotionInvitationPending  = "pending"
	PromotionInvitationAccepted = "accepted"
	PromotionInvitationRejected = "rejected"
	PromotionInvitationRevoked  = "revoked"
)

// PromotionInvitation is a level 1 partner's invitation for a user to become
// their level 2 partner. A partial unique index keeps at most one pending
// invitation per invitee.
type PromotionInvitation struct {
	ID               string     `json:"id" gorm:"primaryKey;size:36"`
	InviterPartnerID string     `json:"inviterPartnerId" gorm:"size:36;not null;index"`
	InviteeUserID    string     `json:"inviteeUserId" gorm:"size:36;not null;index"`
	Status           string     `json:"status" gorm:"size:16;not null;default:'pending'"`
	RateBasisPoints  int64      `json:"rateBasisPoints" gorm:"not null"`
	CapBasisPoints   int64      `json:"capBasisPoints" gorm:"not null"`
	RespondedAt      *time.Time `json:"respondedAt"`
	RevokedAt        *time.Time `json:"revokedAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

const (
	PromotionRateChangePending   = "pending"
	PromotionRateChangeApproved  = "approved"
	PromotionRateChangeRejected  = "rejected"
	PromotionRateChangeWithdrawn = "withdrawn"
	// PromotionRateChangeSuperseded marks an approval whose scheduled interval
	// was replaced by a later approval before it took effect.
	PromotionRateChangeSuperseded = "superseded"
)

// PromotionRateChangeRequest is a level 1 partner's request to change a level
// 2 partner's rate or cap after the first setting. A partial unique index keeps
// at most one pending request per level 2 partner.
type PromotionRateChangeRequest struct {
	ID                 string     `json:"id" gorm:"primaryKey;size:36"`
	L1PartnerID        string     `json:"l1PartnerId" gorm:"size:36;not null;index"`
	L2PartnerID        string     `json:"l2PartnerId" gorm:"size:36;not null;index"`
	OldRateBasisPoints int64      `json:"oldRateBasisPoints" gorm:"not null"`
	NewRateBasisPoints int64      `json:"newRateBasisPoints" gorm:"not null"`
	OldCapBasisPoints  int64      `json:"oldCapBasisPoints" gorm:"not null"`
	NewCapBasisPoints  int64      `json:"newCapBasisPoints" gorm:"not null"`
	Status             string     `json:"status" gorm:"size:16;not null;default:'pending'"`
	ReviewerID         string     `json:"reviewerId" gorm:"size:36"`
	ReviewNote         string     `json:"reviewNote" gorm:"size:500"`
	ReviewedAt         *time.Time `json:"reviewedAt"`
	EffectiveAt        *time.Time `json:"effectiveAt"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

type PromotionAudit struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	ActorID   string    `json:"actorId" gorm:"size:36"`
	TargetID  string    `json:"targetId" gorm:"size:36;index"`
	Action    string    `json:"action" gorm:"size:40"`
	Detail    string    `json:"detail" gorm:"size:500"`
	CreatedAt time.Time `json:"createdAt"`
}
