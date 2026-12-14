package app

import (
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type ResourceAccessOptions = assets.AccessOptions
type ResourceAccessRequest = assets.AccessRequest
type ResourceAccess = assets.ResourceAccess

type ResourceAccessFailure struct {
	Code    int    `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"msg"`
}
type ResourceAccessResult struct {
	ResourceID string                 `json:"resourceId"`
	Access     *ResourceAccess        `json:"access,omitempty"`
	Error      *ResourceAccessFailure `json:"error,omitempty"`
}

func (s *Service) ResourceAccessBatch(userID string, requests []ResourceAccessRequest) ([]ResourceAccessResult, error) {
	if userID == "" {
		return nil, Unauthorized("请先登录")
	}
	if len(requests) == 0 || len(requests) > 100 {
		return nil, BadAuthRequest("每批资源访问请求须为 1–100 项")
	}
	ids := make([]string, 0, len(requests))
	options := make([]ResourceAccessOptions, len(requests))
	results := make([]ResourceAccessResult, len(requests))
	for index, request := range requests {
		results[index].ResourceID = request.ResourceID
		normalized, err := assets.NormalizeAccessOptions(request.AccessOptions, false)
		if err != nil {
			results[index].Error = resourceAccessFailure(err)
			continue
		}
		options[index] = normalized
		ids = append(ids, request.ResourceID)
	}
	owned, readErr := s.repo.ResourcesForUserIDs(userID, ids)
	byID := make(map[string]*model.Resource, len(owned))
	for index := range owned {
		byID[owned[index].ID] = &owned[index]
	}
	type storageKey struct {
		ownerID, locationID, provider, endpoint, bucket string
	}
	type storageResult struct {
		setting ossSettingValue
		err     error
	}
	storageByLocation := make(map[storageKey]storageResult)
	storageFor := func(resource *model.Resource) (ossSettingValue, error) {
		key := storageKey{resource.UserID, resource.StorageSettingID, resource.Provider, resource.Endpoint, resource.Bucket}
		resolved, cached := storageByLocation[key]
		if !cached {
			resolved.setting, resolved.err = s.resourceAccessStorageSetting(resource)
			storageByLocation[key] = resolved
		}
		return resolved.setting, resolved.err
	}
	for index := range results {
		item := &results[index]
		if item.Error != nil {
			continue
		}
		resource, err := byID[item.ResourceID], readErr
		if err == nil && resource == nil {
			resource, err = s.officialResourceForUser(userID, item.ResourceID)
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = NotFound("资源不存在或不可访问")
		}
		if err == nil {
			item.Access, err = s.resolveResourceAccessWithStorage(resource, options[index], storageFor)
		}
		if err != nil {
			item.Error = resourceAccessFailure(err)
		}
	}
	return results, nil
}

func resourceAccessFailure(err error) *ResourceAccessFailure {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return &ResourceAccessFailure{Code: appErr.Code, Reason: string(appErr.Reason), Message: appErr.Message}
	}
	return &ResourceAccessFailure{Code: 500, Reason: "resource_access_failed", Message: "资源访问失败"}
}

func (s *Service) resolveResourceAccess(resource *model.Resource, options ResourceAccessOptions) (*ResourceAccess, error) {
	return s.resolveResourceAccessWithStorage(resource, options, s.resourceAccessStorageSetting)
}

func (s *Service) resourceAccessStorageSetting(resource *model.Resource) (ossSettingValue, error) {
	setting, err := s.ossSettingForResource(resource.UserID, resource)
	if err != nil {
		return ossSettingValue{}, WrapAppError(503, "无法解析资源实际存储位置", err)
	}
	return s.storageSettingWithRuntimePolicy(setting), nil
}

func (s *Service) resolveResourceAccessWithStorage(resource *model.Resource, options ResourceAccessOptions, storageFor func(*model.Resource) (ossSettingValue, error)) (*ResourceAccess, error) {
	if resource == nil {
		return nil, NotFound("资源不存在")
	}
	resolved := *resource
	if err := s.repo.ResolveResourceObject(&resolved); err != nil {
		return nil, err
	}
	resource = &resolved
	if teamID, team := model.TeamIDFromContentKey(resource.UserID); team {
		if options.Purpose == assets.PurposeProvider {
			return nil, Forbidden("空间媒体不能生成公开访问地址")
		}
		if resource.Status != model.ResourceStatusReady {
			return nil, assets.AccessError(409, "resource_not_ready", "资源尚未上传完成")
		}
		now := time.Now().UTC()
		access := &ResourceAccess{ResourceID: resource.ID, RequestedVariant: options.Variant, ActualVariant: assets.VariantOriginal, Delivery: assets.DeliveryProxy, IssuedAt: now, RefreshAt: now.Add(time.Hour), Revision: resource.ETag, URL: "/api/teams/" + url.PathEscape(teamID) + "/workspace/resources/" + url.PathEscape(resource.ID) + "/file"}
		if options.Variant == assets.VariantThumbnail {
			access.ActualVariant, access.FallbackReason = assets.ThumbnailVariant(resource)
			access.Revision += ":" + resource.ThumbnailStatus
			if access.ActualVariant == assets.VariantThumbnail {
				access.URL += "?variant=thumbnail"
			}
			s.describePendingResourceThumbnail(resource, access)
		}
		return access, nil
	}
	var setting ossSettingValue
	if resource.Provider != "local" {
		var err error
		setting, err = storageFor(resource)
		if err != nil {
			return nil, err
		}
		// 运行时策略已在 resourceAccessStorageSetting 中注入（上游 v1.9.0）；这里只做生产的 CDN 灰度。
		setting = applyCDNCanary(setting, resource.UserID)
	} else {
		// 本地资源无需存储配置，只注入运行时策略，让平台签名地址同样遵循后台配置的有效期。
		setting.Runtime = s.storageSettingWithRuntimePolicy(ossSettingValue{}).Runtime
	}
	if (options.Variant == assets.VariantThumbnail || options.Variant == assets.VariantThumbnailSmall) && thumbnailPending(resource) {
		// 让首次展示等待服务器本地副本就绪，避免浏览器先从 OSS/CDN 拉取原图。
		s.ensureResourceThumbnail(resource)
	}
	access, err := assets.ResolveAccess(resource, setting, options, time.Now().UTC(), func(variant assets.ResourceVariant, expires time.Time) (string, error) {
		if options.Purpose == assets.PurposePSDLayer || options.Purpose == assets.PurposeEcommerceExport {
			u := &url.URL{Path: "/api/resources/" + url.PathEscape(resource.ID) + "/file"}
			q := u.Query()
			q.Set("purpose", string(options.Purpose))
			u.RawQuery = q.Encode()
			return u.String(), nil
		}
		if setting.Provider == aliyunOSSProvider && setting.Delivery.PrivateMediaProxy && options.Purpose != assets.PurposeProvider {
			u := &url.URL{Path: "/api/resources/" + url.PathEscape(resource.ID) + "/file"}
			q := u.Query()
			q.Set("variant", string(variant))
			if options.Purpose == assets.PurposeDownload {
				q.Set("purpose", string(assets.PurposeDownload))
			}
			u.RawQuery = q.Encode()
			return u.String(), nil
		}
		return s.signedResourceAccessURL(resource, variant, expires, options.Purpose == assets.PurposeProvider)
	})
	if err == nil {
		s.describePendingResourceThumbnail(resource, access)
	}
	return access, err
}

// applyCDNCanary limits a single CDN domain to selected resource owners during
// rollout. Other owners keep their existing signed OSS origin delivery. The
// scope is explicit so personal CDN settings on other domains are unaffected.
func applyCDNCanary(setting ossSettingValue, ownerID string) ossSettingValue {
	canaryBase := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_CDN_CANARY_BASE_URL")), "/")
	if canaryBase == "" || setting.CDNBaseURL != canaryBase || !storage.SignedCDNMode(setting) {
		return setting
	}
	for _, allowed := range strings.Split(os.Getenv("CANVAS_CDN_CANARY_USER_IDS"), ",") {
		if ownerID != "" && strings.TrimSpace(allowed) == ownerID {
			return setting
		}
	}
	setting.CDNBaseURL = ""
	setting.Delivery.CDNAuthMode = ""
	setting.Delivery.RequireCDN = false
	return setting
}

func (s *Service) PrepareResourceDelivery(userID, id string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	resource, err := s.resourceForUserOrOfficial(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("资源不存在或不可访问")
	}
	if err != nil {
		return nil, err
	}
	return s.prepareResourceDelivery(userID, resource, options, rangeHeader)
}

func (s *Service) prepareResourceDelivery(userID string, resource *model.Resource, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	if resource == nil {
		return nil, Forbidden("资源不可访问")
	}
	if resource.UserID != userID {
		_, err := s.resourceForUserOrOfficial(userID, resource.ID)
		if err != nil {
			return nil, Forbidden("资源不可访问")
		}
	}
	access, err := s.resolveResourceAccess(resource, options)
	if err != nil {
		return nil, err
	}
	delivery := &ResourceDelivery{Resource: resource, Access: access}
	if options.DescribeOnly || access.Delivery == assets.DeliveryCDN || access.Delivery == assets.DeliveryOrigin {
		return delivery, nil
	}
	switch access.ActualVariant {
	case assets.VariantPlayback:
		delivery.Stream, err = s.OpenResourcePlaybackRange(userID, resource.ID)
	case assets.VariantThumbnail, assets.VariantThumbnailSmall:
		// 生产缩略图保存在服务器本地（dataDir/thumbnails），不读取对象存储中的上游缩略图对象。
		delivery.Stream, err = s.openResourceThumbnail(resource, access.ActualVariant == assets.VariantThumbnailSmall)
	default:
		delivery.Stream, err = s.openResourceRange(userID, resource, rangeHeader)
	}
	if err != nil {
		return nil, err
	}
	delivery.Resource = delivery.Stream.Resource
	return delivery, nil
}

// resourceForUserOrOfficial resolves a personal resource or the single shared
// resource behind a published official asset. Official references deliberately
// do not create per-user asset rows.
func (s *Service) resourceForUserOrOfficial(userID, resourceID string) (*model.Resource, error) {
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err == nil || !errors.Is(err, gorm.ErrRecordNotFound) {
		return resource, err
	}
	return s.officialResourceForUser(userID, resourceID)
}

func (s *Service) officialResourceForUser(userID, resourceID string) (*model.Resource, error) {
	published, checkErr := s.repo.PublishedOfficialResource(resourceID)
	if checkErr != nil {
		return nil, checkErr
	}
	if published {
		return s.repo.Resource(resourceID)
	}
	official, officialErr := s.repo.OfficialAssetByResourceID(resourceID)
	if officialErr != nil {
		return nil, officialErr
	}
	allowed := official.Status == model.OfficialAssetStatusPublished
	if !allowed {
		allowed, officialErr = s.repo.OfficialAssetImportedByUser(official.ID, userID)
	}
	if officialErr == nil && !allowed {
		allowed, officialErr = s.repo.RetainedOfficialResourceByUser(userID, resourceID)
	}
	if officialErr != nil || !allowed {
		return nil, gorm.ErrRecordNotFound
	}
	return s.repo.Resource(resourceID)
}

func (s *Service) signedResourceAccessURL(resource *model.Resource, variant assets.ResourceVariant, expires time.Time, public bool) (string, error) {
	expiry := strconv.FormatInt(expires.Unix(), 10)
	signature, err := s.signPublicResource(resource.ID+"\n"+string(variant), expiry)
	if err != nil {
		return "", err
	}
	u := &url.URL{Path: "/api/public/resources/" + url.PathEscape(resource.ID) + "/file"}
	q := u.Query()
	q.Set("expires", expiry)
	q.Set("signature", signature)
	q.Set("variant", string(variant))
	if variant == assets.VariantThumbnailSmall {
		q.Set("v", smallThumbnailVersion)
	}
	u.RawQuery = q.Encode()
	if !public {
		return u.String(), nil
	}
	base, err := s.publicResourceBaseURL()
	if err != nil {
		return "", err
	}
	return base.ResolveReference(u).String(), nil
}

func (s *Service) PreparePublicResourceDelivery(id, expires, signature string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	if err := s.verifyPublicResourceSignature(id+"\n"+string(options.Variant), expires, signature); err != nil {
		return nil, err
	}
	resource, err := s.repo.Resource(id)
	if err != nil {
		return nil, Forbidden("匿名下载链接无效")
	}
	if _, team := model.TeamIDFromContentKey(resource.UserID); team {
		return nil, Forbidden("空间媒体需要成员身份")
	}
	if options.Variant == assets.VariantThumbnail {
		variant, _ := assets.ThumbnailVariant(resource)
		if variant != assets.VariantThumbnail {
			return nil, NotFound("缩略图未就绪或已失效")
		}
	}
	seconds, _ := strconv.ParseInt(expires, 10, 64)
	options.ExpiresAt = time.Unix(seconds, 0)
	return s.prepareResourceDelivery(resource.UserID, resource, options, rangeHeader)
}
