package model

import (
	"encoding/json"
	"strings"
	"time"
)

type DiscoverCanvasStatus string

const (
	DiscoverCanvasStatusDraft       DiscoverCanvasStatus = "draft"
	DiscoverCanvasStatusPublished   DiscoverCanvasStatus = "published"
	DiscoverCanvasStatusUnpublished DiscoverCanvasStatus = "unpublished"
)

func (s DiscoverCanvasStatus) IsValid() bool {
	switch s {
	case DiscoverCanvasStatusDraft, DiscoverCanvasStatusPublished, DiscoverCanvasStatusUnpublished:
		return true
	default:
		return false
	}
}

const (
	DiscoverCloneStatusRunning   = "running"
	DiscoverCloneStatusSucceeded = "succeeded"
	DiscoverCloneStatusFailed    = "failed"
)

// DiscoverCanvas 是管理员上架到「发现广场」的画布模板快照。
//
// 软删除约定：DeletedAt 为普通 *time.Time，查询须显式过滤 deleted_at IS NULL。
// 上架时冻结脱敏快照与资源白名单，隔离原作者后续编辑或删除对广场的影响。
type DiscoverCanvas struct {
	ID                      string               `json:"id" gorm:"primaryKey;size:36"`
	SourceCanvasID          string               `json:"sourceCanvasId" gorm:"index;size:80"`
	SourceUserID            string               `json:"sourceUserId" gorm:"index;size:36"`
	Title                   string               `json:"title" gorm:"size:200"`
	Description             string               `json:"description" gorm:"type:text"`
	CoverMode               string               `json:"-" gorm:"size:20;not null;default:''"`
	CoverResourceID         string               `json:"coverResourceId" gorm:"index;size:36"`
	Category                string               `json:"category" gorm:"index;size:64"`
	TagsJSON                string               `json:"-" gorm:"type:text"`
	SnapshotPayloadJSON     string               `json:"-" gorm:"type:text"`
	SnapshotResourceIDsJSON string               `json:"-" gorm:"type:text"`
	NodeCount               int                  `json:"nodeCount"`
	AssetCount              int                  `json:"assetCount"`
	TotalBytes              int64                `json:"totalBytes"`
	Status                  DiscoverCanvasStatus `json:"status" gorm:"index;size:24;index:idx_discover_canvases_status_sort,priority:1"`
	SortOrder               int                  `json:"sortOrder" gorm:"index;index:idx_discover_canvases_status_sort,priority:2"`
	ViewCount               int64                `json:"viewCount"`
	LikeCount               int64                `json:"likeCount" gorm:"index"`
	CloneCount              int64                `json:"cloneCount" gorm:"index"`
	CreatedBy               string               `json:"createdBy" gorm:"index;size:36"`
	PublishedAt             *time.Time           `json:"publishedAt,omitempty" gorm:"index"`
	DeletedAt               *time.Time           `json:"deletedAt,omitempty" gorm:"index"`
	CreatedAt               time.Time            `json:"createdAt"`
	UpdatedAt               time.Time            `json:"updatedAt"`
}

func (DiscoverCanvas) TableName() string { return "discover_canvases" }

// DiscoverCanvasLike 记录用户对发现画布的点赞，联合唯一索引防止重复点赞。
type DiscoverCanvasLike struct {
	ID         string    `json:"id" gorm:"primaryKey;size:36"`
	DiscoverID string    `json:"discoverId" gorm:"size:36;uniqueIndex:idx_discover_like_unique,priority:1"`
	UserID     string    `json:"userId" gorm:"size:36;index;uniqueIndex:idx_discover_like_unique,priority:2"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (DiscoverCanvasLike) TableName() string { return "discover_canvas_likes" }

// DiscoverCanvasClone 记录一次「一键同款」（方案 A 物理深拷贝）的进度与结果审计。
type DiscoverCanvasClone struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:36"`
	DiscoverID         string    `json:"discoverId" gorm:"index;size:36"`
	UserID             string    `json:"userId" gorm:"index;size:36"`
	Status             string    `json:"status" gorm:"index;size:24"`
	Progress           int       `json:"progress"`
	Stage              string    `json:"stage" gorm:"size:120"`
	NewCanvasID        string    `json:"newCanvasId,omitempty" gorm:"index;size:80"`
	CopiedAssetCount   int       `json:"copiedAssetCount"`
	CopiedBytes        int64     `json:"copiedBytes"`
	CopiedAssetIDsJSON string    `json:"-" gorm:"type:text"`
	Error              string    `json:"error,omitempty" gorm:"type:text"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func (DiscoverCanvasClone) TableName() string { return "discover_canvas_clones" }

func EncodeDiscoverStringSlice(items []string) string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	if len(out) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func DecodeDiscoverStringSlice(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}
