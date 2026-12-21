package model

import "time"

// MediaParseLog 只记录用量和结算状态，不保存原始分享内容和响应。
type MediaParseLog struct {
	ID                  string    `gorm:"primaryKey;size:36" json:"id"`
	UserID              string    `gorm:"size:36;uniqueIndex:idx_parse_request;index:idx_parse_user_time" json:"userId"`
	RequestKey          string    `gorm:"size:64;uniqueIndex:idx_parse_request" json:"-"`
	OrderID             string    `gorm:"size:36" json:"orderId,omitempty"`
	Platform            string    `gorm:"size:48" json:"platform"`
	Status              string    `gorm:"size:16;index:idx_parse_state_time" json:"status"`
	Media               string    `gorm:"size:128" json:"media"`
	Failure             string    `gorm:"size:256" json:"failure"`
	ChargedMicrocredits int64     `json:"chargedMicrocredits"`
	ElapsedMs           int64     `json:"elapsedMs"`
	CreatedAt           time.Time `gorm:"index;index:idx_parse_user_time;index:idx_parse_state_time" json:"createdAt"`
}
