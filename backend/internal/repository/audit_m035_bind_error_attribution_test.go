package repository

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// BindUntrackedResourceStorages 必须把未匹配行的真实 ID 报出来，而不是永远指向批次首行；
// 任何一行失败都要整批回滚，不能留下部分绑定。
func TestBindUntrackedResourceStoragesAttributesActualUnmatchedRow(t *testing.T) {
	cases := []struct {
		name      string
		mutate    func(t *testing.T, db *gorm.DB)
		wantError string
	}{
		{
			name: "third-row-object-key-changed",
			mutate: func(t *testing.T, db *gorm.DB) {
				if err := db.Model(&model.Resource{}).Where("id = ?", "bt-3").Update("object_key", "bt-3-moved").Error; err != nil {
					t.Fatal(err)
				}
			},
			wantError: "bt-3",
		},
		{
			name: "second-row-bound-to-other-location",
			mutate: func(t *testing.T, db *gorm.DB) {
				if err := db.Model(&model.Resource{}).Where("id = ?", "bt-2").Update("storage_setting_id", "loc-other").Error; err != nil {
					t.Fatal(err)
				}
			},
			wantError: "bt-2",
		},
		{
			name: "second-row-already-bound-to-target-location",
			mutate: func(t *testing.T, db *gorm.DB) {
				if err := db.Model(&model.Resource{}).Where("id = ?", "bt-2").Update("storage_setting_id", "loc-1").Error; err != nil {
					t.Fatal(err)
				}
			},
			wantError: "bt-2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := objectTestRepository(t)
			rows := []model.Resource{
				{ID: "bt-1", UserID: "u1", Provider: "aliyun", Bucket: "b1", ObjectKey: "k1", Status: model.ResourceStatusReady},
				{ID: "bt-2", UserID: "u1", Provider: "aliyun", Bucket: "b1", ObjectKey: "k2", Status: model.ResourceStatusReady},
				{ID: "bt-3", UserID: "u1", Provider: "aliyun", Bucket: "b1", ObjectKey: "k3", Status: model.ResourceStatusReady},
			}
			for i := range rows {
				if err := repo.CreateResource(&rows[i]); err != nil {
					t.Fatal(err)
				}
			}
			// 快照读取之后，库内某一行被改动，只有这一行不满足条件绑定。
			tc.mutate(t, repo.db)

			err := repo.BindUntrackedResourceStorages(rows, "loc-1")
			var transferErr *ResourceTransferError
			if !errors.As(err, &transferErr) {
				t.Fatalf("BindUntrackedResourceStorages err = %v, want *ResourceTransferError", err)
			}
			if !errors.Is(err, ErrResourceObjectUnavailable) {
				t.Fatalf("err cause = %v, want ErrResourceObjectUnavailable", err)
			}
			if transferErr.ResourceID != tc.wantError {
				t.Fatalf("ResourceTransferError.ResourceID = %q, want %q", transferErr.ResourceID, tc.wantError)
			}
			for _, row := range rows {
				if row.ID == tc.wantError {
					continue
				}
				var got model.Resource
				if err := repo.db.First(&got, "id = ?", row.ID).Error; err != nil {
					t.Fatal(err)
				}
				if got.StorageSettingID != "" {
					t.Fatalf("失败批次留下部分绑定：%s storage_setting_id = %q", row.ID, got.StorageSettingID)
				}
			}
		})
	}
}

func TestBindUntrackedResourceStoragesBindsWholeMatchingBatch(t *testing.T) {
	repo := objectTestRepository(t)
	rows := []model.Resource{
		{ID: "ok-1", UserID: "u1", Provider: "aliyun", Bucket: "b1", ObjectKey: "k1", Status: model.ResourceStatusReady},
		{ID: "ok-2", UserID: "u1", Provider: "aliyun", Bucket: "b1", ObjectKey: "k2", Status: model.ResourceStatusReady},
	}
	for i := range rows {
		if err := repo.CreateResource(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.BindUntrackedResourceStorages(rows, "loc-1"); err != nil {
		t.Fatalf("整批匹配时不应报错：%v", err)
	}
	for _, row := range rows {
		var got model.Resource
		if err := repo.db.First(&got, "id = ?", row.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.StorageSettingID != "loc-1" {
			t.Fatalf("%s storage_setting_id = %q, want loc-1", row.ID, got.StorageSettingID)
		}
	}
}
