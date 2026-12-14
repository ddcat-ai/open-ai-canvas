package repository

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestTransferObjectBindingRejectsChangedPhysicalSnapshot(t *testing.T) {
	for _, field := range []string{"provider", "endpoint", "bucket", "object_key", "storage_setting_id"} {
		t.Run(field, func(t *testing.T) {
			r := objectTestRepository(t)
			if err := r.CreateStorageLocation(&model.StorageLocation{ID: "platform", Scope: "platform", Provider: "aliyun", LocationDigest: "platform"}); err != nil {
				t.Fatal(err)
			}
			good := model.Resource{ID: "good", UserID: "alice", Provider: "local", ObjectKey: "good.png", Status: model.ResourceStatusReady}
			moving := model.Resource{ID: "moving", UserID: "alice", Provider: "aliyun", Endpoint: "https://oss.example.com", Bucket: "old", StorageSettingID: "platform", ObjectKey: "old.png", Status: model.ResourceStatusReady}
			for _, row := range []*model.Resource{&good, &moving} {
				if err := r.CreateResource(row); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := r.ResourcesForUserIDs("alice", []string{good.ID, moving.ID})
			if err != nil {
				t.Fatal(err)
			}
			// 模拟读取结束后，另一事务已提交了物理位置或存储绑定变更。
			if err := r.db.Model(&model.Resource{}).Where("id = ?", moving.ID).UpdateColumn(field, "moved").Error; err != nil {
				t.Fatal(err)
			}
			err = r.db.Transaction(func(tx *gorm.DB) error { return prepareTransferObjects(tx, rows, true) })
			if !errors.Is(err, ErrResourceObjectUnavailable) {
				t.Fatalf("没有拒绝过期快照：%v", err)
			}
			var saved model.Resource
			if err := r.db.First(&saved, "id = ?", moving.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.ObjectID != "" {
				t.Fatal("迁移后的资源被重新绑定到旧对象")
			}
			var value string
			if err := r.db.Model(&model.Resource{}).Where("id = ?", moving.ID).Pluck(field, &value).Error; err != nil || value != "moved" {
				t.Fatalf("并发迁移记录被覆盖：%q %v", value, err)
			}
			saved = model.Resource{}
			if err := r.db.First(&saved, "id = ?", good.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.ObjectID != "" {
				t.Fatal("失败批次留下部分绑定")
			}
			var count int64
			if err := r.db.Model(&model.ResourceObject{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("失败批次留下对象：%d %v", count, err)
			}
		})
	}
}

func TestUntrackedResourceStorageBindingAcceptsLegacyNulls(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run(fmt.Sprint(batch), func(t *testing.T) {
			r := objectTestRepository(t)
			row := &model.Resource{ID: "legacy", UserID: "alice", Provider: "aliyun", Endpoint: "https://oss.example.com", Bucket: "bucket", ObjectKey: "file.png", Status: model.ResourceStatusReady}
			if err := r.CreateResource(row); err != nil {
				t.Fatal(err)
			}
			if err := r.db.Model(&model.Resource{}).Where("id = ?", row.ID).UpdateColumns(map[string]any{"object_id": nil, "storage_setting_id": nil}).Error; err != nil {
				t.Fatal(err)
			}
			if batch {
				if err := r.BindUntrackedResourceStorages([]model.Resource{*row}, "platform"); err != nil {
					t.Fatal(err)
				}
			} else if _, err := r.BindUntrackedResourceStorage(row, "platform"); err != nil {
				t.Fatal(err)
			}
			stored, err := r.ResourceForUser("alice", row.ID)
			if err != nil || stored.StorageSettingID != "platform" {
				t.Fatalf("历史 NULL 未绑定：%v", err)
			}
		})
	}
}

func TestTransferResourcesBatchQueriesAndSharedProjection(t *testing.T) {
	for _, mode := range []string{"portable", "internal", "shared"} {
		for _, count := range []int{0, 1, 100, 201} {
			t.Run(fmt.Sprintf("%s/%d", mode, count), func(t *testing.T) {
				r := objectTestRepository(t)
				ids := []string{}
				for i := 0; i < count; i++ {
					row := &model.Resource{ID: fmt.Sprintf("file-%03d", i), UserID: "alice", Provider: "local", ObjectKey: fmt.Sprintf("%d.png", i), Status: model.ResourceStatusReady, Size: 7}
					if err := r.CreateResource(row); err != nil {
						t.Fatal(err)
					}
					if mode == "shared" {
						object, err := r.EnsureResourceObject(row)
						if err != nil {
							t.Fatal(err)
						}
						if err := r.db.Model(object).Update("thumbnail_status", model.ThumbnailStatusReady).Error; err != nil {
							t.Fatal(err)
						}
					}
					ids = append(ids, row.ID)
				}
				queries := 0
				if err := r.db.Callback().Query().After("gorm:query").Register("test:transfer-query-count", func(*gorm.DB) { queries++ }); err != nil {
					t.Fatal(err)
				}
				rows, err := r.ResourcesForTransfer("alice", ids, mode == "internal")
				if err != nil || len(rows) != count {
					t.Fatalf("rows=%d err=%v", len(rows), err)
				}
				perBatch := 2
				if mode == "portable" {
					perBatch = 1
				}
				if expected := perBatch * ((count + 199) / 200); queries != expected {
					t.Fatalf("queries=%d expected=%d", queries, expected)
				}
				for _, row := range rows {
					if mode == "internal" && row.ObjectID == "" {
						t.Fatal("未批量绑定共享对象")
					}
					if mode == "shared" && row.ThumbnailStatus != model.ThumbnailStatusReady {
						t.Fatal("未返回对象权威状态")
					}
				}
			})
		}
	}
}

func TestTransferResourcesRejectInvalidBatchAndRollback(t *testing.T) {
	for _, scenario := range []string{"foreign", "missing", "pending", "private", "deleting", "offloading"} {
		t.Run(scenario, func(t *testing.T) {
			r := objectTestRepository(t)
			good := &model.Resource{ID: "a-valid", UserID: "alice", Provider: "local", ObjectKey: "good.png", Status: model.ResourceStatusReady}
			bad := &model.Resource{ID: "z-invalid", UserID: "alice", Provider: "local", ObjectKey: "bad.png", Status: model.ResourceStatusReady}
			switch scenario {
			case "foreign":
				bad.UserID = "bob"
			case "pending":
				bad.Status = model.ResourceStatusPending
			case "private":
				bad.Provider, bad.StorageSettingID = "s3", "private"
			}
			if err := r.CreateResource(good); err != nil {
				t.Fatal(err)
			}
			if scenario != "missing" {
				if err := r.CreateResource(bad); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "deleting" {
				object, err := r.EnsureResourceObject(bad)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.db.Model(object).Update("status", "deleting").Error; err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "offloading" {
				if err := r.db.AutoMigrate(&model.ResourceOffloadJob{}); err != nil {
					t.Fatal(err)
				}
				if err := r.db.Create(&model.ResourceOffloadJob{ID: "offload", ResourceID: bad.ID, LocalObjectKey: bad.ObjectKey, Status: model.ResourceOffloadStatusProcessing}).Error; err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.ResourcesForTransfer("alice", []string{good.ID, bad.ID}, true); err == nil {
				t.Fatal("非法依赖被接受")
			}
			var saved model.Resource
			if err := r.db.First(&saved, "id = ?", good.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.ObjectID != "" {
				t.Fatal("失败导出留下部分绑定")
			}
			var objects int64
			if err := r.db.Model(&model.ResourceObject{}).Where("id = ?", ResourceObjectIdentity(good)).Count(&objects).Error; err != nil || objects != 0 {
				t.Fatalf("失败导出留下孤立对象：%d %v", objects, err)
			}
		})
	}
}
