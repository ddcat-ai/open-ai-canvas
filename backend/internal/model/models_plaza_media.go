package model

type PlazaWorkResource struct {
	WorkID     string    `gorm:"primaryKey;size:36"`
	ResourceID string    `gorm:"primaryKey;size:36;index"`
	Resource   *Resource `gorm:"foreignKey:ResourceID;constraint:OnDelete:RESTRICT"`
}

type PlazaCanvasOrigin struct {
	CanvasID       string `gorm:"primaryKey;size:80"`
	WorkID         string `gorm:"size:36;index;not null"`
	Author         string
	SourcePlatform string
	SourceURL      string
}
