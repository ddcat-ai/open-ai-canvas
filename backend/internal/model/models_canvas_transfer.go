package model

import "time"

type CanvasTransferExport struct {
	ID            string `gorm:"primaryKey;size:36"`
	UserID        string `gorm:"index;size:36"`
	Mode          string `gorm:"size:16"`
	ClaimHash     string `json:"-" gorm:"size:64"`
	SnapshotJSON  string `json:"-" gorm:"type:text"`
	ResourcesJSON string `json:"-" gorm:"type:text"`
	Enabled       bool
	ExpiresAt     time.Time `gorm:"index"`
	CreatedAt     time.Time
}

type CanvasTransferImport struct {
	ID            string    `json:"id" gorm:"primaryKey;size:36"`
	UserID        string    `json:"-" gorm:"size:36;uniqueIndex:idx_transfer_import_request,priority:1;index"`
	RequestID     string    `json:"-" gorm:"size:100;uniqueIndex:idx_transfer_import_request,priority:2"`
	Digest        string    `json:"-" gorm:"size:64"`
	ExportID      string    `json:"-" gorm:"size:36"`
	Mode          string    `json:"mode" gorm:"size:16"`
	Status        string    `json:"status" gorm:"size:20;index"`
	SnapshotJSON  string    `json:"-" gorm:"type:text"`
	IdentityJSON  string    `json:"-" gorm:"type:text"`
	ResourcesJSON string    `json:"-" gorm:"type:text"`
	TargetJSON    string    `json:"-" gorm:"type:text"`
	ResultJSON    string    `json:"-" gorm:"type:text"`
	Error         string    `json:"error,omitempty" gorm:"type:text"`
	ErrorReason   string    `json:"reason,omitempty" gorm:"size:120"`
	ExpiresAt     time.Time `json:"expiresAt" gorm:"index"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
