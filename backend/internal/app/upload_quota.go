package app

import (
	"errors"
	"fmt"
	"log"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const uploadReservationTTL = time.Hour

// 上传额度在写文件或 OSS 前原子预留，避免并发请求同时通过日限额检查。
func (s *Service) reserveUserUploadQuota(userID string, size int64) (string, error) {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return "", err
	}
	storedLimit, err := s.storedFileLimit(userID, policy)
	if err != nil {
		return "", err
	}
	return s.reserveUserStoredFileQuota(userID, size, megabytes(policy.Resource.ResourceUploadMB), megabytes(policy.Resource.DailyUploadMB), storedLimit, fmt.Sprintf("单个上传文件必须小于 %dMB", policy.Resource.ResourceUploadMB), false)
}

// 分片和普通上传使用相同的单文件上限，并共享账号唯一的跨线资格。
func (s *Service) reserveChunkedUploadQuota(userID string, size int64) (string, error) {
	return s.reserveUserUploadQuota(userID, size)
}

func (s *Service) ReserveChunkUploadSession(userID, id string, size int64, expires time.Time, maxSessions int, uploadIdentities ...string) error {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return err
	}
	if size <= 0 || size >= megabytes(policy.Resource.ResourceUploadMB) {
		return BadAuthRequest(fmt.Sprintf("单个上传文件必须小于 %dMB", policy.Resource.ResourceUploadMB))
	}
	if !expires.After(time.Now()) || maxSessions <= 0 {
		return BadAuthRequest("上传会话参数无效")
	}
	uploadKey := normalizedResourceUploadKey(uploadIdentities)
	if uploadKey != nil {
		existing, err := s.resourceForUploadKey(userID, uploadKey)
		if err != nil {
			return err
		}
		if existing != nil {
			switch existing.Status {
			case model.ResourceStatusReady:
				return uploadReservationError(s.repo.ReserveUploadReplaySession(&model.UploadReservation{ID: id, UserID: userID, ExpiresAt: expires}, maxSessions))
			case model.ResourceStatusPending:
				return resourceUploadInProgress()
			}
		}
	}
	storedLimit, err := s.storedFileLimit(userID, policy)
	if err != nil {
		return err
	}
	err = s.repo.ReserveUploadSession(&model.UploadReservation{ID: id, UserID: userID, Size: size, ExpiresAt: expires}, megabytes(policy.Resource.DailyUploadMB), storedLimit, maxSessions)
	return uploadReservationError(err)
}

func (s *Service) ReleaseChunkUploadSession(userID, id string) error {
	return s.repo.ReleaseUploadSession(userID, id)
}

func uploadReservationError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, repository.ErrUploadSessionLimit) {
		return NewAppError(429, err.Error())
	}
	if errors.Is(err, repository.ErrUploadStorageLimit) {
		return StorageCapacityExceeded("账号文件容量不足，请清理素材或购买存储空间")
	}
	if errors.Is(err, repository.ErrDailyUploadLimitExceeded) {
		return QuotaExceeded(err.Error())
	}
	if errors.Is(err, repository.ErrUploadReservationExpired) {
		return BadAuthRequest(err.Error())
	}
	return err
}

func (s *Service) saveResourceWithinStorageLimit(resource *model.Resource, reservationID string) error {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return err
	}
	storedLimit, err := s.storedFileLimit(resource.UserID, policy)
	if err != nil {
		return err
	}
	return uploadReservationError(s.repo.SaveResourceWithinStorageLimit(resource, storedLimit, megabytes(policy.Resource.DailyUploadMB), reservationID))
}

func (s *Service) reserveGeneratedResourceQuota(userID string, size int64) (string, error) {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return "", err
	}
	storedLimit, err := s.storedFileLimit(userID, policy)
	if err != nil {
		return "", err
	}
	return s.reserveUserStoredFileQuota(userID, size, megabytes(policy.Resource.GeneratedFileMB)+1, megabytes(policy.Resource.DailyUploadMB), storedLimit, fmt.Sprintf("单个生成文件不能超过 %dMB", policy.Resource.GeneratedFileMB), true)
}

// 失败资源没有计入已用容量；重试重新申请完整的上传预留。原预留仍在时
// （例如分片会话续传）会复用它，不会重复取得跨线资格。
func (s *Service) reserveRetryUploadQuota(userID string, size int64) (string, error) {
	return s.reserveUserUploadQuota(userID, size)
}

func (s *Service) reserveUserStoredFileQuota(userID string, size int64, exclusiveSingleFileLimit int64, dailyLimit int64, storedLimit int64, singleFileMessage string, generated bool) (string, error) {
	if size <= 0 {
		return "", BadAuthRequest("上传文件不能为空")
	}
	if size >= exclusiveSingleFileLimit {
		return "", BadAuthRequest(singleFileMessage)
	}
	reservation := &model.UploadReservation{ID: newID(), UserID: userID, Size: size, ExpiresAt: time.Now().Add(uploadReservationTTL)}
	var err error
	if generated {
		err = s.repo.ReserveGeneratedUploadReservation(reservation, dailyLimit, storedLimit)
	} else {
		err = s.repo.ReserveUploadReservation(reservation, dailyLimit, storedLimit)
	}
	if err == nil {
		return reservation.ID, nil
	}
	if errors.Is(err, repository.ErrUploadStorageLimit) {
		return "", StorageCapacityExceeded(fmt.Sprintf("账号资源和会话附件已达到 %s 上限，请清理素材或购买存储空间", formatStorageLimit(storedLimit)))
	}
	if errors.Is(err, repository.ErrDailyUploadLimitExceeded) {
		return "", QuotaExceeded(fmt.Sprintf("每个账号 UTC 自然日上传总量必须小于 %s", formatStorageLimit(dailyLimit)))
	}
	return "", uploadReservationError(err)
}

func formatStorageLimit(value int64) string {
	if value%(1<<30) == 0 {
		return fmt.Sprintf("%dGB", value>>30)
	}
	return fmt.Sprintf("%dMB", value>>20)
}

// reservationID 是 reserve* 返回的数据库预留。成功保存时事务已经消费该行；
// 失败或放弃路径必须调用本函数释放日额度和并发容量。
func (s *Service) releaseUserUploadQuota(userID string, reservationID string, size int64) {
	if reservationID == "" {
		return
	}
	if err := s.repo.ReleaseUploadSession(userID, reservationID); err != nil {
		log.Printf("release upload quota failed: user=%s reservation=%s size=%d error=%v", userID, reservationID, size, err)
	}
}

func (s *Service) releaseRetryUploadQuota(userID string, reservationID string, size int64) {
	s.releaseUserUploadQuota(userID, reservationID, size)
}

// 成功保存资源的数据库事务已经删除对应预留；这里再次按 ID 消费是幂等
// 兜底，不会重复扣减日额度。旧的调用方没有预留 ID 时按大小移除一条。
func (s *Service) commitUserUploadQuota(userID string, size int64, reservationIDs ...string) {
	reservationID := ""
	if len(reservationIDs) > 0 {
		reservationID = reservationIDs[0]
	}
	if reservationID == "" && size <= 0 {
		return
	}
	if err := s.repo.ConsumeUploadReservation(userID, reservationID, size); err != nil {
		log.Printf("commit upload quota failed: user=%s reservation=%s size=%d error=%v", userID, reservationID, size, err)
	}
}
