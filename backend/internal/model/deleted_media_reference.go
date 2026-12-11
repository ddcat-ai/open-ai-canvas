package model

import "time"

const (
	DeletedMediaAsset    = "asset"
	DeletedMediaResource = "resource"
)

// DeletedMediaReference survives object deletion and prevents task recovery from recreating deleted media.
type DeletedMediaReference struct {
	UserID    string `gorm:"primaryKey;size:80"`
	Kind      string `gorm:"primaryKey;size:16"`
	ID        string `gorm:"primaryKey;size:80"`
	CreatedAt time.Time
}
