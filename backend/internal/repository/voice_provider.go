package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

type ManagedVoice struct {
	model.VoiceProfile
	ChannelID      string
	Protocol       string
	ConnectionRef  string
	Source         string
	RemoteID       string
	ActivateBefore *time.Time
	ActivatedAt    *time.Time
}

func (r *Repository) managedVoices(userID string) *gorm.DB {
	return r.db.Table("voice_profiles AS p").Joins("JOIN voice_provider_bindings AS b ON p.id = b.profile_id").
		Select("p.*, b.channel_id, b.provider AS protocol, b.connection_ref, b.source, b.remote_id, b.activate_before, b.activated_at").
		Where("p.user_id = ? AND p.provider = ? AND p.status = ? AND b.remote_id IS NOT NULL", userID, "managed", "active")
}

func (r *Repository) ManagedVoice(userID, profileID string) (*ManagedVoice, error) {
	var result ManagedVoice
	err := r.managedVoices(userID).Where("p.id = ?", profileID).Take(&result).Error
	return &result, err
}

func (r *Repository) ManagedVoices(userID, channelID, provider, connection string) ([]ManagedVoice, error) {
	var rows []ManagedVoice
	err := r.managedVoices(userID).Where("b.channel_id = ? AND b.provider = ? AND b.connection_ref = ?", channelID, provider, connection).
		Order("p.created_at DESC").Find(&rows).Error
	return rows, err
}

func (r *Repository) BeginVoiceCreation(binding *model.VoiceProviderBinding) (bool, error) {
	res := r.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "profile_id"}}, DoNothing: true}).Create(binding)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) CompleteVoiceCreation(profile *model.VoiceProfile, remoteID string, deadline *time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.VoiceProviderBinding{}).Where("profile_id = ? AND remote_id IS NULL", profile.ID).
			Updates(map[string]any{"remote_id": remoteID, "activate_before": deadline})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrTaskStateConflict
		}
		return tx.Create(profile).Error
	})
}

func (r *Repository) ActivateVoices(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	owned := r.db.Model(&model.VoiceProfile{}).Select("id").Where("user_id = ? AND id IN ?", userID, ids)
	return r.db.Model(&model.VoiceProviderBinding{}).Where("profile_id IN (?) AND activated_at IS NULL", owned).
		Update("activated_at", time.Now()).Error
}

func (r *Repository) SetVoicePreview(userID, id, resourceID string) error {
	result := r.db.Model(&model.VoiceProfile{}).Where("user_id = ? AND id = ? AND provider = ?", userID, id, "managed").Update("sample_resource_id", resourceID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}
