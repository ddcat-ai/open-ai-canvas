package repository

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// lockFirstRegistration serializes the "is this the first user?" decision across
// instances. PostgreSQL uses a transaction-scoped advisory lock; SQLite takes the
// database write lock with a no-op update before counting users.
func lockFirstRegistration(tx *gorm.DB) error {
	switch tx.Dialector.Name() {
	case "postgres":
		return tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?)::bigint)", "registration-first-admin").Error
	case "sqlite":
		return tx.Exec("UPDATE users SET updated_at = updated_at WHERE 1 = 0").Error
	default:
		return gorm.ErrInvalidData
	}
}

func assignRegistrationRole(tx *gorm.DB, user *model.User, allowInitialAdmin bool) error {
	if !allowInitialAdmin {
		user.Role = model.UserRoleUser
		return nil
	}
	var count int64
	if err := tx.Model(&model.User{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		user.Role = model.UserRoleAdmin
	} else {
		user.Role = model.UserRoleUser
	}
	return nil
}

func createRegisteredUserTx(tx *gorm.DB, user *model.User, allowInitialAdmin bool, beforeCreate func(*gorm.DB) error) error {
	if err := lockRegistrationEmail(tx, user.Email); err != nil {
		return err
	}
	if err := lockFirstRegistration(tx); err != nil {
		return err
	}
	if err := New(tx).CheckEmailAvailable(user.Email, ""); err != nil {
		return err
	}
	if err := assignRegistrationRole(tx, user, allowInitialAdmin); err != nil {
		return err
	}
	if beforeCreate != nil {
		if err := beforeCreate(tx); err != nil {
			return err
		}
	}
	return tx.Create(user).Error
}
