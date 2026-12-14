package app

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) canvasTransferResources(userID string, ids []string, internal bool) ([]model.Resource, error) {
	var err error
	if internal {
		err = s.prepareCanvasTransferStorage(userID, ids)
	}
	var resources []model.Resource
	if err == nil {
		resources, err = s.repo.ResourcesForTransfer(userID, ids, internal)
	}
	if err != nil {
		var failure *repository.ResourceTransferError
		if errors.As(err, &failure) {
			return nil, &canvastransfer.DependencyError{ResourceID: failure.ResourceID, Cause: transferResourceError(err)}
		}
		return nil, transferResourceError(err)
	}
	return resources, nil
}

// 旧云存储先按配置快照证明归属，再条件批量补齐位置；不能凭可读 URL 授予转交权限。
func (s *Service) prepareCanvasTransferStorage(userID string, ids []string) error {
	rows, err := s.repo.ResourcesForUserIDs(userID, ids)
	if err != nil {
		return err
	}
	candidates, locationIDs := []model.Resource{}, []string{}
	for _, row := range rows {
		provider := strings.ToLower(strings.TrimSpace(row.Provider))
		if row.ObjectID == "" && provider != "" && provider != "local" {
			candidates = append(candidates, row)
			if row.StorageSettingID != "" {
				locationIDs = append(locationIDs, row.StorageSettingID)
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	locations, err := s.repo.StorageLocationsByIDs(locationIDs)
	if err != nil {
		return err
	}
	known := map[string]string{}
	for _, location := range locations {
		known[location.ID] = location.Scope
	}
	var settings []model.UserOSSSetting
	var private []ossSettingValue
	var platform ossSettingValue
	loaded := false
	repairs := []model.Resource{}
	for _, row := range candidates {
		fail := func(cause error) error { return &repository.ResourceTransferError{ResourceID: row.ID, Cause: cause} }
		if row.Status != model.ResourceStatusReady {
			return fail(repository.ErrTransferResourcePending)
		}
		if scope, exists := known[row.StorageSettingID]; row.StorageSettingID != "" && exists {
			if scope == "platform" {
				continue
			}
			if scope == "user" {
				return fail(repository.ErrResourceObjectNotTransferable)
			}
			return fail(repository.ErrResourceObjectStorageUnknown)
		}
		if !loaded {
			settings, err = s.repo.UserOSSSettingsForUser(userID)
			if err != nil {
				return err
			}
			for i := range settings {
				value, err := s.userOSSSettingValue(&settings[i])
				if err != nil {
					return err
				}
				private = append(private, value)
			}
			_, platform, err = s.readOSSSetting()
			if err != nil {
				return err
			}
			loaded = true
		}
		if row.StorageSettingID != "" {
			for _, setting := range settings {
				if setting.ID == row.StorageSettingID {
					return fail(repository.ErrResourceObjectNotTransferable)
				}
			}
			return fail(repository.ErrResourceObjectStorageUnknown)
		}
		for _, value := range private {
			if resourceStorageMatches(value, &row) {
				return fail(repository.ErrResourceObjectNotTransferable)
			}
		}
		if !resourceStorageMatches(platform, &row) {
			return fail(repository.ErrResourceObjectStorageUnknown)
		}
		repairs = append(repairs, row)
	}
	if len(repairs) == 0 {
		return nil
	}
	platform, err = s.ensureResourceStorageLocation("platform", "", platform)
	if err != nil {
		return err
	}
	return s.repo.BindUntrackedResourceStorages(repairs, platform.StorageLocationID)
}

func (s *Service) canvasTransferResourceObject(resource *model.Resource) (*model.ResourceObject, error) {
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	if resource.ObjectID != "" || provider == "" || provider == "local" {
		return s.repo.EnsureResourceObject(resource)
	}
	if resource.StorageSettingID != "" {
		if _, err := s.repo.StorageLocation(resource.StorageSettingID); err == nil {
			return s.repo.EnsureResourceObject(resource)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		// 旧个人存储使用配置版本 ID，不能因为同名平台桶而转成可共享资源。
		if _, _, err := s.readUserOSSSettingByID(resource.UserID, resource.StorageSettingID); err == nil {
			return nil, repository.ErrResourceObjectNotTransferable
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		return nil, repository.ErrResourceObjectStorageUnknown
	}
	if _, err := s.userOSSSettingForResource(resource.UserID, resource); err == nil {
		return nil, repository.ErrResourceObjectNotTransferable
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	_, platform, err := s.readOSSSetting()
	if err != nil {
		return nil, err
	}
	// 只修复与平台实际位置完全一致的文件；URL 可读本身不能证明再分发权限。
	if !resourceStorageMatches(platform, resource) {
		return nil, repository.ErrResourceObjectStorageUnknown
	}
	platform, err = s.ensureResourceStorageLocation("platform", "", platform)
	if err != nil {
		return nil, err
	}
	bound, err := s.repo.BindUntrackedResourceStorage(resource, platform.StorageLocationID)
	if err != nil {
		return nil, err
	}
	*resource = *bound
	return s.repo.EnsureResourceObject(resource)
}
