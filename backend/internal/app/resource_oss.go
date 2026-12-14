// 资源对应的对象存储配置解析：系统存储、用户自有存储与历史位置。

package app

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) activeOSSSetting() (ossSettingValue, error) {
	_, setting, err := s.readOSSSetting()
	if err != nil {
		return ossSettingValue{}, err
	}
	return validateActiveOSSSetting(setting, "管理员尚未启用 OSS", "平台 OSS 配置不完整，请联系管理员")
}

func (s *Service) activeResourceOSSSetting(userID string) (ossSettingValue, string, bool, error) {
	userSetting, value, err := s.readUserOSSSetting(userID)
	if err != nil {
		return ossSettingValue{}, "", false, err
	}
	_, systemValue, err := s.readOSSSetting()
	if err != nil {
		return ossSettingValue{}, "", false, err
	}
	userAllowed := systemValue.AllowUserS3
	if userSetting != nil && value.Enabled && userAllowed {
		value, err = validateActiveOSSSetting(value, "用户 OSS 尚未启用", "你的 OSS 配置不完整")
		if err == nil {
			value, err = s.ensureResourceStorageLocation("user", userID, value)
		}
		return value, value.StorageLocationID, true, err
	}
	if !systemValue.Enabled {
		return ossSettingValue{}, "", false, nil
	}
	systemValue, err = validateActiveOSSSetting(systemValue, "管理员尚未启用 OSS", "平台 OSS 配置不完整，请联系管理员")
	if err == nil {
		systemValue, err = s.ensureResourceStorageLocation("platform", "", systemValue)
	}
	return systemValue, systemValue.StorageLocationID, true, err
}

// 所有云存储上传都登记不可变位置，不能只依赖 S3 连接测试生成的归属记录。
func (s *Service) ensureResourceStorageLocation(scope, ownerID string, value ossSettingValue) (ossSettingValue, error) {
	if value.StorageLocationID != "" {
		location, err := s.repo.StorageLocation(value.StorageLocationID)
		if err == nil && location.Scope == scope && location.OwnerID == ownerID && location.LocationDigest == storageLocationDigest(value) {
			return value, nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return value, err
		}
	}
	location, err := s.upsertStorageLocation(scope, ownerID, value)
	if err != nil {
		return value, err
	}
	value.StorageLocationID = location.ID
	return value, nil
}

func (s *Service) ossSettingForResource(userID string, resource *model.Resource) (ossSettingValue, error) {
	var setting ossSettingValue
	var err error
	if resource.StorageSettingID != "" {
		location, historical, locationErr := s.storageLocationValue(resource.StorageSettingID)
		setting, err = historical, locationErr
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_, setting, err = s.readUserOSSSettingByID(userID, resource.StorageSettingID)
		}
		if err == nil {
			var current ossSettingValue
			var currentErr error
			if location != nil && location.Scope == "platform" {
				_, current, currentErr = s.readOSSSetting()
			} else {
				_, current, currentErr = s.readUserOSSSetting(userID)
			}
			if currentErr != nil {
				return ossSettingValue{}, currentErr
			}
			// 密钥固定在资源绑定的历史版本；只有存储位置完全一致时，才允许沿用当前 CDN。
			if resourceStorageMatches(current, resource) && !setting.Delivery.PrivateMediaProxy {
				setting.CDNBaseURL = current.CDNBaseURL
				// CDN 的鉴权方式和回退策略属于分发配置，而不是资源创建时的
				// 凭据。存储位置未变时沿用当前策略，避免历史资源因管理员
				// 刚补齐 CDN 鉴权配置而继续回源。
				setting.Delivery = current.Delivery
			}
		}
	} else {
		// 早期资源没有 StorageSettingID，但资源本身仍记录了 provider/endpoint/bucket。
		// 先从用户 OSS 历史版本中按存储位置反查，不能把当前七牛配置猜给历史阿里云对象。
		setting, err = s.userOSSSettingForResource(userID, resource)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_, setting, err = s.readOSSSetting()
		}
	}
	if err != nil {
		return ossSettingValue{}, err
	}
	resourceProvider := strings.ToLower(strings.TrimSpace(resource.Provider))
	resourceMatchesSetting := resourceStorageMatches(setting, resource)
	setting, err = ossSettingForProvider(setting, firstNonEmpty(resource.Provider, setting.Provider))
	if err != nil {
		return ossSettingValue{}, err
	}
	setting.Endpoint = firstNonEmpty(resource.Endpoint, setting.Endpoint)
	setting.Bucket = firstNonEmpty(resource.Bucket, setting.Bucket)
	if setting.Provider == volcengineTOSProvider {
		// 资源不记录地域；平台换地域后旧资源仍按自身域名里的地域签名。
		if region, ok := tosRegionFromEndpoint(setting.Endpoint); ok {
			setting.Region = region
		}
	}
	// CDN 是具体存储位置的出口，不得在 provider/endpoint/bucket 不匹配时继续沿用，
	// 否则切换到七牛后会把历史阿里云 objectKey 拼成七牛域名。
	if !resourceMatchesSetting || (resourceProvider != "" && resourceProvider != setting.Provider) {
		setting.CDNBaseURL = ""
	}
	// A user may keep a personal OSS setting that points at the very same private
	// platform bucket. Preserve that setting for uploads and origin credentials,
	// while using the platform's authenticated CDN for objects under its prefix.
	// Never override a separately configured personal CDN or a proxy policy.
	if resourceMatchesSetting && (setting.Provider == aliyunOSSProvider || setting.Provider == volcengineProvider) &&
		setting.Delivery.CDNAuthMode == "" && setting.Delivery.CDNPrimaryKey == "" &&
		!setting.Delivery.PrivateMediaProxy {
		_, platform, platformErr := s.readOSSSetting()
		if platformErr != nil {
			return ossSettingValue{}, platformErr
		}
		setting = inheritMatchingPlatformCDN(setting, platform, resource)
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return ossSettingValue{}, errors.New("对象存储访问密钥不可用")
	}
	return setting, nil
}

func inheritMatchingPlatformCDN(setting, platform ossSettingValue, resource *model.Resource) ossSettingValue {
	platform = normalizeOSSSetting(platform)
	prefix := strings.Trim(platform.PathPrefix, "/")
	if resource == nil || !platform.Enabled || !resourceStorageMatches(platform, resource) ||
		setting.Delivery.CDNAuthMode != "" || setting.Delivery.CDNPrimaryKey != "" ||
		setting.Delivery.PrivateMediaProxy ||
		platform.Provider != setting.Provider || platform.CDNBaseURL == "" ||
		!storage.SignedCDNMode(platform) || platform.Delivery.CDNPrimaryKey == "" ||
		!platform.Delivery.RequireCDN || prefix == "" ||
		!strings.HasPrefix(resource.ObjectKey, prefix+"/") ||
		(setting.CDNBaseURL != "" && setting.CDNBaseURL != platform.CDNBaseURL) {
		return setting
	}
	setting.CDNBaseURL = platform.CDNBaseURL
	setting.Delivery = platform.Delivery
	return setting
}

func (s *Service) userOSSSettingForResource(userID string, resource *model.Resource) (ossSettingValue, error) {
	settings, err := s.repo.UserOSSSettingsForUser(userID)
	if err != nil {
		return ossSettingValue{}, err
	}
	for index := range settings {
		value, valueErr := s.userOSSSettingValue(&settings[index])
		if valueErr != nil {
			return ossSettingValue{}, valueErr
		}
		if resourceStorageMatches(value, resource) {
			return value, nil
		}
	}
	return ossSettingValue{}, gorm.ErrRecordNotFound
}

func resourceStorageMatches(setting ossSettingValue, resource *model.Resource) bool {
	if resource == nil {
		return false
	}
	setting = normalizeOSSSetting(setting)
	return setting.Provider == strings.ToLower(strings.TrimSpace(resource.Provider)) &&
		setting.Endpoint == strings.TrimRight(strings.TrimSpace(resource.Endpoint), "/") &&
		setting.Bucket == strings.TrimSpace(resource.Bucket)
}

func ossSettingForProvider(setting ossSettingValue, provider string) (ossSettingValue, error) {
	setting = normalizeOSSSetting(setting)
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" || provider == setting.Provider {
		return setting, nil
	}
	credentials, ok := setting.ArchivedCredentials[provider]
	if !ok || credentials.AccessKeyID == "" || credentials.AccessKeySecret == "" {
		return ossSettingValue{}, errors.New("历史对象存储访问密钥不可用")
	}
	setting.Provider = provider
	setting.AccessKeyID = credentials.AccessKeyID
	setting.AccessKeySecret = credentials.AccessKeySecret
	return setting, nil
}

func validateActiveOSSSetting(setting ossSettingValue, disabledMessage string, incompleteMessage string) (ossSettingValue, error) {
	setting = normalizeOSSSetting(setting)
	if !setting.Enabled {
		return ossSettingValue{}, BadAuthRequest(disabledMessage)
	}
	if setting.Provider != aliyunOSSProvider && setting.Provider != tencentCOSProvider && setting.Provider != qiniuKodoProvider && setting.Provider != s3Provider && setting.Provider != volcengineProvider {
		return ossSettingValue{}, BadAuthRequest("仅支持阿里云 OSS、腾讯云 COS、七牛云 Kodo、火山引擎 TOS 和通用 S3")
	}
	if setting.Bucket == "" || setting.Endpoint == "" || setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return ossSettingValue{}, BadAuthRequest(incompleteMessage)
	}
	return setting, nil
}
