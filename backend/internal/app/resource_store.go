// 资源写入：上传、URL 导入、生成结果落盘与失败重试。
//
// 写入先落对象存储再登记 Resource 行；对象存储失败时明确报错，不静默降级到本地盘。

package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func (s *Service) UploadResource(userID string, header *multipart.FileHeader, kind string, width int, height int, durationMs int64, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResource(userID, header, kind, width, height, durationMs, false, uploadIdentity...)
}

// uploadLocalResource keeps small system-owned assets on the server even when
// the uploader or platform has enabled object storage. The resource still uses
// the normal database record and persistent data directory lifecycle.
func (s *Service) uploadLocalResource(userID string, header *multipart.FileHeader, kind string, width int, height int, durationMs int64, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResource(userID, header, kind, width, height, durationMs, true, uploadIdentity...)
}

func (s *Service) uploadResource(userID string, header *multipart.FileHeader, kind string, width int, height int, durationMs int64, forceLocal bool, uploadIdentity ...string) (*model.Resource, error) {
	if header == nil {
		return nil, BadAuthRequest("请选择要上传的文件")
	}
	uploadKey := normalizedResourceUploadKey(uploadIdentity)
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.Status == model.ResourceStatusPending {
		return nil, resourceUploadInProgress()
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()

	mimeType, err := detectUploadedMimeType(file)
	if err != nil {
		return nil, err
	}
	if !(forceLocal && (kind == "live2d" || kind == "agent-avatar-bundle")) {
		kind = uploadedResourceKind(mimeType)
	}
	if existing != nil {
		return s.retryStoredResource(userID, existing, kind, mimeType, header.Size, file)
	}
	reservationID, err := s.reserveUserUploadQuota(userID, header.Size)
	if err != nil {
		return nil, err
	}
	resource, stored, err := s.storeResource(userID, kind, header.Filename, mimeType, header.Size, width, height, durationMs, file, uploadKey, forceLocal, reservationID)
	if err != nil {
		s.releaseUserUploadQuota(userID, reservationID, header.Size)
	} else if stored {
		s.commitUserUploadQuota(userID, header.Size, reservationID)
	} else {
		s.releaseUserUploadQuota(userID, reservationID, header.Size)
	}
	return resource, err
}

// UploadResourceFile 接收已完整落盘的本地文件（分片上传合并后调用）。
// 它与 UploadResource 共享资源幂等、媒体探测、配额和持久化语义。
func (s *Service) UploadResourceFile(userID string, fileName string, size int64, kind string, width int, height int, durationMs int64, file io.ReadSeeker, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResourceFile(userID, "", fileName, size, kind, width, height, durationMs, file, uploadIdentity...)
}

// UploadGeneratedResourceFile 保存由任务或工具产出的新文件。这类文件不属于
// 用户主动发起的上传，不能取得跨线资格，容量不足时必须在写对象前拒绝。
func (s *Service) UploadGeneratedResourceFile(userID string, fileName string, size int64, kind string, width int, height int, durationMs int64, file io.ReadSeeker, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResourceFileMode(userID, "", fileName, size, kind, width, height, durationMs, file, true, uploadIdentity...)
}

func (s *Service) UploadReservedResourceFile(userID, reservationID, fileName string, size int64, kind string, width, height int, durationMs int64, file io.ReadSeeker, uploadIdentity ...string) (*model.Resource, error) {
	if reservationID == "" {
		return nil, BadAuthRequest("上传会话不存在")
	}
	defer func() {
		if err := s.ReleaseChunkUploadSession(userID, reservationID); err != nil {
			log.Printf("release upload session failed: %v", err)
		}
	}()
	return s.uploadResourceFile(userID, reservationID, fileName, size, kind, width, height, durationMs, file, uploadIdentity...)
}

func (s *Service) uploadResourceFile(userID, reservationID, fileName string, size int64, kind string, width int, height int, durationMs int64, file io.ReadSeeker, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResourceFileMode(userID, reservationID, fileName, size, kind, width, height, durationMs, file, false, uploadIdentity...)
}

func (s *Service) uploadResourceFileMode(userID, reservationID, fileName string, size int64, kind string, width int, height int, durationMs int64, file io.ReadSeeker, generated bool, uploadIdentity ...string) (*model.Resource, error) {
	if file == nil || size <= 0 {
		return nil, BadAuthRequest("请选择要上传的文件")
	}
	uploadKey := normalizedResourceUploadKey(uploadIdentity)
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.Status == model.ResourceStatusPending {
		return nil, resourceUploadInProgress()
	}
	mimeType, err := detectUploadedMimeType(file)
	if err != nil {
		return nil, err
	}
	kind = uploadedResourceKind(mimeType)
	if existing != nil {
		// 分片完成失败后整传重试沿用同一预留；先释放再申请会让另一条上传
		// 在窗口内抢走跨线资格，导致已获准的文件无法提交。
		return s.retryStoredResourceMode(userID, existing, kind, mimeType, size, file, generated, reservationID)
	}
	if reservationID != "" {
		resource, _, err := s.storeResource(userID, kind, fileName, mimeType, size, width, height, durationMs, file, uploadKey, false, reservationID)
		return resource, err
	}
	var reserve func(string, int64) (string, error)
	if generated {
		reserve = s.reserveGeneratedResourceQuota
	} else {
		reserve = s.reserveChunkedUploadQuota
	}
	reservationID, err = reserve(userID, size)
	if err != nil {
		return nil, err
	}
	resource, stored, err := s.storeResource(userID, kind, fileName, mimeType, size, width, height, durationMs, file, uploadKey, false, reservationID)
	if err != nil {
		s.releaseUserUploadQuota(userID, reservationID, size)
	} else if stored {
		s.commitUserUploadQuota(userID, size, reservationID)
	} else {
		s.releaseUserUploadQuota(userID, reservationID, size)
	}
	return resource, err
}

func detectUploadedMimeType(file io.ReadSeeker) (string, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	detected, err := mimetype.DetectReader(file)
	_, seekErr := file.Seek(0, io.SeekStart)
	if err != nil || seekErr != nil {
		return "", errors.Join(err, seekErr)
	}
	return strings.TrimSpace(strings.Split(detected.String(), ";")[0]), nil
}

func uploadedResourceKind(mimeType string) string {
	if !assets.InlineMediaType(mimeType) {
		return "file"
	}
	return normalizeResourceKind("", mimeType)
}

// resourceImageProbeBytes 限制原图尺寸探测只读取文件头，避免为取宽高把大文件整体读入内存。
const resourceImageProbeBytes = 1 << 20

// probeImageDimensions 以原始图片字节为准解码宽高，并把已读头部与剩余内容重新拼接，
// 保证落盘仍是完整原图。无法解码时返回 0（未知），不回退调用方声明的预览尺寸。
func probeImageDimensions(body io.Reader) (int, int, io.Reader, error) {
	if body == nil {
		return 0, 0, nil, nil
	}
	head, err := io.ReadAll(io.LimitReader(body, resourceImageProbeBytes))
	if err != nil {
		return 0, 0, nil, fmt.Errorf("读取原图文件头失败：%w", err)
	}
	width, height := imageDimensions(head)
	return width, height, io.MultiReader(bytes.NewReader(head), body), nil
}

func (s *Service) ImportResourceURL(userID string, rawURL string, kind string, width int, height int, durationMs int64, uploadIdentity ...string) (*model.Resource, error) {
	uploadKey := normalizedResourceUploadKey(uploadIdentity)
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.Status == model.ResourceStatusPending {
		return nil, resourceUploadInProgress()
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	payload, err := downloadRemoteResource(rawURL, megabytes(policy.Resource.ResourceUploadMB))
	if err != nil {
		return nil, err
	}
	return s.storeFetchedResource(userID, existing, uploadKey, payload.fileName, payload.data, width, height, durationMs)
}

// storeFetchedResource 保存服务端已取得的字节（远程导入、姿势库选用），
// 与普通上传共用媒体探测、上传幂等键和每日上传额度。
func (s *Service) storeFetchedResource(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width int, height int, durationMs int64) (*model.Resource, error) {
	mimeType, err := detectUploadedMimeType(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	kind := uploadedResourceKind(mimeType)
	size := int64(len(data))
	if existing != nil {
		return s.retryStoredResource(userID, existing, kind, mimeType, size, bytes.NewReader(data))
	}
	reservationID, err := s.reserveUserUploadQuota(userID, size)
	if err != nil {
		return nil, err
	}
	resource, stored, err := s.storeResource(userID, kind, fileName, mimeType, size, width, height, durationMs, bytes.NewReader(data), uploadKey, false, reservationID)
	if err != nil {
		s.releaseUserUploadQuota(userID, reservationID, size)
	} else if stored {
		s.commitUserUploadQuota(userID, size, reservationID)
	} else {
		s.releaseUserUploadQuota(userID, reservationID, size)
	}
	return resource, err
}

func normalizedResourceUploadKey(values []string) *string {
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return nil
	}
	digest := sha256.Sum256([]byte(strings.TrimSpace(values[0])))
	value := hex.EncodeToString(digest[:])
	return &value
}

func (s *Service) resourceForUploadKey(userID string, uploadKey *string) (*model.Resource, error) {
	if uploadKey == nil {
		return nil, nil
	}
	resource, err := s.repo.ResourceByUploadKey(userID, *uploadKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return resource, err
}

func resourceUploadInProgress() *AppError {
	err := NewAppError(http.StatusConflict, "相同素材正在上传，请稍后重试")
	err.Retryable = true
	return err
}

func (s *Service) OpenResource(userID string, id string) (*model.Resource, io.ReadCloser, error) {
	stream, err := s.OpenResourceRange(userID, id, "")
	if err != nil {
		return nil, nil, err
	}
	return stream.Resource, stream.Body, nil
}

func (s *Service) OpenResourceRange(userID string, id string, rangeHeader string) (*ResourceStream, error) {
	resource, err := s.repo.ResourceForUser(userID, id)
	if err != nil {
		return nil, err
	}
	return s.openResourceRange(userID, resource, rangeHeader)
}

func (s *Service) openResourceRange(userID string, resource *model.Resource, rangeHeader string) (*ResourceStream, error) {
	if resource.Status != model.ResourceStatusReady {
		return nil, BadAuthRequest("资源尚未上传完成")
	}
	if resource.Provider == "local" {
		body, err := os.Open(s.resourceObjectPath(resource.ObjectKey))
		if err != nil {
			return nil, err
		}
		return &ResourceStream{Resource: resource, Body: body, StatusCode: http.StatusOK, ContentLength: resource.Size, AcceptRanges: "bytes"}, nil
	}
	setting, err := s.ossSettingForResource(userID, resource)
	if err != nil {
		return nil, err
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return nil, errors.New("对象存储访问密钥不可用")
	}
	setting.Provider = firstNonEmpty(resource.Provider, setting.Provider)
	setting.Endpoint = firstNonEmpty(resource.Endpoint, setting.Endpoint)
	setting.Bucket = firstNonEmpty(resource.Bucket, setting.Bucket)
	setting = s.storageSettingWithRuntimePolicy(setting)
	stream, err := getOriginOSSObjectRange(setting, resource.ObjectKey, normalizeSingleByteRange(rangeHeader))
	if err != nil {
		return nil, err
	}
	return &ResourceStream{Resource: resource, Body: stream.Body, ETag: stream.ETag, StatusCode: stream.StatusCode, ContentLength: stream.ContentLength, ContentRange: stream.ContentRange, AcceptRanges: stream.AcceptRanges}, nil
}

func (s *Service) storeResource(userID string, kind string, fileName string, mimeType string, size int64, width int, height int, durationMs int64, body io.Reader, uploadKey *string, forceLocal bool, reservationIDs ...string) (*model.Resource, bool, error) {
	return s.storeResourceWithWriter(userID, kind, fileName, mimeType, size, width, height, durationMs, body, uploadKey, forceLocal, s.storeResourceObject, reservationIDs...)
}

// Preserve the storage boundary so callers can distinguish upload failures from database failures.
type resourceObjectWriteError struct {
	provider string
	err      error
}

func (e *resourceObjectWriteError) Error() string { return e.err.Error() }
func (e *resourceObjectWriteError) Unwrap() error { return e.err }

func (s *Service) storeResourceWithWriter(userID string, kind string, fileName string, mimeType string, size int64, width int, height int, durationMs int64, body io.Reader, uploadKey *string, forceLocal bool, writeObject func(*model.Resource, string, io.Reader) (string, error), reservationIDs ...string) (*model.Resource, bool, error) {
	reservationID := ""
	if len(reservationIDs) > 0 {
		reservationID = reservationIDs[0]
	}
	// Live2D is reserved for the administrator's validated local import path.
	if !(forceLocal && (kind == "live2d" || kind == "agent-avatar-bundle")) {
		kind = normalizeResourceKind(kind, mimeType)
	}
	if existing, err := s.resourceForUploadKey(userID, uploadKey); err != nil {
		return nil, false, err
	} else if existing != nil {
		if existing.Status == model.ResourceStatusReady {
			if err := validateResourceUploadIdentity(existing, kind, mimeType, size); err != nil {
				return nil, false, err
			}
			return existing, false, nil
		}
		return nil, false, resourceUploadInProgress()
	}
	var err error
	// 上传方携带的宽高可能只是画布预览尺寸，图片一律以实际字节解码结果为准。
	if kind == "image" {
		width, height, body, err = probeImageDimensions(body)
		if err != nil {
			return nil, false, err
		}
	}
	now := time.Now()
	var setting ossSettingValue
	var storageSettingID string
	var useOSS bool
	if !forceLocal {
		setting, storageSettingID, useOSS, err = s.activeResourceOSSSetting(userID)
		if err != nil {
			return nil, false, err
		}
	}
	provider := "local"
	objectKey := localObjectKey(userID, kind, fileName, mimeType, now)
	resource := model.Resource{ID: newID(), UserID: userID, Kind: kind, Status: model.ResourceStatusPending, Provider: provider, ObjectKey: objectKey, MimeType: mimeType, Size: size, Width: width, Height: height, DurationMs: durationMs, UploadKey: uploadKey, CreatedAt: now, UpdatedAt: now}
	if useOSS {
		provider = setting.Provider
		objectKey = ossObjectKey(setting, userID, kind, fileName, mimeType, now)
		resource.Provider = provider
		resource.Endpoint = setting.Endpoint
		resource.Bucket = setting.Bucket
		resource.StorageSettingID = storageSettingID
		resource.ObjectKey = objectKey
	}
	if err := s.repo.CreateResource(&resource); err != nil {
		if existing, lookupErr := s.resourceForUploadKey(userID, uploadKey); lookupErr == nil && existing != nil {
			if existing.Status == model.ResourceStatusReady {
				if err := validateResourceUploadIdentity(existing, kind, mimeType, size); err != nil {
					return nil, false, err
				}
				return existing, false, nil
			}
			return nil, false, resourceUploadInProgress()
		}
		return nil, false, err
	}
	var etag string
	etag, err = writeObject(&resource, fileName, body)
	resource.UpdatedAt = time.Now()
	if err != nil {
		err = &resourceObjectWriteError{provider: resource.Provider, err: err}
		resource.Status = model.ResourceStatusFailed
		resource.Error = err.Error()
		if saveErr := s.repo.SaveResource(&resource); saveErr != nil {
			return nil, true, errors.Join(err, fmt.Errorf("记录资源失败状态失败：%w", saveErr))
		}
		return nil, true, err
	}
	resource.Status = model.ResourceStatusReady
	resource.ETag = etag
	if err := s.saveResourceWithinStorageLimit(&resource, reservationID); err != nil {
		cleanupErr := s.deleteStoredResourceObject(userID, &resource)
		if cleanupErr == nil {
			if deleteErr := s.repo.DeleteResource(userID, resource.ID); deleteErr != nil {
				return nil, true, errors.Join(err, fmt.Errorf("清理资源记录失败：%w", deleteErr))
			}
			return nil, true, fmt.Errorf("保存资源就绪状态失败：%w", err)
		}

		resource.Status = model.ResourceStatusFailed
		resource.Error = fmt.Sprintf("保存资源就绪状态失败，物理对象清理失败：%v", cleanupErr)
		statusErr := s.repo.SaveResource(&resource)
		if statusErr != nil {
			return nil, true, errors.Join(err, cleanupErr, fmt.Errorf("记录资源失败状态失败：%w", statusErr))
		}
		return nil, true, errors.Join(err, fmt.Errorf("清理已上传资源对象失败：%w", cleanupErr))
	}
	s.recordActivity(userID, "resource", 1)
	if transcodeErr := s.maybeStartPlaybackTranscode(&resource); transcodeErr != nil {
		log.Printf("start playback transcode failed: resource=%s error=%v", resource.ID, transcodeErr)
	}
	return &resource, true, nil
}

func writeLocalResourceObject(filePath string, body io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o750); err != nil {
		return err
	}
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, body)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// storeResourceObject writes to the configured origin. When object storage is
// enabled, a failed origin write must fail the resource instead of silently
// changing its storage location to local disk.
func (s *Service) storeResourceObject(resource *model.Resource, fileName string, body io.Reader) (string, error) {
	if resource == nil {
		return "", errors.New("资源不存在")
	}
	if resource.Provider == "local" {
		return "", writeLocalResourceObject(filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)), body)
	}
	setting, settingErr := s.ossSettingForResource(resource.UserID, resource)
	if settingErr != nil {
		return "", settingErr
	}
	etag, err := putOSSObject(s.storageSettingWithRuntimePolicy(setting), resource.ObjectKey, resource.MimeType, resource.Size, body)
	if err != nil {
		return "", err
	}
	return etag, nil
}

func (s *Service) retryStoredResource(userID string, resource *model.Resource, kind string, mimeType string, size int64, body io.Reader) (*model.Resource, error) {
	return s.retryStoredResourceMode(userID, resource, kind, mimeType, size, body, false)
}

func (s *Service) retryStoredResourceMode(userID string, resource *model.Resource, kind string, mimeType string, size int64, body io.Reader, generated bool, reservationIDs ...string) (*model.Resource, error) {
	if resource == nil {
		return nil, errors.New("资源不存在")
	}
	if resource.Status != model.ResourceStatusFailed && resource.Status != model.ResourceStatusReady {
		return nil, resourceUploadInProgress()
	}
	kind = normalizeResourceKind(kind, mimeType)
	if err := validateResourceUploadIdentity(resource, kind, mimeType, size); err != nil {
		return nil, err
	}
	if resource.Status == model.ResourceStatusReady {
		return resource, nil
	}
	claimed, err := s.repo.ClaimFailedResourceUpload(userID, resource.ID)
	if err != nil {
		return nil, err
	}
	if !claimed {
		latest, latestErr := s.repo.ResourceForUser(userID, resource.ID)
		if latestErr == nil && latest.Status == model.ResourceStatusReady {
			if err := validateResourceUploadIdentity(latest, kind, mimeType, size); err != nil {
				return nil, err
			}
			return latest, nil
		}
		return nil, resourceUploadInProgress()
	}
	resource.Status = model.ResourceStatusPending
	resource.Error = ""
	resource.UpdatedAt = time.Now()
	reservationID := ""
	if len(reservationIDs) > 0 {
		reservationID = reservationIDs[0]
	}
	if reservationID == "" {
		if generated {
			reservationID, err = s.reserveGeneratedResourceQuota(userID, size)
		} else {
			reservationID, err = s.reserveRetryUploadQuota(userID, size)
		}
	}
	if err != nil {
		resource.Status = model.ResourceStatusFailed
		resource.Error = err.Error()
		resource.UpdatedAt = time.Now()
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, errors.Join(err, fmt.Errorf("恢复资源重试失败状态失败：%w", saveErr))
		}
		return nil, err
	}
	var etag string
	if kind == "image" {
		resource.Width, resource.Height, body, err = probeImageDimensions(body)
	}
	if err == nil {
		etag, err = s.storeResourceObject(resource, "", body)
	}
	resource.UpdatedAt = time.Now()
	if err != nil {
		s.releaseRetryUploadQuota(userID, reservationID, size)
		resource.Status = model.ResourceStatusFailed
		resource.Error = err.Error()
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, errors.Join(err, fmt.Errorf("记录资源重试失败状态失败：%w", saveErr))
		}
		return nil, err
	}
	resource.Status = model.ResourceStatusReady
	resource.ETag = etag
	if err := s.saveResourceWithinStorageLimit(resource, reservationID); err != nil {
		s.releaseRetryUploadQuota(userID, reservationID, size)
		resource.Status = model.ResourceStatusFailed
		resource.Error = "保存资源重试就绪状态失败"
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, errors.Join(err, fmt.Errorf("记录资源重试失败状态失败：%w", saveErr))
		}
		return nil, fmt.Errorf("保存资源重试就绪状态失败：%w", err)
	}
	s.recordActivity(userID, "resource", 1)
	return resource, nil
}

func validateResourceUploadIdentity(resource *model.Resource, kind, mimeType string, size int64) error {
	if resource.Size != size || resource.Kind != kind || resource.MimeType != mimeType {
		return NewAppError(http.StatusConflict, "上传幂等标识已用于其他文件")
	}
	return nil
}
