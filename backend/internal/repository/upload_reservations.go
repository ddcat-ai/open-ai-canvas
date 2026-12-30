package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrUploadStorageLimit = errors.New("账号存储容量不足")
var ErrUploadSessionLimit = errors.New("同时进行中的上传过多，请稍后重试")
var ErrUploadReservationExpired = errors.New("上传会话不存在或已过期，请重新导入")

func lockUploadStorage(tx *gorm.DB, userID string) error {
	switch tx.Dialector.Name() {
	case "postgres":
		return tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?)::bigint)", "upload-storage:"+userID).Error
	case "sqlite":
		// SQLite has no advisory lock. Upsert a dedicated account row so every
		// reservation transaction starts with a real write and serializes read
		// plus reserved-capacity decisions across instances sharing the file.
		lock := model.UploadStorageLock{UserID: userID, LockedAt: time.Now()}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.Assignments(map[string]any{"locked_at": time.Now()}),
		}).Create(&lock).Error
	default:
		return gorm.ErrInvalidData
	}
}

// releaseExpiredUploadReservations frees both the daily quota and the capacity
// held by reservations that can no longer commit. Callers already hold the
// account lock and run inside the transaction that will create or consume a
// reservation.
func releaseExpiredUploadReservations(tx *gorm.DB, userID string, now time.Time) error {
	var expired []model.UploadReservation
	if err := tx.Where("user_id = ? AND expires_at <= ?", userID, now).Find(&expired).Error; err != nil {
		return err
	}
	repo := New(tx)
	for _, old := range expired {
		if old.Size > 0 && old.Day != "" {
			if err := repo.ReleaseDailyUpload(old.UserID, old.Day, old.Size); err != nil {
				return err
			}
		}
		if err := tx.Delete(&model.UploadReservation{}, "id = ? AND user_id = ?", old.ID, old.UserID).Error; err != nil {
			return err
		}
	}
	return nil
}

func activeUploadPendingBytes(tx *gorm.DB, userID string, now time.Time) (int64, error) {
	var pending int64
	err := tx.Model(&model.UploadReservation{}).Select("COALESCE(SUM(size),0)").
		Where("user_id = ? AND expires_at > ?", userID, now).Scan(&pending).Error
	return pending, err
}

func activeCrossLimitReservations(tx *gorm.DB, userID string, now time.Time) (int64, error) {
	var active int64
	err := tx.Model(&model.UploadReservation{}).
		Where("user_id = ? AND expires_at > ? AND allow_cross_limit = ?", userID, now, true).
		Count(&active).Error
	return active, err
}

type uploadReservationPolicy struct {
	dailyLimit      int64
	storedLimit     int64
	sessionLimit    int
	allowCrossLimit bool
	replay          bool
}

func (r *Repository) reserveUploadReservation(reservation *model.UploadReservation, policy uploadReservationPolicy) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, reservation.UserID); err != nil {
			return err
		}
		now := time.Now()
		if !reservation.ExpiresAt.After(now) {
			return ErrUploadReservationExpired
		}
		if err := releaseExpiredUploadReservations(tx, reservation.UserID, now); err != nil {
			return err
		}
		repo := New(tx)
		if policy.sessionLimit > 0 {
			var active int64
			if err := tx.Model(&model.UploadReservation{}).Where("user_id = ? AND expires_at > ?", reservation.UserID, now).Count(&active).Error; err != nil {
				return err
			}
			if active >= int64(policy.sessionLimit) {
				return ErrUploadSessionLimit
			}
		}
		if policy.replay {
			reservation.Size = 0
			reservation.Day = ""
			reservation.Kind = model.UploadReservationKindReplay
			reservation.AllowCrossLimit = false
			return tx.Create(reservation).Error
		}
		if reservation.Size <= 0 {
			return ErrUploadStorageLimit
		}
		stored, err := repo.UserStoredFileBytes(reservation.UserID)
		if err != nil {
			return err
		}
		pending, err := activeUploadPendingBytes(tx, reservation.UserID, now)
		if err != nil {
			return err
		}
		if policy.allowCrossLimit {
			if stored > policy.storedLimit {
				return ErrUploadStorageLimit
			}
			if stored+pending > policy.storedLimit {
				return ErrUploadStorageLimit
			}
			activeCrossing, err := activeCrossLimitReservations(tx, reservation.UserID, now)
			if err != nil {
				return err
			}
			if activeCrossing > 0 {
				return ErrUploadStorageLimit
			}
			reservation.AllowCrossLimit = stored+pending+reservation.Size > policy.storedLimit
		} else {
			reservation.AllowCrossLimit = false
			if stored+pending+reservation.Size >= policy.storedLimit {
				return ErrUploadStorageLimit
			}
		}
		reservation.Day = now.UTC().Format("2006-01-02")
		if err := repo.ReserveDailyUpload(reservation.UserID, reservation.Day, reservation.Size, policy.dailyLimit); err != nil {
			return err
		}
		return tx.Create(reservation).Error
	})
}

// ReserveUploadSession reserves a chunked upload. Chunk and ordinary uploads
// share the same per-account crossing entitlement, decided atomically here.
func (r *Repository) ReserveUploadSession(reservation *model.UploadReservation, dailyLimit, storedLimit int64, sessionLimit int) error {
	if reservation.Kind == "" {
		reservation.Kind = model.UploadReservationKindChunk
	}
	return r.reserveUploadReservation(reservation, uploadReservationPolicy{
		dailyLimit: dailyLimit, storedLimit: storedLimit, sessionLimit: sessionLimit, allowCrossLimit: true,
	})
}

// ReserveUploadReservation reserves an ordinary upload, URL import or retry.
func (r *Repository) ReserveUploadReservation(reservation *model.UploadReservation, dailyLimit, storedLimit int64) error {
	reservation.Kind = model.UploadReservationKindUpload
	return r.reserveUploadReservation(reservation, uploadReservationPolicy{
		dailyLimit: dailyLimit, storedLimit: storedLimit, allowCrossLimit: true,
	})
}

// ReserveGeneratedUploadReservation keeps generated output strict: it may not
// fill or exceed the account capacity, even if a user upload crossed it.
func (r *Repository) ReserveGeneratedUploadReservation(reservation *model.UploadReservation, dailyLimit, storedLimit int64) error {
	reservation.Kind = model.UploadReservationKindGenerated
	return r.reserveUploadReservation(reservation, uploadReservationPolicy{
		dailyLimit: dailyLimit, storedLimit: storedLimit,
	})
}

// ReserveUploadReplaySession records an idempotent retry of an already-ready
// upload. It holds no bytes and must not consume the crossing entitlement, but
// it still counts toward the account's concurrent upload session limit.
func (r *Repository) ReserveUploadReplaySession(reservation *model.UploadReservation, sessionLimit int) error {
	if sessionLimit <= 0 {
		return ErrUploadSessionLimit
	}
	return r.reserveUploadReservation(reservation, uploadReservationPolicy{replay: true, sessionLimit: sessionLimit})
}

// UploadStorageSnapshotLocked returns stored and active reservation bytes
// without opening a new transaction or taking the lock again. The caller must
// already hold the account upload storage lock in this transaction, as
// WithCanvasTransferStorageLock does for bulk internal canvas transfers.
func (r *Repository) UploadStorageSnapshotLocked(userID string) (int64, int64, error) {
	now := time.Now()
	if err := releaseExpiredUploadReservations(r.db, userID, now); err != nil {
		return 0, 0, err
	}
	stored, err := New(r.db).UserStoredFileBytes(userID)
	if err != nil {
		return 0, 0, err
	}
	pending, err := activeUploadPendingBytes(r.db, userID, now)
	return stored, pending, err
}

// UploadStorageSnapshot returns stored bytes and active reservation bytes for
// generation admission. Expired reservations are released before reading so a
// crashed or abandoned upload cannot block generation indefinitely.
func (r *Repository) UploadStorageSnapshot(userID string) (int64, int64, error) {
	var stored, pending int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, userID); err != nil {
			return err
		}
		var err error
		stored, pending, err = New(tx).UploadStorageSnapshotLocked(userID)
		return err
	})
	return stored, pending, err
}

// ConsumeUploadReservation drops a reservation once its resource is persisted.
// The daily quota stays charged; this only makes the call idempotent with the
// transactional save that already deleted the row.
func (r *Repository) ConsumeUploadReservation(userID, id string, size int64) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, userID); err != nil {
			return err
		}
		if id != "" {
			return tx.Delete(&model.UploadReservation{}, "id = ? AND user_id = ?", id, userID).Error
		}
		if size <= 0 {
			return nil
		}
		var reservation model.UploadReservation
		if err := tx.Where("user_id = ? AND size = ? AND expires_at > ?", userID, size, time.Now()).Order("expires_at asc").First(&reservation).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		return tx.Delete(&model.UploadReservation{}, "id = ? AND user_id = ?", reservation.ID, userID).Error
	})
}

func (r *Repository) ReleaseUploadSession(userID, id string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, userID); err != nil {
			return err
		}
		var reservation model.UploadReservation
		if err := tx.Where("id = ? AND user_id = ?", id, userID).First(&reservation).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if reservation.Size > 0 && reservation.Day != "" {
			if err := New(tx).ReleaseDailyUpload(userID, reservation.Day, reservation.Size); err != nil {
				return err
			}
		}
		return tx.Delete(&reservation).Error
	})
}

// SaveResourceWithinStorageLimit publishes ready bytes and consumes the session
// reservation under the same database lock used by admission on every instance.
// A valid upload/chunk reservation is honored even when other admitted uploads
// have already consumed the nominal remaining space; only one reservation per
// account is allowed to cross the limit. Generated and unreserved writes stay
// strict and are rejected at or above capacity.
func (r *Repository) SaveResourceWithinStorageLimit(resource *model.Resource, limit, dailyLimit int64, reservationID string) error {
	var objectID string
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, resource.UserID); err != nil {
			return err
		}
		now := time.Now()
		if err := releaseExpiredUploadReservations(tx, resource.UserID, now); err != nil {
			return err
		}
		var reservation model.UploadReservation
		hasReservation := reservationID != ""
		if hasReservation {
			if err := tx.Where("id = ? AND user_id = ? AND size = ? AND expires_at > ?", reservationID, resource.UserID, resource.Size, now).First(&reservation).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrUploadReservationExpired
				}
				return err
			}
			if reservation.Kind == model.UploadReservationKindReplay {
				return ErrUploadReservationExpired
			}
			day := now.UTC().Format("2006-01-02")
			if reservation.Day != day {
				repo := New(tx)
				if err := repo.ReserveDailyUpload(resource.UserID, day, reservation.Size, dailyLimit); err != nil {
					return err
				}
				if err := repo.ReleaseDailyUpload(resource.UserID, reservation.Day, reservation.Size); err != nil {
					return err
				}
			}
		}
		// Save inside the transaction so physical-object deduplication uses the
		// existing usage query; rollback leaves the resource non-ready on denial.
		if err := tx.Save(resource).Error; err != nil {
			return err
		}
		boundObjectID, err := bindReadyResourceObject(tx, resource)
		if err != nil {
			return err
		}
		objectID = boundObjectID
		stored, err := New(tx).UserStoredFileBytes(resource.UserID)
		if err != nil {
			return err
		}
		if hasReservation {
			if reservation.Kind == model.UploadReservationKindGenerated {
				var pending int64
				if err := tx.Model(&model.UploadReservation{}).Select("COALESCE(SUM(size),0)").
					Where("user_id = ? AND id <> ? AND expires_at > ? AND kind <> ?", resource.UserID, reservationID, now, model.UploadReservationKindReplay).
					Scan(&pending).Error; err != nil {
					return err
				}
				if stored >= limit || pending >= limit-stored {
					return ErrUploadStorageLimit
				}
			}
			return tx.Delete(&model.UploadReservation{}, "id = ? AND user_id = ?", reservationID, resource.UserID).Error
		}
		var pending int64
		if err := tx.Model(&model.UploadReservation{}).Select("COALESCE(SUM(size),0)").
			Where("user_id = ? AND expires_at > ? AND kind <> ?", resource.UserID, now, model.UploadReservationKindReplay).
			Scan(&pending).Error; err != nil {
			return err
		}
		if stored >= limit || pending >= limit-stored {
			return ErrUploadStorageLimit
		}
		return nil
	})
	if err == nil && objectID != "" {
		resource.ObjectID = objectID
	}
	return err
}

// bindReadyResourceObject 在 ready 写事务内为本地或平台位置的新资源建立不可变对象绑定。
// 个人 OSS、归属不明和仍有待补传任务的本地文件保持未绑定，与 v122 迁移判定一致。
func bindReadyResourceObject(tx *gorm.DB, resource *model.Resource) (string, error) {
	if resource == nil || resource.Status != model.ResourceStatusReady || strings.TrimSpace(resource.ObjectKey) == "" || strings.TrimSpace(resource.ObjectID) != "" {
		return "", nil
	}
	if !tx.Migrator().HasTable(&model.ResourceObject{}) {
		return "", nil
	}
	provider := firstResourceProvider(resource.Provider)
	if provider == "local" {
		if tx.Migrator().HasTable(&model.ResourceOffloadJob{}) {
			var pending int64
			if err := tx.Model(&model.ResourceOffloadJob{}).
				Where("local_object_key = ? AND status IN ?", resource.ObjectKey, []model.ResourceOffloadStatus{model.ResourceOffloadStatusPending, model.ResourceOffloadStatusProcessing, model.ResourceOffloadStatusFailed}).
				Count(&pending).Error; err != nil {
				return "", err
			}
			if pending > 0 {
				return "", nil
			}
		}
	} else {
		if strings.TrimSpace(resource.StorageSettingID) == "" || !tx.Migrator().HasTable(&model.StorageLocation{}) {
			return "", nil
		}
		var platform int64
		if err := tx.Model(&model.StorageLocation{}).Where("id = ? AND scope = 'platform'", resource.StorageSettingID).Count(&platform).Error; err != nil {
			return "", err
		}
		if platform == 0 {
			return "", nil
		}
	}
	object := resourceObjectFromResource(resource)
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(object).Error; err != nil {
		return "", err
	}
	if err := lockReadyResourceObject(tx, object.ID); err != nil {
		return "", err
	}
	bound := tx.Model(&model.Resource{}).
		Where("id = ? AND user_id = ? AND status = ? AND COALESCE(object_id, '') = ''", resource.ID, resource.UserID, model.ResourceStatusReady).
		UpdateColumn("object_id", object.ID)
	if bound.Error != nil {
		return "", bound.Error
	}
	if bound.RowsAffected != 1 {
		return "", ErrResourceObjectUnavailable
	}
	return object.ID, nil
}
