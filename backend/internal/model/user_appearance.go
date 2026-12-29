package model

import "time"

type UserAppearance struct {
	UserID                   string    `json:"-" gorm:"primaryKey;size:36"`
	BackgroundResourceID     string    `json:"backgroundResourceId" gorm:"size:36;index"`
	BackgroundMediaType      string    `json:"backgroundMediaType" gorm:"size:32"`
	BackgroundColor          string    `json:"backgroundColor" gorm:"size:7"`
	BackgroundPresetID       string    `json:"backgroundPresetId" gorm:"size:1"`
	DarkBackgroundResourceID string    `json:"darkBackgroundResourceId" gorm:"size:36;index"`
	DarkBackgroundMediaType  string    `json:"darkBackgroundMediaType" gorm:"size:32"`
	DarkBackgroundColor      string    `json:"darkBackgroundColor" gorm:"size:7"`
	DarkBackgroundPresetID   string    `json:"darkBackgroundPresetId" gorm:"size:1"`
	NightBackgroundDimmed    bool      `json:"nightBackgroundDimmed"`
	AssistantResourceID      string    `json:"-" gorm:"size:36;index"`
	AssistantAvatarJSON      string    `json:"-" gorm:"type:text"`
	UpdatedAt                time.Time `json:"-"`
}
