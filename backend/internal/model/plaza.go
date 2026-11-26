package model

import "time"

type PlazaCredit struct {
	Author         string `json:"author"`
	SourcePlatform string `json:"sourcePlatform"`
	SourceURL      string `json:"sourceUrl,omitempty"`
}

type PlazaWork struct {
	DurationMs      int64         `json:"durationMs,omitempty"`
	OriginalCredits []PlazaCredit `gorm:"serializer:json;type:text" json:"originalCredits,omitempty"`
	CopyNodeIDs     []string      `gorm:"serializer:json;type:text" json:"copyNodeIds,omitempty"`
	ID              string        `gorm:"primaryKey;size:36" json:"id"`
	SubmitterID     string        `gorm:"size:36;index;not null" json:"submitterId"`
	CandidateID     string        `gorm:"size:36;index" json:"candidateId,omitempty"`
	Status          string        `gorm:"size:20;not null;index" json:"status"`
	Title           string        `gorm:"size:220;not null" json:"title"`
	Description     string        `gorm:"type:text" json:"description"`
	Category        string        `gorm:"size:100" json:"category"`
	Author          string        `gorm:"size:220" json:"author"`
	SourcePlatform  string        `gorm:"size:100" json:"sourcePlatform"`
	SourceURL       string        `gorm:"type:text" json:"sourceUrl"`
	MediaType       string        `gorm:"size:16" json:"mediaType"`
	MediaResourceID string        `gorm:"size:100" json:"mediaResourceId,omitempty"`
	CoverResourceID string        `gorm:"size:100" json:"coverResourceId,omitempty"`
	MediaURL        string        `gorm:"type:text" json:"mediaUrl"`
	CoverURL        string        `gorm:"type:text" json:"coverUrl"`
	ProjectID       string        `gorm:"size:120" json:"projectId,omitempty"`
	FocusNodeID     string        `gorm:"size:180" json:"focusNodeId,omitempty"`
	SnapshotJSON    string        `gorm:"type:text" json:"-"`
	DisplayConsent  bool          `json:"displayConsent"`
	RightsNote      string        `gorm:"type:text" json:"rightsNote"`
	RemixRequested  bool          `json:"remixRequested"`
	Previewed       bool          `json:"previewed"`
	RemixEnabled    bool          `json:"remixEnabled"`
	Featured        bool          `json:"featured"`
	ReviewerID      string        `gorm:"size:36" json:"reviewerId,omitempty"`
	ReviewNote      string        `gorm:"type:text" json:"reviewNote"`
	PublishedAt     *time.Time    `json:"publishedAt,omitempty"`
	CreatedAt       time.Time     `json:"createdAt"`
	UpdatedAt       time.Time     `json:"updatedAt"`
}

type PlazaCandidate struct {
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	SourceID    string    `gorm:"size:64;uniqueIndex;not null" json:"sourceId"`
	SourceURL   string    `gorm:"type:text" json:"sourceUrl"`
	Title       string    `gorm:"size:220" json:"title"`
	Author      string    `gorm:"size:220" json:"author"`
	Description string    `gorm:"type:text" json:"description"`
	CoverURL    string    `gorm:"type:text" json:"coverUrl"`
	MediaURL    string    `gorm:"type:text" json:"mediaUrl"`
	ProjectUUID string    `gorm:"size:128" json:"projectUuid"`
	SnapshotID  string    `gorm:"size:128" json:"snapshotId"`
	WorkID      string    `gorm:"size:36" json:"workId"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
