package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCanvasTransferRepairsUnregisteredPlatformStorage(t *testing.T) {
	svc, _ := canvasTransferTestService(t)
	setting := ossSettingValue{Enabled: true, Provider: aliyunOSSProvider, Endpoint: "https://oss.example.com", Bucket: "platform", AccessKeyID: "test-key", AccessKeySecret: "test-secret"}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: encodeStorageSettingsForAccessTest(t, svc, setting)}); err != nil {
		t.Fatal(err)
	}
	source, err := svc.repo.ResourceForUser("alice", "transfer-file")
	if err != nil {
		t.Fatal(err)
	}
	source.Provider, source.Endpoint, source.Bucket = setting.Provider, setting.Endpoint, setting.Bucket
	if err := svc.repo.SaveResource(source); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"}); err != nil {
		t.Fatal(err)
	}
	stored, err := svc.repo.ResourceForUser("alice", source.ID)
	if err != nil || stored.StorageSettingID == "" || stored.ObjectID == "" {
		t.Fatalf("未修复平台资源绑定：%v", err)
	}
	location, err := svc.repo.StorageLocation(stored.StorageSettingID)
	if err != nil || location.Scope != "platform" {
		t.Fatalf("平台归属错误：%v", err)
	}
	_, id, enabled, err := svc.activeResourceOSSSetting("alice")
	if err != nil || !enabled || id != stored.StorageSettingID {
		t.Fatalf("后续上传未复用平台位置：%v", err)
	}
	if _, err := svc.repo.CloneResourceObjectForUser(stored, "bob", "repaired-copy"); err != nil {
		t.Fatal(err)
	}
}

func TestCanvasTransferKeepsPrivateAndUnknownStorageRestricted(t *testing.T) {
	for _, mode := range []string{"personal-empty", "personal-legacy", "unknown", "missing-binding"} {
		t.Run(mode, func(t *testing.T) {
			svc, _ := canvasTransferTestService(t)
			setting := ossSettingValue{Enabled: true, Provider: aliyunOSSProvider, Endpoint: "https://oss.example.com", Bucket: "platform", AccessKeyID: "test-key", AccessKeySecret: "test-secret"}
			encoded := encodeStorageSettingsForAccessTest(t, svc, setting)
			if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: encoded}); err != nil {
				t.Fatal(err)
			}
			source, err := svc.repo.ResourceForUser("alice", "transfer-file")
			if err != nil {
				t.Fatal(err)
			}
			source.Provider, source.Endpoint, source.Bucket = setting.Provider, setting.Endpoint, setting.Bucket
			want := repository.ErrResourceObjectStorageUnknown
			switch mode {
			case "personal-empty", "personal-legacy":
				if err := svc.repo.Create(&model.UserOSSSetting{ID: "legacy-private", UserID: "alice", Enabled: true, ValueJSON: encoded}); err != nil {
					t.Fatal(err)
				}
				want = repository.ErrResourceObjectNotTransferable
				if mode == "personal-legacy" {
					source.StorageSettingID = "legacy-private"
				}
			case "unknown":
				source.Bucket = "other-bucket"
			case "missing-binding":
				source.StorageSettingID = "missing-location"
			}
			if err := svc.repo.SaveResource(source); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.canvasTransferResourceObject(source); !errors.Is(err, want) {
				t.Fatalf("错误归属被放行：%v", err)
			}
		})
	}
}
