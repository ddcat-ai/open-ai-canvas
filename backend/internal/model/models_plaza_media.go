package model

// Only explicitly selected node media are pinned and copied with a reviewed graph.
type PlazaCanvasSnapshot struct {
	SourceRevision int64             `json:"sourceRevision"`
	Nodes          []map[string]any  `json:"nodes"`
	Connections    []map[string]any  `json:"connections"`
	MediaByNode    map[string]string `json:"mediaByNode"`
}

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
