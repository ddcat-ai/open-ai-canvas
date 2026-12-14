package model

import "time"

// ResourceObject 固定平台托管文件的原始位置；账号资源只持有引用，不能改写共享字节。
// 派生文件使用原始 ResourceID 和对象键，避免接收方创建重复播放副本。
type ResourceObject struct {
	ID                string `gorm:"primaryKey;size:64"`
	Status            string `gorm:"index;size:24"`
	ResourceID        string `gorm:"size:36"`
	Provider          string `gorm:"size:24"`
	Endpoint          string
	Bucket            string `gorm:"size:160"`
	StorageSettingID  string `gorm:"index;size:36"`
	ObjectKey         string
	ContentSHA256     string `gorm:"size:64"`
	Size              int64
	MimeType          string `gorm:"size:120"`
	Kind              string `gorm:"size:24"`
	Width             int
	Height            int
	DurationMs        int64
	ETag              string
	PlaybackStatus    string
	PlaybackObjectKey string
	ThumbnailStatus   string
	ThumbnailMimeType string
	ThumbnailSize     int64
	ThumbnailWidth    int
	ThumbnailHeight   int
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ResourceObjectPin 的 OwnerID 是容量归属账号或空间；ID 由导出包／导入会话生成。
type ResourceObjectPin struct {
	ID        string    `gorm:"primaryKey;size:160"`
	ObjectID  string    `gorm:"index;size:64"`
	OwnerID   string    `gorm:"index;size:80"`
	ExpiresAt time.Time `gorm:"index"`
	CreatedAt time.Time
}
