package repository

import (
	"errors"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var sqliteSMSConfigurationMu sync.Mutex

// Provider activation and compensation share this lock with SMS plugin toggles.
// PostgreSQL uses a pinned connection so even a one-connection pool can save.
func (r *Repository) WithSMSConfigurationLock(fn func(*Repository) error) error {
	if r.Dialect() != "postgres" {
		sqliteSMSConfigurationMu.Lock()
		defer sqliteSMSConfigurationMu.Unlock()
		return fn(r)
	}
	return r.db.Connection(func(conn *gorm.DB) (err error) {
		// Keep the pinned SQL connection while giving each query a fresh statement.
		session := conn.Session(&gorm.Session{NewDB: true})
		const lockID int64 = 0x534D5353455454
		if err := session.Exec("SELECT pg_advisory_lock(?)", lockID).Error; err != nil {
			return err
		}
		defer func() {
			err = errors.Join(err, session.Exec("SELECT pg_advisory_unlock(?)", lockID).Error)
		}()
		return fn(New(session))
	})
}

func (r *Repository) SaveSMSPluginStateAndAudit(state *model.PluginPlatformState, event *model.AdminAuditEvent) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		repo := New(tx)
		if err := repo.SavePluginPlatformState(state); err != nil {
			return err
		}
		return repo.AppendAdminAudit(event)
	})
}

// Settings and their channels must become visible together, with stale writes rejected.
func (r *Repository) SaveSMSSettingAndChannels(setting, previous *model.SystemSetting, channels []model.SMSChannel, audits ...*model.AdminAuditEvent) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var current model.SystemSetting
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "key = ?", setting.Key).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if previous != nil {
				return ErrChannelConflict
			}
			if err := tx.Create(setting).Error; err != nil {
				return err
			}
		} else {
			if err != nil {
				return err
			}
			if previous == nil || current.ValueJSON != previous.ValueJSON || !current.UpdatedAt.Equal(previous.UpdatedAt) {
				return ErrChannelConflict
			}
			if err := tx.Save(setting).Error; err != nil {
				return err
			}
		}
		for i := range channels {
			row := &channels[i]
			create := row.Version == 0
			if create {
				row.Version = 1
			}
			if err := New(tx).SaveSMSChannel(row, create); err != nil {
				return err
			}
		}
		for _, event := range audits {
			if event != nil {
				if err := New(tx).AppendAdminAudit(event); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
