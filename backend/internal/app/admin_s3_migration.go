package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"

	"gorm.io/gorm"
)

const (
	adminS3MigrationDefaultPageSize = 20
	adminS3MigrationMaxPageSize     = 50
	s3MigrationProbeTimeout         = 20 * time.Second
)

const (
	s3MigrationVerificationSHA256Match       = "sha256_match"
	s3MigrationVerificationSizeOnly          = "size_only"
	s3MigrationVerificationSizeOnlyConfirmed = "size_only_confirmed"
	s3MigrationVerificationSizeMismatch      = "size_mismatch"
	s3MigrationVerificationHashMismatch      = "hash_mismatch"
	s3MigrationVerificationNotFound          = "not_found"
	s3MigrationVerificationForbidden         = "forbidden"
	s3MigrationVerificationTimeout           = "timeout"
	s3MigrationVerificationUnavailable       = "unavailable"
	s3MigrationVerificationSkipped           = "skipped"
)

const (
	s3MigrationReasonSourceNotReady        = "source_not_ready"
	s3MigrationReasonSourceKeyMissing      = "source_key_missing"
	s3MigrationReasonSourceLocal           = "source_local"
	s3MigrationReasonSourceNotS3           = "source_not_s3"
	s3MigrationReasonSourcePersonalStorage = "source_personal_storage"
	s3MigrationReasonSourceOwnership       = "source_ownership_unknown"
	s3MigrationReasonAlreadyTarget         = "already_target"
	s3MigrationReasonNoReadyResources      = "no_ready_resources"
	s3MigrationReasonResourceNotReady      = "resource_not_ready"
	s3MigrationReasonExportPinned          = "export_pinned"
	s3MigrationReasonDeletionPending       = "deletion_pending"
	s3MigrationReasonThumbnailBusy         = "thumbnail_busy"
	s3MigrationReasonPlaybackBusy          = "playback_busy"
	s3MigrationReasonObjectNotFound        = "object_not_found"
	s3MigrationReasonConfirmationRequired  = "confirmation_required"
	s3MigrationReasonTargetChanged         = "target_changed"
	s3MigrationReasonSourceChanged         = "source_changed"
	s3MigrationReasonSourceBusy            = "source_busy"
	s3MigrationReasonTargetObjectConflict  = "target_object_conflict"
)

var probeS3MigrationObject = storage.ProbeS3Object

type AdminS3MigrationTarget struct {
	StorageLocationID string     `json:"storageLocationId"`
	Provider          string     `json:"provider"`
	Region            string     `json:"region"`
	TestedAt          *time.Time `json:"testedAt,omitempty"`
}

type AdminS3MigrationObject struct {
	ObjectID         string `json:"objectId"`
	Provider         string `json:"provider"`
	StorageSettingID string `json:"storageSettingId,omitempty"`
	Kind             string `json:"kind,omitempty"`
	MimeType         string `json:"mimeType,omitempty"`
	Size             int64  `json:"size"`
	ResourceCount    int    `json:"resourceCount"`
	Eligible         bool   `json:"eligible"`
	Reason           string `json:"reason,omitempty"`
	Message          string `json:"message,omitempty"`
}

type AdminS3MigrationScanPage struct {
	Target     AdminS3MigrationTarget       `json:"target"`
	Items      []AdminS3MigrationObject     `json:"items"`
	NextCursor string                       `json:"nextCursor,omitempty"`
	HasMore    bool                         `json:"hasMore"`
	Totals     repository.S3MigrationTotals `json:"totals"`
}

type AdminS3MigrationVerifyRequest struct {
	Cursor                  string `json:"cursor"`
	Limit                   int    `json:"limit"`
	TargetStorageLocationID string `json:"targetStorageLocationId,omitempty"`
}

type AdminS3MigrationVerifyItem struct {
	AdminS3MigrationObject
	Verification         string `json:"verification"`
	Readable             bool   `json:"readable"`
	SizeMatched          bool   `json:"sizeMatched"`
	ContentVerified      bool   `json:"contentVerified"`
	RequiresConfirmation bool   `json:"requiresConfirmation"`
	Detail               string `json:"detail,omitempty"`
}

type AdminS3MigrationVerifyCounts struct {
	ContentVerified int `json:"contentVerified"`
	SizeOnly        int `json:"sizeOnly"`
	Failed          int `json:"failed"`
	Skipped         int `json:"skipped"`
}

type AdminS3MigrationVerifyPage struct {
	Target            AdminS3MigrationTarget       `json:"target"`
	Items             []AdminS3MigrationVerifyItem `json:"items"`
	NextCursor        string                       `json:"nextCursor,omitempty"`
	HasMore           bool                         `json:"hasMore"`
	NeedsConfirmation []string                     `json:"needsConfirmation"`
	Counts            AdminS3MigrationVerifyCounts `json:"counts"`
}

type AdminS3MigrationSwitchRequest struct {
	TargetStorageLocationID string   `json:"targetStorageLocationId"`
	ObjectIDs               []string `json:"objectIds"`
	ConfirmSizeOnly         bool     `json:"confirmSizeOnly"`
}

type AdminS3MigrationSwitchItem struct {
	ObjectID       string   `json:"objectId"`
	Size           int64    `json:"size,omitempty"`
	ResourceCount  int      `json:"resourceCount,omitempty"`
	TargetObjectID string   `json:"targetObjectId,omitempty"`
	ResourceIDs    []string `json:"resourceIds,omitempty"`
	Verification   string   `json:"verification,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	Message        string   `json:"message,omitempty"`
}

type AdminS3MigrationSwitchResult struct {
	Target            AdminS3MigrationTarget       `json:"target"`
	Switched          []AdminS3MigrationSwitchItem `json:"switched"`
	Skipped           []AdminS3MigrationSwitchItem `json:"skipped"`
	NeedsConfirmation []string                     `json:"needsConfirmation"`
	TargetChanged     bool                         `json:"targetChanged"`
}

type s3MigrationTarget struct {
	Location model.StorageLocation
	Setting  ossSettingValue
}

type s3MigrationEligibility struct {
	Eligible bool
	Reason   string
	Message  string
}

type s3MigrationObjectContext struct {
	target    *s3MigrationTarget
	resources map[string][]model.Resource
	locations map[string]model.StorageLocation
	pins      map[string]int64
	deletions map[string]bool
}

type s3MigrationVerification struct {
	Result               string
	Readable             bool
	SizeMatched          bool
	ContentVerified      bool
	RequiresConfirmation bool
	Detail               string
	ETag                 string
	Err                  error
}

func (s *Service) AdminS3MigrationCandidates(ctx context.Context, actor *model.User, cursor string, limit int) (*AdminS3MigrationScanPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cursor, err := normalizeS3MigrationCursor(cursor)
	if err != nil {
		return nil, err
	}
	target, err := s.platformS3MigrationTarget()
	if err != nil {
		return nil, err
	}
	limit = normalizeS3MigrationPageSize(limit)
	objects, hasMore, err := s.repo.S3MigrationCandidates(cursor, limit, target.Setting.Provider, target.Setting.Endpoint, target.Setting.Bucket)
	if err != nil {
		return nil, err
	}
	lookup, err := s.loadS3MigrationObjectContext(objects, target)
	if err != nil {
		return nil, err
	}
	items := make([]AdminS3MigrationObject, 0, len(objects))
	for index := range objects {
		object := &objects[index]
		items = append(items, adminS3MigrationObjectView(object, lookup.resources[object.ID], lookup.eligibility(object)))
	}
	page := &AdminS3MigrationScanPage{
		Target:  adminS3MigrationTargetView(target),
		Items:   items,
		HasMore: hasMore,
	}
	if hasMore && len(objects) > 0 {
		page.NextCursor = objects[len(objects)-1].ID
	}
	page.Totals, err = s.repo.S3MigrationTotals(target.Setting.Provider, target.Setting.Endpoint, target.Setting.Bucket)
	if err != nil {
		return nil, err
	}
	return page, nil
}

func (s *Service) AdminS3MigrationVerify(ctx context.Context, actor *model.User, req AdminS3MigrationVerifyRequest) (*AdminS3MigrationVerifyPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cursor, err := normalizeS3MigrationCursor(req.Cursor)
	if err != nil {
		return nil, err
	}
	target, err := s.platformS3MigrationTarget()
	if err != nil {
		return nil, err
	}
	if err := requireS3MigrationTargetID(req.TargetStorageLocationID, target); err != nil {
		return nil, err
	}
	limit := normalizeS3MigrationPageSize(req.Limit)
	objects, hasMore, err := s.repo.S3MigrationCandidates(cursor, limit, target.Setting.Provider, target.Setting.Endpoint, target.Setting.Bucket)
	if err != nil {
		return nil, err
	}
	lookup, err := s.loadS3MigrationObjectContext(objects, target)
	if err != nil {
		return nil, err
	}
	items := make([]AdminS3MigrationVerifyItem, 0, len(objects))
	needsConfirmation := []string{}
	counts := AdminS3MigrationVerifyCounts{}
	for index := range objects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		current, unchanged, err := s.currentS3MigrationTarget(target)
		if err != nil {
			return nil, err
		}
		if !unchanged {
			return nil, s3MigrationTargetChangedError()
		}
		object := &objects[index]
		eligibility := lookup.eligibility(object)
		item := AdminS3MigrationVerifyItem{
			AdminS3MigrationObject: adminS3MigrationObjectView(object, lookup.resources[object.ID], eligibility),
		}
		if !eligibility.Eligible {
			item.Verification = s3MigrationVerificationSkipped
			item.Reason = eligibility.Reason
			item.Detail = eligibility.Message
			counts.Skipped++
			items = append(items, item)
			continue
		}
		verification := s.verifyS3MigrationObject(ctx, current, object)
		if verification.Err != nil {
			return nil, verification.Err
		}
		item.Verification = verification.Result
		item.Readable = verification.Readable
		item.SizeMatched = verification.SizeMatched
		item.ContentVerified = verification.ContentVerified
		item.RequiresConfirmation = verification.RequiresConfirmation
		item.Detail = verification.Detail
		switch verification.Result {
		case s3MigrationVerificationSHA256Match:
			counts.ContentVerified++
		case s3MigrationVerificationSizeOnly:
			counts.SizeOnly++
			needsConfirmation = append(needsConfirmation, object.ID)
		default:
			counts.Failed++
		}
		items = append(items, item)
	}
	page := &AdminS3MigrationVerifyPage{
		Target:            adminS3MigrationTargetView(target),
		Items:             items,
		HasMore:           hasMore,
		NeedsConfirmation: needsConfirmation,
		Counts:            counts,
	}
	if hasMore && len(objects) > 0 {
		page.NextCursor = objects[len(objects)-1].ID
	}
	return page, nil
}

func (s *Service) AdminS3MigrationSwitch(ctx context.Context, actor *model.User, req AdminS3MigrationSwitchRequest) (*AdminS3MigrationSwitchResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.TargetStorageLocationID) == "" {
		return nil, BadAuthRequest("请提供目标存储位置")
	}
	objectIDs, err := normalizeS3MigrationObjectIDs(req.ObjectIDs)
	if err != nil {
		return nil, err
	}
	target, err := s.platformS3MigrationTarget()
	if err != nil {
		return nil, err
	}
	if err := requireS3MigrationTargetID(req.TargetStorageLocationID, target); err != nil {
		return nil, err
	}
	objects, err := s.repo.ResourceObjectsByIDs(objectIDs)
	if err != nil {
		return nil, err
	}
	lookup, err := s.loadS3MigrationObjectContext(objects, target)
	if err != nil {
		return nil, err
	}
	objectsByID := make(map[string]*model.ResourceObject, len(objects))
	for index := range objects {
		objectsByID[objects[index].ID] = &objects[index]
	}
	result := &AdminS3MigrationSwitchResult{
		Target:            adminS3MigrationTargetView(target),
		Switched:          []AdminS3MigrationSwitchItem{},
		Skipped:           []AdminS3MigrationSwitchItem{},
		NeedsConfirmation: []string{},
	}
	for index, objectID := range objectIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		object := objectsByID[objectID]
		if object == nil {
			result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{ObjectID: objectID, Reason: s3MigrationReasonObjectNotFound, Message: "对象不存在或已被回收"})
			continue
		}
		resources := lookup.resources[object.ID]
		current, unchanged, err := s.currentS3MigrationTarget(target)
		if err != nil {
			return nil, err
		}
		if !unchanged {
			result.TargetChanged = true
			result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
				ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
				Reason: s3MigrationReasonTargetChanged, Message: "平台 S3 目标存储已变化，请重新扫描",
			})
			for _, remaining := range objectIDs[index+1:] {
				result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
					ObjectID: remaining, Reason: s3MigrationReasonTargetChanged, Message: "平台 S3 目标存储已变化，未执行",
				})
			}
			return result, nil
		}
		eligibility := lookup.eligibility(object)
		if !eligibility.Eligible {
			result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
				ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
				Reason: eligibility.Reason, Message: eligibility.Message,
			})
			continue
		}
		verification := s.verifyS3MigrationObject(ctx, current, object)
		if verification.Err != nil {
			return nil, verification.Err
		}
		if verification.Result != s3MigrationVerificationSHA256Match && verification.Result != s3MigrationVerificationSizeOnly {
			result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
				ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
				Verification: verification.Result, Reason: verification.Result, Message: verification.Detail,
			})
			continue
		}
		if verification.Result == s3MigrationVerificationSizeOnly && !req.ConfirmSizeOnly {
			result.NeedsConfirmation = append(result.NeedsConfirmation, object.ID)
			result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
				ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
				Verification: verification.Result, Reason: s3MigrationReasonConfirmationRequired, Message: verification.Detail,
			})
			continue
		}
		switchVerification := verification.Result
		if switchVerification == s3MigrationVerificationSizeOnly {
			switchVerification = s3MigrationVerificationSizeOnlyConfirmed
		}
		targetObjectID := repository.ResourceObjectIdentity(&model.Resource{
			Provider: target.Setting.Provider, Endpoint: target.Setting.Endpoint, Bucket: target.Setting.Bucket, ObjectKey: object.ObjectKey,
		})
		audit, err := newAdminAuditEvent(actor, "storage.s3_migration.switch", "resource_object", object.ID, "管理员切换历史平台 S3 对象绑定", map[string]any{
			"targetStorageLocationId": target.Location.ID,
			"sourceStorageLocationId": object.StorageSettingID,
			"targetObjectId":          targetObjectID,
			"objectKey":               object.ObjectKey,
			"size":                    object.Size,
			"verification":            switchVerification,
		})
		if err != nil {
			return nil, err
		}
		params := repository.S3MigrationSwitchParams{
			SourceObjectID:           object.ID,
			TargetLocationID:         target.Location.ID,
			TargetProvider:           target.Setting.Provider,
			TargetEndpoint:           target.Setting.Endpoint,
			TargetBucket:             target.Setting.Bucket,
			TargetLocationDigest:     target.Location.LocationDigest,
			TargetTestedDigest:       target.Location.TestedDigest,
			TargetETag:               verification.ETag,
			ExpectedProvider:         object.Provider,
			ExpectedEndpoint:         object.Endpoint,
			ExpectedBucket:           object.Bucket,
			ExpectedStorageSettingID: object.StorageSettingID,
			ExpectedObjectKey:        object.ObjectKey,
			ExpectedSize:             object.Size,
			ExpectedContentSHA256:    object.ContentSHA256,
			Audit:                    *audit,
			Now:                      time.Now(),
		}
		s.storageMu.Lock()
		switched, switchErr := s.repo.SwitchS3MigrationObject(params)
		s.storageMu.Unlock()
		if switchErr != nil {
			if errors.Is(switchErr, repository.ErrS3MigrationTargetChanged) {
				result.TargetChanged = true
				result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
					ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
					Verification: verification.Result, Reason: s3MigrationReasonTargetChanged, Message: "平台 S3 目标存储已变化，请重新扫描",
				})
				for _, remaining := range objectIDs[index+1:] {
					result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
						ObjectID: remaining, Reason: s3MigrationReasonTargetChanged, Message: "平台 S3 目标存储已变化，未执行",
					})
				}
				return result, nil
			}
			switch {
			case errors.Is(switchErr, repository.ErrS3MigrationSourceBusy):
				result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
					ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
					Verification: verification.Result, Reason: s3MigrationReasonSourceBusy, Message: "来源对象新增了保留引用、删除任务或派生文件，请重新扫描",
				})
			case errors.Is(switchErr, repository.ErrS3MigrationSourceChanged):
				result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
					ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
					Verification: verification.Result, Reason: s3MigrationReasonSourceChanged, Message: "来源绑定已变化，请重新扫描",
				})
			case errors.Is(switchErr, repository.ErrS3MigrationTargetObjectConflict):
				result.Skipped = append(result.Skipped, AdminS3MigrationSwitchItem{
					ObjectID: object.ID, Size: object.Size, ResourceCount: len(resources),
					Verification: verification.Result, Reason: s3MigrationReasonTargetObjectConflict, Message: "目标位置已有不兼容的物理对象记录",
				})
			default:
				return nil, switchErr
			}
			continue
		}
		result.Switched = append(result.Switched, AdminS3MigrationSwitchItem{
			ObjectID: object.ID, Size: object.Size, ResourceCount: switched.ResourceCount,
			TargetObjectID: switched.TargetObjectID, ResourceIDs: switched.ResourceIDs, Verification: switchVerification,
		})
	}
	return result, nil
}

func (s *Service) platformS3MigrationTarget() (*s3MigrationTarget, error) {
	_, current, err := s.readOSSSetting()
	if err != nil {
		return nil, err
	}
	current = normalizeOSSSetting(current)
	if !current.Enabled || current.Provider != s3Provider {
		return nil, BadAuthRequest("当前平台未启用 S3 对象存储，无法迁移历史 S3 绑定")
	}
	if current.StorageLocationID == "" {
		return nil, BadAuthRequest("平台 S3 配置尚未通过连接测试")
	}
	location, err := s.repo.StorageLocation(current.StorageLocationID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, BadAuthRequest("平台 S3 目标存储位置不存在，请重新连接测试")
		}
		return nil, err
	}
	if location.Scope != "platform" || location.OwnerID != "" || strings.ToLower(strings.TrimSpace(location.Provider)) != s3Provider {
		return nil, BadAuthRequest("平台 S3 目标存储归属无效")
	}
	if !location.Active || location.TestedAt == nil || location.TestedDigest == "" {
		return nil, BadAuthRequest("平台 S3 目标存储未激活或尚未通过连接测试")
	}
	if location.LocationDigest != storageLocationDigest(current) || location.TestedDigest != storageTestDigest(current) {
		return nil, BadAuthRequest("平台 S3 配置或凭据已变化，请重新连接测试")
	}
	return &s3MigrationTarget{Location: *location, Setting: current}, nil
}

func requireS3MigrationTargetID(value string, target *s3MigrationTarget) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if value != target.Location.ID {
		return NewAppError(http.StatusConflict, "平台 S3 目标存储已变化，请重新扫描")
	}
	return nil
}

// currentS3MigrationTarget 在每个对象处理前重新解析当前平台目标。位置 ID、位置摘要或测试
// 摘要任一变化都视为目标已变化；调用方必须停止本批，不能继续向过期目标发探测请求。
func (s *Service) currentS3MigrationTarget(expected *s3MigrationTarget) (*s3MigrationTarget, bool, error) {
	current, err := s.platformS3MigrationTarget()
	if err != nil {
		var appErr *AppError
		if errors.As(err, &appErr) && appErr.Status == http.StatusBadRequest {
			return nil, false, nil
		}
		return nil, false, err
	}
	if expected == nil ||
		current.Location.ID != expected.Location.ID ||
		current.Location.LocationDigest != expected.Location.LocationDigest ||
		current.Location.TestedDigest != expected.Location.TestedDigest ||
		current.Location.Active != expected.Location.Active ||
		current.Location.TestedAt == nil || expected.Location.TestedAt == nil ||
		current.Setting.Provider != expected.Setting.Provider ||
		current.Setting.Endpoint != expected.Setting.Endpoint ||
		current.Setting.Bucket != expected.Setting.Bucket {
		return nil, false, nil
	}
	return current, true, nil
}

func s3MigrationTargetChangedError() *AppError {
	err := NewAppError(http.StatusConflict, "平台 S3 目标存储已变化，请重新扫描")
	err.Reason = ErrorReason(s3MigrationReasonTargetChanged)
	return err
}

func adminS3MigrationTargetView(target *s3MigrationTarget) AdminS3MigrationTarget {
	return AdminS3MigrationTarget{
		StorageLocationID: target.Location.ID,
		Provider:          s3Provider,
		Region:            target.Setting.Region,
		TestedAt:          target.Location.TestedAt,
	}
}

func (s *Service) loadS3MigrationObjectContext(objects []model.ResourceObject, target *s3MigrationTarget) (*s3MigrationObjectContext, error) {
	objectIDs := make([]string, 0, len(objects))
	locationIDs := make([]string, 0, len(objects))
	seenLocations := make(map[string]bool, len(objects))
	for index := range objects {
		objectIDs = append(objectIDs, objects[index].ID)
		if locationID := strings.TrimSpace(objects[index].StorageSettingID); locationID != "" && !seenLocations[locationID] {
			seenLocations[locationID] = true
			locationIDs = append(locationIDs, locationID)
		}
	}
	resources, err := s.repo.ResourcesByObjectIDs(objectIDs)
	if err != nil {
		return nil, err
	}
	resourcesByObject := make(map[string][]model.Resource, len(objects))
	resourceIDs := make([]string, 0, len(resources))
	for index := range resources {
		resourcesByObject[resources[index].ObjectID] = append(resourcesByObject[resources[index].ObjectID], resources[index])
		resourceIDs = append(resourceIDs, resources[index].ID)
	}
	locations, err := s.repo.StorageLocationsByIDs(locationIDs)
	if err != nil {
		return nil, err
	}
	locationsByID := make(map[string]model.StorageLocation, len(locations))
	for index := range locations {
		locationsByID[locations[index].ID] = locations[index]
	}
	pins, err := s.repo.ActiveResourceObjectPins(objectIDs, time.Now())
	if err != nil {
		return nil, err
	}
	deletions, err := s.repo.ActiveResourceDeletionReferences(objectIDs, resourceIDs)
	if err != nil {
		return nil, err
	}
	return &s3MigrationObjectContext{
		target: target, resources: resourcesByObject, locations: locationsByID, pins: pins, deletions: deletions,
	}, nil
}

func (c *s3MigrationObjectContext) eligibility(object *model.ResourceObject) s3MigrationEligibility {
	if object.Status == "migrated" {
		return s3MigrationSkip(s3MigrationReasonAlreadyTarget, "对象已经完成迁移")
	}
	if object.Status != "ready" {
		return s3MigrationSkip(s3MigrationReasonSourceNotReady, "来源对象已不是可迁移状态")
	}
	if strings.TrimSpace(object.ObjectKey) == "" {
		return s3MigrationSkip(s3MigrationReasonSourceKeyMissing, "来源对象缺少完整对象键")
	}
	provider := normalizedResourceProvider(object.Provider)
	if provider == "local" {
		return s3MigrationSkip(s3MigrationReasonSourceLocal, "本地存储资源不在本迁移范围")
	}
	if provider != s3Provider {
		return s3MigrationSkip(s3MigrationReasonSourceNotS3, "来源不是平台 S3 历史资源")
	}
	if strings.TrimSpace(object.StorageSettingID) == "" {
		return s3MigrationSkip(s3MigrationReasonSourceOwnership, "无法确认来源存储位置的平台归属")
	}
	location, ok := c.locations[object.StorageSettingID]
	if !ok {
		return s3MigrationSkip(s3MigrationReasonSourceOwnership, "无法确认来源存储位置的平台归属")
	}
	switch location.Scope {
	case "user":
		return s3MigrationSkip(s3MigrationReasonSourcePersonalStorage, "来源是个人对象存储，不能由平台迁移")
	case "platform":
		if strings.TrimSpace(location.OwnerID) != "" || strings.ToLower(strings.TrimSpace(location.Provider)) != s3Provider {
			return s3MigrationSkip(s3MigrationReasonSourceOwnership, "无法确认来源存储位置的平台归属")
		}
	default:
		return s3MigrationSkip(s3MigrationReasonSourceOwnership, "无法确认来源存储位置的平台归属")
	}
	targetObjectID := repository.ResourceObjectIdentity(&model.Resource{
		Provider: c.target.Setting.Provider, Endpoint: c.target.Setting.Endpoint, Bucket: c.target.Setting.Bucket, ObjectKey: object.ObjectKey,
	})
	if targetObjectID == object.ID {
		return s3MigrationSkip(s3MigrationReasonAlreadyTarget, "对象已经位于当前平台 S3 目标存储")
	}
	resources := c.resources[object.ID]
	if c.pins[object.ID] > 0 {
		return s3MigrationSkip(s3MigrationReasonExportPinned, "对象仍被导出包保留引用")
	}
	if len(resources) == 0 {
		return s3MigrationSkip(s3MigrationReasonNoReadyResources, "对象没有关联的就绪资源")
	}
	for index := range resources {
		if c.deletions[resources[index].ID] {
			return s3MigrationSkip(s3MigrationReasonDeletionPending, "对象存在待处理删除任务")
		}
	}
	if c.deletions[object.ID] {
		return s3MigrationSkip(s3MigrationReasonDeletionPending, "对象存在待处理删除任务")
	}
	for index := range resources {
		if resources[index].Status != model.ResourceStatusReady {
			return s3MigrationSkip(s3MigrationReasonResourceNotReady, "共享资源尚未全部就绪")
		}
	}
	if repository.S3MigrationThumbnailBusy(object, resources) {
		return s3MigrationSkip(s3MigrationReasonThumbnailBusy, "资源存在缩略图文件或生成任务，阶段一不迁移派生文件")
	}
	if repository.S3MigrationPlaybackBusy(object, resources) {
		return s3MigrationSkip(s3MigrationReasonPlaybackBusy, "资源存在播放副本或转码任务，阶段一不迁移派生文件")
	}
	return s3MigrationEligibility{Eligible: true}
}

func s3MigrationSkip(reason string, message string) s3MigrationEligibility {
	return s3MigrationEligibility{Reason: reason, Message: message}
}

func adminS3MigrationObjectView(object *model.ResourceObject, resources []model.Resource, eligibility s3MigrationEligibility) AdminS3MigrationObject {
	return AdminS3MigrationObject{
		ObjectID:         object.ID,
		Provider:         normalizedResourceProvider(object.Provider),
		StorageSettingID: object.StorageSettingID,
		Kind:             object.Kind,
		MimeType:         object.MimeType,
		Size:             object.Size,
		ResourceCount:    len(resources),
		Eligible:         eligibility.Eligible,
		Reason:           eligibility.Reason,
		Message:          eligibility.Message,
	}
}

func (s *Service) verifyS3MigrationObject(ctx context.Context, target *s3MigrationTarget, object *model.ResourceObject) s3MigrationVerification {
	probeCtx, cancel := context.WithTimeout(ctx, s3MigrationProbeTimeout)
	probe, probeErr := probeS3MigrationObject(probeCtx, target.Setting, object.ObjectKey)
	timedOut := errors.Is(probeCtx.Err(), context.DeadlineExceeded)
	cancel()
	if err := ctx.Err(); err != nil {
		return s3MigrationVerification{Err: err}
	}
	if probeErr != nil {
		result, detail := s3MigrationProbeFailure(probeErr, timedOut)
		return s3MigrationVerification{Result: result, Detail: detail}
	}
	if probe == nil || !probe.Readable {
		return s3MigrationVerification{Result: s3MigrationVerificationUnavailable, Detail: "目标对象暂时不可读取"}
	}
	if probe.Size != object.Size {
		return s3MigrationVerification{
			Result: s3MigrationVerificationSizeMismatch, Readable: true, SizeMatched: false,
			Detail: fmt.Sprintf("目标对象大小 %d 字节，与来源记录 %d 字节不一致", probe.Size, object.Size),
		}
	}
	sourceSHA := normalizeS3MigrationSHA256(object.ContentSHA256)
	targetSHA := normalizeS3MigrationSHA256(probe.SHA256)
	if sourceSHA != "" && targetSHA != "" {
		if sourceSHA == targetSHA {
			return s3MigrationVerification{
				Result: s3MigrationVerificationSHA256Match, Readable: true, SizeMatched: true, ContentVerified: true,
				Detail: "目标对象 SHA-256 与来源记录一致", ETag: probe.ETag,
			}
		}
		return s3MigrationVerification{
			Result: s3MigrationVerificationHashMismatch, Readable: true, SizeMatched: true, ContentVerified: false,
			Detail: "目标对象 SHA-256 与来源记录不一致",
		}
	}
	return s3MigrationVerification{
		Result: s3MigrationVerificationSizeOnly, Readable: true, SizeMatched: true, ContentVerified: false, RequiresConfirmation: true,
		Detail: "目标对象可读且大小一致；未取得可用于严格比较的受信任 SHA-256，需要显式确认后才能切换",
		ETag:   probe.ETag,
	}
}

func s3MigrationProbeFailure(err error, timedOut bool) (string, string) {
	if timedOut {
		return s3MigrationVerificationTimeout, "读取目标对象超时"
	}
	var probeErr *storage.S3ObjectProbeError
	if errors.As(err, &probeErr) {
		switch probeErr.Kind {
		case storage.S3ObjectProbeNotFound:
			return s3MigrationVerificationNotFound, "目标桶中不存在完整的对象键"
		case storage.S3ObjectProbeForbidden:
			return s3MigrationVerificationForbidden, "目标存储拒绝读取该对象，请检查目标桶读取权限"
		case storage.S3ObjectProbeTimeout:
			return s3MigrationVerificationTimeout, "读取目标对象超时"
		}
	}
	return s3MigrationVerificationUnavailable, "目标对象暂时不可读取"
}

func normalizeS3MigrationSHA256(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) != 64 {
		return ""
	}
	data, err := hex.DecodeString(value)
	if err != nil || len(data) != 32 {
		return ""
	}
	return value
}

func normalizeS3MigrationPageSize(limit int) int {
	if limit <= 0 {
		return adminS3MigrationDefaultPageSize
	}
	if limit > adminS3MigrationMaxPageSize {
		return adminS3MigrationMaxPageSize
	}
	return limit
}

func normalizeS3MigrationCursor(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "", nil
	}
	if !isS3MigrationObjectID(value) {
		return "", BadAuthRequest("迁移游标无效")
	}
	return value, nil
}

func normalizeS3MigrationObjectIDs(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, BadAuthRequest("请选择要迁移的对象")
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			return nil, BadAuthRequest("对象 ID 不能为空")
		}
		if !isS3MigrationObjectID(value) {
			return nil, BadAuthRequest("对象 ID 无效")
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	if len(result) == 0 {
		return nil, BadAuthRequest("请选择要迁移的对象")
	}
	if len(result) > adminS3MigrationMaxPageSize {
		return nil, BadAuthRequest("单次最多迁移 50 个对象")
	}
	return result, nil
}

func isS3MigrationObjectID(value string) bool {
	if len(value) != 64 {
		return false
	}
	data, err := hex.DecodeString(value)
	return err == nil && len(data) == 32 && value == strings.ToLower(value)
}
