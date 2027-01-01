package model

import "time"

// Revisions are append-only. Orders use the revision effective at settlement.
type PromotionCapPolicy struct {
	Version           int64     `json:"version" gorm:"primaryKey;autoIncrement:false"`
	Enabled           bool      `json:"enabled"`
	ProfitBasisPoints int64     `json:"profitBasisPoints"`
	StartsAtNS        int64     `json:"-" gorm:"uniqueIndex"`
	StartsAt          time.Time `json:"startsAt"`
	ActorID           string    `json:"-" gorm:"size:36"`
}
