package model

import "time"

const (
	UploadReservationKindUpload    = "upload"
	UploadReservationKindChunk     = "chunk"
	UploadReservationKindGenerated = "generated"
	UploadReservationKindReplay    = "replay"
)

// UploadStorageLock is the SQLite-compatible account lock row. PostgreSQL uses
// a transaction advisory lock; SQLite needs a real write to serialize instances
// that share the same database file.
type UploadStorageLock struct {
	UserID   string    `gorm:"primaryKey;size:64"`
	LockedAt time.Time `gorm:"not null"`
}

// UploadReservation survives process restarts; expiry, not process ownership,
// bounds its lifetime. Day records the UTC quota bucket charged at admission.
// AllowCrossLimit marks the account's single admitted upload that may push
// stored bytes past the capacity limit. Replay rows reserve no capacity and
// only keep an idempotent retry session alive while the ready resource exists.
type UploadReservation struct {
	ID              string    `gorm:"primaryKey;size:64"`
	UserID          string    `gorm:"index;size:64;not null"`
	Size            int64     `gorm:"not null"`
	Day             string    `gorm:"size:10;not null"`
	Kind            string    `gorm:"size:16;not null;default:''"`
	AllowCrossLimit bool      `gorm:"not null;default:false"`
	ExpiresAt       time.Time `gorm:"index;not null"`
}
