package model

import "time"

// Each submission is retained so a paid statement can reference the reviewed details.
type PromotionPayoutAccount struct {
	ID         string     `json:"id" gorm:"primaryKey;size:36"`
	PartnerID  string     `json:"-" gorm:"size:36;index:idx_promotion_payout_revision,priority:1;uniqueIndex:idx_promotion_payout_version,priority:1"`
	Version    int64      `json:"version" gorm:"index:idx_promotion_payout_revision,priority:2;uniqueIndex:idx_promotion_payout_version,priority:2"`
	Method     string     `json:"method" gorm:"size:24"`
	Holder     string     `json:"holder" gorm:"size:120"`
	Account    string     `json:"account" gorm:"size:120"`
	Bank       string     `json:"bank" gorm:"size:120"`
	Status     string     `json:"status" gorm:"size:24"`
	ReviewNote string     `json:"reviewNote" gorm:"size:500"`
	ReviewedBy string     `json:"-" gorm:"size:36"`
	ReviewedAt *time.Time `json:"reviewedAt"`
	HasImage   bool       `json:"hasImage"`
	ImageData  []byte     `json:"-"`
	CreatedAt  time.Time  `json:"createdAt"`
}

type PromotionNoticeAcceptance struct {
	ID                string    `json:"-" gorm:"primaryKey;size:36"`
	PartnerID         string    `json:"-" gorm:"size:36;uniqueIndex:idx_promotion_notice_ack,priority:1"`
	Token             string    `json:"token" gorm:"size:100;uniqueIndex:idx_promotion_notice_ack,priority:2"`
	RateBasisPoints   int64     `json:"rateBasisPoints"`
	CapEnabled        bool      `json:"capEnabled"`
	ProfitBasisPoints int64     `json:"profitBasisPoints"`
	TextVersion       int64     `json:"textVersion"`
	AcceptedAt        time.Time `json:"acceptedAt"`
}
