package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"

	"gorm.io/gorm"
)

type BackupStorageRequest struct {
	Mode        string            `json:"mode"`
	Independent OSSSettingRequest `json:"independent"`
}

type BackupStorageConfig struct {
	Mode       string `json:"mode"`
	LocationID string `json:"locationId,omitempty"`
}

type BackupStorageView struct {
	Mode        string           `json:"mode"`
	Independent PublicOSSSetting `json:"independent"`
}

type BackupStorageTarget struct{ LocationID, Label, Prefix string }

func (s *Service) prepareDatabaseBackupStorage(ctx context.Context, actor *model.User, req BackupStorageRequest, previous BackupStorageConfig) (BackupStorageConfig, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return BackupStorageConfig{}, err
	}
	next := BackupStorageConfig{Mode: req.Mode, LocationID: previous.LocationID}
	if req.Mode == "local" {
		return next, nil
	}
	var value ossSettingValue
	var err error
	switch req.Mode {
	case "platform":
		_, value, err = s.readOSSSetting()
		if err == nil && !value.Enabled {
			err = BadAuthRequest("平台对象存储尚未启用，请配置独立存储或选择仅本地")
		}
	case "independent":
		previousValue := defaultOSSSetting()
		if previous.LocationID != "" {
			previousValue, err = s.databaseBackupLocation(ctx, previous.LocationID)
			if err != nil {
				return BackupStorageConfig{}, err
			}
		}
		req.Independent.Enabled = true
		req.Independent.CDNBaseURL, req.Independent.PublicBaseURL = "", ""
		req.Independent.CDNAuthMode, req.Independent.RequireCDN = "", false
		value, err = ossSettingFromRequest(req.Independent, previousValue)
	default:
		err = BadAuthRequest("请选择本地、平台对象存储或独立对象存储")
	}
	if err != nil {
		return BackupStorageConfig{}, err
	}
	value, err = normalizeBackupStorage(value)
	if err != nil {
		return BackupStorageConfig{}, err
	}
	if err := verifyDatabaseBackupStorage(ctx, value); err != nil {
		return BackupStorageConfig{}, err
	}
	if req.Mode == "independent" {
		location, err := s.freezeDatabaseBackupLocation(ctx, value)
		if err != nil {
			return BackupStorageConfig{}, err
		}
		next.LocationID = location.ID
	}
	return next, nil
}

func normalizeBackupStorage(value ossSettingValue) (ossSettingValue, error) {
	value = normalizeOSSSetting(value)
	if !value.Enabled || !supportedOSSProvider(value.Provider) || value.Bucket == "" || value.AccessKeyID == "" || value.AccessKeySecret == "" {
		return value, BadAuthRequest("备份对象存储配置不完整")
	}
	prefix := value.PathPrefix
	if len(prefix) > 256 || strings.ContainsAny(prefix, "\\\r\n\x00") || path.Clean(prefix) != prefix || prefix == "." || strings.HasPrefix(prefix, "../") || prefix == ".." {
		return value, BadAuthRequest("备份存储前缀无效")
	}
	// 备份始终直接访问源站，不能沿用素材 CDN 或公开分发设置。
	value.CDNBaseURL, value.PublicBaseURL = "", ""
	value.Delivery = storage.DeliverySettings{}
	value.ArchivedCredentials = nil
	value.StorageLocationID = ""
	return value, nil
}

func verifyDatabaseBackupStorage(ctx context.Context, value ossSettingValue) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	value.Runtime.TransferTimeout = 20 * time.Second
	key := path.Join(value.PathPrefix, ".yingce-database-backups", ".probe-"+newID())
	payload := []byte("yingce-encrypted-database-backup")
	if _, err := storage.PutOSSObjectContext(ctx, value, key, "application/octet-stream", int64(len(payload)), bytes.NewReader(payload)); err != nil {
		return storageConnectionTestError(value.Provider, "写入备份测试对象", err)
	}
	stream, readErr := storage.GetOriginObjectRangeContext(ctx, value, key, "bytes=0-"+strconv.Itoa(len(payload)-1))
	if readErr == nil {
		data, err := io.ReadAll(io.LimitReader(stream.Body, int64(len(payload))+1))
		_ = stream.Body.Close()
		if err != nil {
			readErr = err
		} else if !bytes.Equal(data, payload) {
			readErr = errors.New("备份测试对象内容不一致")
		}
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cleanupCancel()
	if err := storage.DeleteOSSObjectContext(cleanupCtx, value, key); err != nil {
		return storageConnectionTestError(value.Provider, "清理备份测试对象", err)
	}
	if readErr != nil {
		return storageConnectionTestError(value.Provider, "读取备份测试对象", readErr)
	}
	return nil
}

func (s *Service) freezeDatabaseBackupLocation(ctx context.Context, value ossSettingValue) (*model.StorageLocation, error) {
	var err error
	value, err = normalizeBackupStorage(value)
	if err != nil {
		return nil, err
	}
	// 包含凭据摘要；同厂商换账号也生成独立快照，旧备份不引用当前配置。
	digest := storageTestDigest(value)
	repo := s.repo.WithContext(ctx)
	location, err := repo.StorageLocationByDigest("backup", "", value.Provider, digest)
	if err == nil {
		return location, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	stored, err := s.encryptOSSSettingSecrets(value)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	location = &model.StorageLocation{ID: newID(), Scope: "backup", Provider: value.Provider, LocationDigest: digest, ValueJSON: string(encoded), TestedDigest: digest, TestedAt: &now}
	if err := repo.CreateStorageLocation(location); err != nil {
		if existing, lookupErr := repo.StorageLocationByDigest("backup", "", value.Provider, digest); lookupErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return location, nil
}

func (s *Service) databaseBackupLocation(ctx context.Context, id string) (ossSettingValue, error) {
	location, err := s.repo.WithContext(ctx).StorageLocation(id)
	if err != nil {
		return ossSettingValue{}, err
	}
	if location.Scope != "backup" || location.OwnerID != "" {
		return ossSettingValue{}, BadAuthRequest("无效的备份存储位置")
	}
	var value ossSettingValue
	if json.Unmarshal([]byte(location.ValueJSON), &value) != nil {
		return value, errors.New("备份存储配置损坏")
	}
	if _, err := s.decryptOSSSettingSecrets(&value); err != nil {
		return value, err
	}
	return normalizeBackupStorage(value)
}

func (s *Service) databaseBackupStorageView(config BackupStorageConfig) (BackupStorageView, error) {
	value := normalizeOSSSetting(defaultOSSSetting())
	if config.LocationID != "" {
		var err error
		value, err = s.databaseBackupLocation(context.Background(), config.LocationID)
		if err != nil {
			return BackupStorageView{}, err
		}
	}
	return BackupStorageView{Mode: config.Mode, Independent: PublicOSSSetting{Provider: value.Provider, Region: value.Region, Endpoint: value.Endpoint, Bucket: value.Bucket, PathPrefix: value.PathPrefix, AccessKeyID: value.AccessKeyID, HasAccessKeySecret: value.AccessKeySecret != "", HasSessionToken: value.SessionToken != "", S3Preset: value.S3Preset, PathStyle: value.PathStyle}}, nil
}

func (s *Service) databaseBackupStorageSnapshot(ctx context.Context, config BackupStorageConfig, frozenID string) (BackupStorageTarget, error) {
	if config.Mode == "local" {
		return BackupStorageTarget{}, nil
	}
	var value ossSettingValue
	var err error
	id := config.LocationID
	if frozenID != "" {
		id = frozenID
		value, err = s.databaseBackupLocation(ctx, id)
	} else if config.Mode == "platform" {
		_, value, err = s.readOSSSetting()
		if err == nil {
			var location *model.StorageLocation
			location, err = s.freezeDatabaseBackupLocation(ctx, value)
			if err == nil {
				id = location.ID
			}
		}
	} else if config.Mode == "independent" && id != "" {
		value, err = s.databaseBackupLocation(ctx, id)
	} else {
		err = BadAuthRequest("备份对象存储尚未配置")
	}
	if err != nil {
		return BackupStorageTarget{}, err
	}
	return BackupStorageTarget{LocationID: id, Label: value.Provider + " / " + value.Bucket, Prefix: value.PathPrefix}, nil
}

var backupObjectName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}\.zip\.age$`)

func validDatabaseBackupObject(value ossSettingValue, key string) bool {
	return path.Dir(key) == path.Join(value.PathPrefix, ".yingce-database-backups") && backupObjectName.MatchString(path.Base(key)) && !strings.Contains(key, "\\")
}

func backupTransferSettings(ctx context.Context, value ossSettingValue) ossSettingValue {
	value.Runtime.TransferTimeout = time.Hour
	if deadline, ok := ctx.Deadline(); ok {
		value.Runtime.TransferTimeout = max(time.Until(deadline), time.Second)
	}
	return value
}

func (s *Service) uploadDatabaseBackup(ctx context.Context, locationID, objectKey, filePath string, maxRateMiB int) error {
	value, err := s.databaseBackupLocation(ctx, locationID)
	if err != nil {
		return err
	}
	if !validDatabaseBackupObject(value, objectKey) {
		return BadAuthRequest("备份对象路径无效")
	}
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 4<<30 {
		return BadAuthRequest("备份文件无效或超过单文件 4 GiB 上限")
	}
	value = backupTransferSettings(ctx, value)
	reader := &backupRateReader{source: file, ctx: ctx, bytesPerSecond: int64(max(1, maxRateMiB)) << 20}
	if _, err := storage.PutOSSObjectContext(ctx, value, objectKey, "application/octet-stream", info.Size(), reader); err != nil {
		return err
	}
	// 回源核对对象总长度，不把整个备份重新下载或缓冲进内存。
	stream, err := storage.GetOriginObjectRangeContext(ctx, value, objectKey, "bytes=0-0")
	if err != nil {
		return err
	}
	defer stream.Body.Close()
	size := stream.ContentLength
	if stream.StatusCode == http.StatusPartialContent {
		parts := strings.Split(stream.ContentRange, "/")
		if len(parts) != 2 {
			return errors.New("备份上传后未返回对象长度")
		}
		size, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return errors.New("备份上传后返回的对象长度无效")
		}
	}
	if size != info.Size() {
		return errors.New("备份上传后对象大小不一致")
	}
	return nil
}

// 保留 ReadSeeker，避免 S3 SDK 把完整备份缓冲到内存。
type backupRateReader struct {
	source         io.ReadSeeker
	ctx            context.Context
	bytesPerSecond int64
	next           time.Time
}

func (r *backupRateReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > 64<<10 {
		p = p[:64<<10]
	}
	if wait := time.Until(r.next); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-r.ctx.Done():
			timer.Stop()
			return 0, r.ctx.Err()
		case <-timer.C:
		}
	}
	n, err := r.source.Read(p)
	r.next = time.Now().Add(time.Duration(n) * time.Second / time.Duration(r.bytesPerSecond))
	return n, err
}

func (r *backupRateReader) Seek(offset int64, whence int) (int64, error) {
	return r.source.Seek(offset, whence)
}

func (s *Service) downloadDatabaseBackupObject(ctx context.Context, locationID, objectKey string) (io.ReadCloser, int64, error) {
	value, err := s.databaseBackupLocation(ctx, locationID)
	if err != nil {
		return nil, 0, err
	}
	if !validDatabaseBackupObject(value, objectKey) {
		return nil, 0, BadAuthRequest("备份对象路径无效")
	}
	stream, err := storage.GetOriginObjectRangeContext(ctx, backupTransferSettings(ctx, value), objectKey, "")
	if err != nil {
		return nil, 0, err
	}
	return stream.Body, stream.ContentLength, nil
}

func (s *Service) deleteDatabaseBackupObject(ctx context.Context, locationID, objectKey string) error {
	value, err := s.databaseBackupLocation(ctx, locationID)
	if err != nil {
		return err
	}
	if !validDatabaseBackupObject(value, objectKey) {
		return fmt.Errorf("拒绝删除备份目录以外的对象")
	}
	value.Runtime.TransferTimeout = 30 * time.Second
	return storage.DeleteOSSObjectContext(ctx, value, objectKey)
}
