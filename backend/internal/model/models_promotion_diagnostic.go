package model

import "time"

// PromotionDailyDiagnostic is independent of the successful daily job marker.
type PromotionDailyDiagnostic struct {
	PartnerID   string `gorm:"primaryKey;size:64"`
	Revision    int64  `gorm:"not null;default:0"`
	AttemptedAt *time.Time
	TargetDay   string `gorm:"size:10"`
	FailedMonth string `gorm:"size:7"`
	Status      string `gorm:"size:16;not null;default:unknown"`
	Reason      string `gorm:"size:40"`
	Summary     string `gorm:"size:160"`
}

func (PromotionDailyDiagnostic) TableName() string { return "promotion_daily_diagnostics" }
