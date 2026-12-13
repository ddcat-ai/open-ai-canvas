package model

import "time"

// DatabaseBackup stores only encrypted artifact metadata. Storage credentials
// remain in encrypted, immutable storage locations; recovery identities are files.
type DatabaseBackup struct {
	ID                 string     `json:"id" gorm:"primaryKey;size:36"`
	Status             string     `json:"status" gorm:"size:24;index:idx_database_backup_status_created,priority:1"`
	Trigger            string     `json:"trigger" gorm:"size:16"`
	DatabaseType       string     `json:"databaseType" gorm:"size:16"`
	Filename           string     `json:"filename" gorm:"size:160"`
	Size               int64      `json:"size"`
	SHA256             string     `json:"sha256" gorm:"size:80"`
	CreatedAt          time.Time  `json:"createdAt" gorm:"index:idx_database_backup_status_created,priority:2;index"`
	StartedAt          *time.Time `json:"startedAt,omitempty"`
	FinishedAt         *time.Time `json:"finishedAt,omitempty"`
	UpdatedAt          time.Time  `json:"-"`
	Error              string     `json:"error,omitempty" gorm:"type:text"`
	LocalAvailable     bool       `json:"localAvailable"`
	RemoteAvailable    bool       `json:"remoteAvailable"`
	StorageLabel       string     `json:"storageLabel" gorm:"size:256"`
	KeyFingerprint     string     `json:"keyFingerprint" gorm:"size:80"`
	ScheduleSlot       string     `json:"-" gorm:"size:160;uniqueIndex"`
	ActiveSlot         *string    `json:"-" gorm:"size:24;uniqueIndex"`
	LeaseOwner         string     `json:"-" gorm:"size:80"`
	LeaseExpiresAt     *time.Time `json:"-" gorm:"index"`
	CancelRequested    bool       `json:"-"`
	LocalOwner         string     `json:"-" gorm:"size:80;index"`
	StorageLocationID  string     `json:"-" gorm:"size:80"`
	ObjectKey          string     `json:"-" gorm:"size:1024"`
	SettingsJSON       string     `json:"-" gorm:"type:text"`
	CleanupError       string     `json:"cleanupError,omitempty" gorm:"type:text"`
	ArtifactReconciled bool       `json:"-"`
}
