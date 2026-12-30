package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type AccessPurpose string
type ResourceVariant string
type DeliveryMode string

const (
	PurposeDisplay         AccessPurpose   = "display"
	PurposeCopy            AccessPurpose   = "copy"
	PurposeDownload        AccessPurpose   = "download"
	PurposeProcess         AccessPurpose   = "browser-process"
	PurposeEcommerceExport AccessPurpose   = "ecommerce-export"
	PurposeProvider        AccessPurpose   = "provider-input"
	VariantOriginal        ResourceVariant = "original"
	VariantPlayback        ResourceVariant = "playback"
	// VariantThumbnail 是画布展示档位；缩略图未生成前回落原件，保证请求不会因变体失败而退回平台重定向。
	VariantThumbnail ResourceVariant = "thumbnail"
	DeliveryCDN      DeliveryMode    = "cdn"
	DeliveryOrigin   DeliveryMode    = "origin"
	DeliveryLocal    DeliveryMode    = "platform-local"
	DeliveryProxy    DeliveryMode    = "platform-proxy"
)

// AccessOptions contains use intent, never a client-controlled authorization or transport override.
type AccessOptions struct {
	Purpose      AccessPurpose   `json:"purpose"`
	Variant      ResourceVariant `json:"variant"`
	DownloadName string          `json:"downloadName,omitempty"`
	ExpiresAt    time.Time       `json:"-"`
	DescribeOnly bool            `json:"-"`
}

type AccessRequest struct {
	ResourceID string `json:"resourceId"`
	AccessOptions
}

type ResourceAccess struct {
	ResourceID       string          `json:"resourceId"`
	RequestedVariant ResourceVariant `json:"requestedVariant"`
	ActualVariant    ResourceVariant `json:"actualVariant"`
	URL              string          `json:"url"`
	Delivery         DeliveryMode    `json:"delivery"`
	IssuedAt         time.Time       `json:"issuedAt"`
	ExpiresAt        *time.Time      `json:"expiresAt"`
	RefreshAt        time.Time       `json:"refreshAt"`
	Revision         string          `json:"revision"`
	FallbackReason   string          `json:"fallbackReason,omitempty"`
	// OriginalWidth/OriginalHeight 是原图持久化的可信宽高，与请求的展开档位无关。
	// 未知时省略（omitempty），不能由缩略图尺寸或默认值补齐。
	OriginalWidth  int `json:"originalWidth,omitempty"`
	OriginalHeight int `json:"originalHeight,omitempty"`
}

// OriginalImageDimensions 返回原图可信宽高：只接受图片资源且持久化宽高都有效。
// 缩略图尺寸存放在独立字段，调用方不能拿 ThumbnailWidth/ThumbnailHeight 回填。
func OriginalImageDimensions(resource *model.Resource) (int, int, bool) {
	if resource == nil || (resource.Kind != "image" && !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/")) {
		return 0, 0, false
	}
	if resource.Width <= 0 || resource.Height <= 0 {
		return 0, 0, false
	}
	return resource.Width, resource.Height, true
}

// AttachOriginalDimensions 把原图宽高写入访问描述；未知尺寸保持省略，不影响 URL/变体/缓存语义。
func AttachOriginalDimensions(access *ResourceAccess, resource *model.Resource) *ResourceAccess {
	if access == nil {
		return access
	}
	if width, height, ok := OriginalImageDimensions(resource); ok {
		access.OriginalWidth, access.OriginalHeight = width, height
	}
	return access
}

func AccessError(status int, reason, message string) *kernel.AppError {
	err := kernel.NewAppError(status, message)
	err.Reason = kernel.ErrorReason(reason)
	return err
}

func NormalizeAccessOptions(options AccessOptions, allowProvider bool) (AccessOptions, error) {
	if options.Purpose == "" {
		options.Purpose = PurposeDisplay
	}
	if options.Variant == "" {
		options.Variant = VariantOriginal
	}
	switch options.Purpose {
	case PurposeDisplay, PurposeCopy, PurposeDownload, PurposeProcess, PurposeEcommerceExport:
	case PurposeProvider:
		if !allowProvider {
			return options, kernel.Forbidden("不允许请求模型输入凭据")
		}
	default:
		return options, kernel.BadAuthRequest("资源访问用途无效")
	}
	if options.Variant != VariantOriginal && options.Variant != VariantPlayback && options.Variant != VariantThumbnail {
		return options, kernel.BadAuthRequest("资源变体无效")
	}
	if options.Purpose == PurposeCopy || options.Purpose == PurposeDownload || options.Purpose == PurposeProvider || options.Purpose == PurposeEcommerceExport {
		options.Variant = VariantOriginal
	}
	if options.Purpose != PurposeDownload {
		options.DownloadName = ""
	}
	return options, nil
}

// ThumbnailSourceBytes 是生成展示缩略图的源文件体积上限。
const ThumbnailSourceBytes = 32 << 20

func ThumbnailObjectKey(original string) string {
	if original == "" {
		return ""
	}
	return original + ".thumb-v1.jpg"
}

func ThumbnailEligible(kind, mimeType, objectKey string, size int64) bool {
	if kind != "image" || objectKey == "" || size > ThumbnailSourceBytes {
		return false
	}
	switch mimeType {
	case "image/jpeg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}

func ThumbnailVariant(resource *model.Resource) (ResourceVariant, string) {
	if resource.ThumbnailStatus == model.ThumbnailStatusFailed {
		return VariantOriginal, "thumbnail_failed"
	}
	if resource.ThumbnailStatus == model.ThumbnailStatusReady && resource.ObjectKey != "" {
		return VariantThumbnail, ""
	}
	return VariantOriginal, "thumbnail_not_needed"
}

// ResolveAccess is the sole delivery policy. The caller must authorize resource ownership/scene first.
// Local URL signing is injected by the composition root; storage adapters never know application keys.
func ResolveAccess(resource *model.Resource, setting storage.Settings, options AccessOptions, now time.Time,
	platformURL func(ResourceVariant, time.Time) (string, error)) (*ResourceAccess, error) {
	options, err := NormalizeAccessOptions(options, true)
	if err != nil {
		return nil, err
	}
	if resource == nil {
		return nil, kernel.NotFound("资源不存在")
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, AccessError(http.StatusConflict, "resource_not_ready", "资源尚未上传完成")
	}
	if options.Purpose == PurposeEcommerceExport && (resource.Kind != "image" || resource.Size > 32*1024*1024 || resource.Size <= 0 || (resource.MimeType != "image/png" && resource.MimeType != "image/jpeg" && resource.MimeType != "image/webp")) {
		return nil, AccessError(http.StatusBadRequest, "ecommerce_export_invalid", "电商导出仅支持32 MB以内的PNG、JPEG和WebP商品图片")
	}
	// 有效期来自后台「资源与请求策略」；未注入运行时策略时回落到存储层默认值（均为 4 小时）。
	runtime := storage.NormalizeSettings(storage.Settings{Runtime: setting.Runtime}).Runtime
	ttl := runtime.AccessURLTTL
	if options.Purpose == PurposeProvider {
		ttl = runtime.ProviderAccessURLTTL
	}
	// 浏览器读取的签名地址按固定时间窗对齐：窗口内同一对象的签名地址逐字节相同，
	// 刷新页面或多实例签发都能命中浏览器 HTTP 缓存，不会重复从对象存储拉取字节。
	signedAt := time.Time{}
	if browserCacheable(options.Purpose) {
		signedAt = alignedSigningTime(now, ttl)
	}
	expires := now.Add(ttl)
	if !signedAt.IsZero() {
		expires = signedAt.Add(ttl)
	}
	if !options.ExpiresAt.IsZero() && options.ExpiresAt.Before(expires) {
		expires = options.ExpiresAt
	}
	if !expires.After(now) {
		return nil, kernel.Forbidden("资源授权已过期")
	}
	access := &ResourceAccess{ResourceID: resource.ID, RequestedVariant: options.Variant, ActualVariant: VariantOriginal,
		IssuedAt: now, ExpiresAt: &expires, RefreshAt: now.Add(expires.Sub(now) * 4 / 5), Revision: resource.ETag + ":" + resource.PlaybackStatus + ":" + storage.DeliveryRevision(setting)}
	if options.Variant == VariantPlayback {
		if resource.PlaybackStatus == model.PlaybackStatusReady && resource.PlaybackObjectKey != "" {
			access.ActualVariant = VariantPlayback
		} else {
			access.FallbackReason = "playback_not_ready"
			if resource.PlaybackStatus == model.PlaybackStatusProcessing {
				soon := now.Add(15 * time.Second)
				if soon.Before(access.RefreshAt) {
					access.RefreshAt = soon
				}
			}
		}
	}
	objectKey := resource.ObjectKey
	if access.ActualVariant == VariantPlayback && resource.Provider != "local" {
		objectKey = resource.PlaybackObjectKey
	}
	if options.Variant == VariantThumbnail {
		access.ActualVariant, access.FallbackReason = ThumbnailVariant(resource)
		if access.ActualVariant == VariantThumbnail {
			objectKey = ThumbnailObjectKey(objectKey)
		}
		keyDigest := sha256.Sum256([]byte(objectKey))
		access.Revision += ":" + resource.ThumbnailStatus + ":" + string(access.ActualVariant) + ":" + hex.EncodeToString(keyDigest[:8])
	}
	if options.Purpose == PurposeEcommerceExport {
		access.Delivery = DeliveryProxy
		access.FallbackReason = "ecommerce_export_processing"
		access.ExpiresAt = nil
	} else if resource.Provider == "local" {
		access.Delivery = DeliveryLocal
	} else if !InlineMediaType(resource.MimeType) {
		// A redirect cannot enforce our attachment and sandbox response headers.
		access.Delivery = DeliveryProxy
		access.FallbackReason = "attachment_required"
	} else if options.Purpose == PurposeDownload && setting.Delivery.CDNAuthMode == "public" && storage.CDNEnabled(setting) {
		// Public COS/OSS CDN deployments can forward this response override to
		// their origin. Keeping it on the download-only URL lets images and
		// videos continue to use their normal inline CDN URL for display.
		access.URL, err = storage.PublicCDNObjectDownloadURL(setting, resource.ObjectKey, options.DownloadName)
		access.Delivery = DeliveryCDN
		access.ExpiresAt = nil
	} else if options.Purpose == PurposeDownload {
		// Cross-origin `a[download]` is only advisory. A real browser download must
		// therefore be enforced by the object store response itself. Downloads use
		// a signed origin URL carrying Content-Disposition=attachment; media bytes
		// never pass through the application server or a Blob relay.
		if !storage.PublicOrigin(setting) {
			return nil, AccessError(503, "resource_origin_private", "对象存储源站不可由浏览器直连，无法在不占用服务器带宽的前提下下载")
		}
		access.URL, err = storage.SignedOriginObjectDownloadURL(setting, resource.ObjectKey, expires, options.DownloadName)
		access.Delivery = DeliveryOrigin
	} else if storage.CDNEnabled(setting) {
		access.URL, err = storage.SignCDNURL(setting, objectKey, expires)
		access.Delivery = DeliveryCDN
		if setting.Delivery.CDNAuthMode == "public" {
			access.ExpiresAt = nil
		}
	} else if setting.Delivery.RequireCDN {
		return nil, AccessError(503, "resource_cdn_unconfigured", "CDN 访问鉴权未配置，请检查存储分发设置")
	} else if storage.PublicOrigin(setting) {
		if signedAt.IsZero() {
			access.URL, err = storage.SignedOriginObjectURL(setting, objectKey, expires)
		} else {
			access.URL, err = storage.SignedOriginObjectDisplayURL(setting, objectKey, signedAt, expires)
		}
		access.Delivery = DeliveryOrigin
		if setting.CDNBaseURL != "" && (options.Variant != VariantThumbnail || access.FallbackReason == "") {
			access.FallbackReason = "cdn_auth_unconfigured"
		}
	} else if options.Purpose == PurposeProvider && setting.Delivery.AllowPrivateProxy {
		// Only the server-side provider-input path may opt into a private-origin
		// proxy. Browser display/copy/process/download traffic for OSS resources
		// must never relay media bytes through the application server.
		access.Delivery = DeliveryProxy
		access.FallbackReason = "private_origin"
	} else {
		return nil, AccessError(503, "resource_origin_private", "对象存储源站不可由浏览器直连，请配置公网 OSS 源站或 CDN")
	}
	if err != nil {
		failure := AccessError(503, "resource_signing_failed", "资源访问地址签发失败，请检查存储分发设置")
		failure.Cause = err
		return nil, failure
	}
	if access.Delivery == DeliveryLocal || access.Delivery == DeliveryProxy {
		access.URL, err = platformURL(access.ActualVariant, expires)
		if err != nil {
			return nil, err
		}
	}
	return AttachOriginalDimensions(access, resource), nil
}

// browserCacheable 标记浏览器直接读取字节、值得复用 HTTP 缓存的用途。
// 下载地址携带一次性的 Content-Disposition，模型输入由上游服务读取，二者仍按当前时间签发。
func browserCacheable(purpose AccessPurpose) bool {
	return purpose == PurposeDisplay || purpose == PurposeProcess || purpose == PurposeCopy
}

// alignedSigningTime 把签名起始时间对齐到 ttl/4 的时间窗（按 Unix 纪元对齐，多实例结果一致）。
// 地址过期时间为「窗口起点 + ttl」，任何时刻签出的地址至少还剩 3/4 有效期，且总有效期不超过后台配置的 ttl。
func alignedSigningTime(now time.Time, ttl time.Duration) time.Time {
	window := ttl / 4
	if window < time.Second {
		return now.UTC()
	}
	unix := now.UTC().UnixNano()
	return time.Unix(0, unix-unix%int64(window)).UTC()
}
