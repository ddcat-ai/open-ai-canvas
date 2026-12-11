package app

import (
	"context"
	"io"
	"time"

	"yingce/backend/internal/storage"
)

type ossSettingValue = storage.Settings
type ossProviderCredentials = storage.Credentials
type ossObjectStream = storage.ObjectStream

func (s *Service) storageSettingWithRuntimePolicy(setting ossSettingValue) ossSettingValue {
	setting = normalizeOSSSetting(setting)
	policy, err := s.RuntimePolicy()
	if err != nil {
		return setting
	}
	setting.Runtime = storage.RuntimePolicy{
		TransferTimeout:       time.Duration(policy.Storage.TransferTimeoutSeconds) * time.Second,
		AccessURLTTL:          time.Duration(policy.Storage.AccessURLTTLSeconds) * time.Second,
		ProviderAccessURLTTL:  time.Duration(policy.Storage.ProviderAccessURLTTLSeconds) * time.Second,
		MaxBufferedUploadSize: policy.Storage.NonSeekableBufferMB * 1024 * 1024,
		ErrorBodyLimit:        policy.Storage.ErrorBodyKB * 1024,
	}
	return normalizeOSSSetting(setting)
}

// storageAspectFor 是对象存储切面的宿主装配点：宿主决定本次部署是否装配对象存储。
//
// 选择逻辑照 billing.Select：有存储场景（切面已装配）走真实实现，无场景走 Noop。
// 关掉存储切面时对象操作明确报错，由宿主既有的本地兜底接管，主流程不静默改变存储位置。
func storageAspectFor() storage.Aspect {
	return storage.Select(storage.Objects{}, storage.Scenario{Enabled: aspectEnabled("storage")})
}

// 以下对象存储 seam 改为经切面派发：变量类型与调用面不变（既有测试仍可整体替换），
// 真实实现逐字委托 storage 包既有入口，行为与接入切面前一致。
var (
	putOSSObject = func(setting ossSettingValue, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
		return storageAspectFor().Put(context.Background(), setting, objectKey, mimeType, size, body)
	}
	putOSSObjectContext = func(ctx context.Context, setting ossSettingValue, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
		return storageAspectFor().Put(ctx, setting, objectKey, mimeType, size, body)
	}
	getOSSObjectRange = func(setting ossSettingValue, objectKey string, rangeHeader string) (*ossObjectStream, error) {
		return storageAspectFor().GetRange(context.Background(), setting, objectKey, rangeHeader)
	}
	getOriginOSSObjectRange = func(setting ossSettingValue, objectKey string, rangeHeader string) (*ossObjectStream, error) {
		return storageAspectFor().GetOriginRange(context.Background(), setting, objectKey, rangeHeader)
	}
	signedOSSObjectURL = func(setting ossSettingValue, objectKey string, expiresAt time.Time) (string, error) {
		return storageAspectFor().SignedURL(setting, objectKey, expiresAt)
	}
	signedOriginObjectURL = func(setting ossSettingValue, objectKey string, expiresAt time.Time) (string, error) {
		return storageAspectFor().SignedOriginURL(setting, objectKey, expiresAt)
	}
	deleteAliyunOSSObject = func(setting ossSettingValue, objectKey string) error {
		return storageAspectFor().Delete(setting, aliyunOSSProvider, objectKey)
	}
	deleteTencentCOSObject = func(setting ossSettingValue, objectKey string) error {
		return storageAspectFor().Delete(setting, tencentCOSProvider, objectKey)
	}
	deleteQiniuObject = func(setting ossSettingValue, objectKey string) error {
		return storageAspectFor().Delete(setting, qiniuKodoProvider, objectKey)
	}
	deleteS3Object = func(setting ossSettingValue, objectKey string) error {
		return storageAspectFor().Delete(setting, s3Provider, objectKey)
	}
)

var (
	classifyStorageError        = storage.ClassifyError
	getAliyunOSSObjectRange     = storage.GetAliyunOSSObjectRange
	signedAliyunOSSObjectURL    = storage.SignedAliyunOSSObjectURL
	putCOSObject                = storage.PutCOSObject
	putQiniuObject              = storage.PutQiniuObject
	getCOSObjectRange           = storage.GetCOSObjectRange
	getQiniuObjectRange         = storage.GetQiniuObjectRange
	signedCOSObjectURL          = storage.SignedCOSObjectURL
	signedQiniuObjectURL        = storage.SignedQiniuObjectURL
	signedQiniuS3ObjectURL      = storage.SignedQiniuS3ObjectURL
	qiniuS3Region               = storage.QiniuS3Region
	qiniuRegion                 = storage.QiniuRegion
	newCOSClient                = storage.NewCOSClient
	cosBucketBaseURL            = storage.CosBucketBaseURL
	ossCDNBaseURL               = storage.OssCDNBaseURL
	ossCDNObjectURL             = storage.OssCDNObjectURL
	newOSSRequest               = storage.NewOSSRequest
	ossBucketBaseURL            = storage.OssBucketBaseURL
	escapeObjectKey             = storage.EscapeObjectKey
	validateStorageEndpoint     = storage.ValidateStorageEndpoint
	validateTOSLocation         = storage.ValidateVolcengineTOSLocation
	tosRegionFromEndpoint       = storage.VolcengineTOSRegionFromEndpoint
	standardAWSS3Endpoint       = storage.StandardAWSS3Endpoint
	publicHTTPSStorageEndpoint  = storage.PublicHTTPSStorageEndpoint
	newS3Client                 = storage.NewS3Client
	putS3Object                 = storage.PutS3Object
	getS3ObjectRange            = storage.GetS3ObjectRange
	signedS3ObjectURL           = storage.SignedS3ObjectURL
	cloneOSSProviderCredentials = storage.CloneCredentials
	normalizeOSSSetting         = storage.NormalizeSettings
)
