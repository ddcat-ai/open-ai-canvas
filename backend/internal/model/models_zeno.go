package model

import "time"

// UserZenoBinding stores a Zeno OAuth2 user's linked Zeno account and
// AES-GCM encrypted per-group API keys used server-side for Zeno system channels.
type UserZenoBinding struct {
	UserID            string    `gorm:"primaryKey;size:36" json:"userId"`
	ZenoUserID        int64     `gorm:"uniqueIndex;not null" json:"zenoUserId"`
	ZenoEmail         string    `gorm:"size:255;index" json:"zenoEmail"`
	ZenoUsername      string    `gorm:"size:128" json:"zenoUsername"`
	EncryptedKeysJSON string    `gorm:"type:text;not null" json:"-"`
	LastSyncedAt      time.Time `json:"lastSyncedAt"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (UserZenoBinding) TableName() string { return "user_zeno_bindings" }
