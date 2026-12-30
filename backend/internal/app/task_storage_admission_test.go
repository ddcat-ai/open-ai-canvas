package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestTaskTypeProducesStoredFile(t *testing.T) {
	for _, taskType := range []string{"canvas_image", "canvas_video", "canvas_audio", "video_generate", model.TaskTypeTimelineRender} {
		if !taskTypeProducesStoredFile(taskType) {
			t.Fatalf("taskTypeProducesStoredFile(%q) = false", taskType)
		}
	}
	for _, taskType := range []string{"text", "canvas_text"} {
		if taskTypeProducesStoredFile(taskType) {
			t.Fatalf("taskTypeProducesStoredFile(%q) = true", taskType)
		}
	}
}

func TestValidateStoredFileCapacityRejectsFullAccount(t *testing.T) {
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	for _, test := range []struct {
		name    string
		stored  int64
		pending int64
	}{
		{name: "stored files fill capacity", stored: limit},
		{name: "pending upload fills capacity", stored: limit - 1, pending: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateStoredFileCapacity(test.stored, test.pending, limit)
			if err == nil || !strings.Contains(err.Error(), "账号文件容量已达到") {
				t.Fatalf("validateStoredFileCapacity() error = %v", err)
			}
		})
	}
}

func TestValidateStoredFileCapacityAllowsRemainingSpace(t *testing.T) {
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := validateStoredFileCapacity(limit-2, 1, limit); err != nil {
		t.Fatalf("validateStoredFileCapacity() error = %v", err)
	}
}

func TestRequireStoredFileCapacityForTaskSeesDatabaseReservations(t *testing.T) {
	svc, db := newTimelineTaskTestService(t)
	policy := defaultRuntimePolicy()
	userID := "usr-admission-pending"
	limit := gigabytes(policy.Resource.StoredFileGB)
	day := time.Now().UTC().Format("2006-01-02")
	if err := db.Create(&model.UploadReservation{ID: "pending", UserID: userID, Size: limit, Day: day, Kind: model.UploadReservationKindUpload, ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatalf("seed pending reservation: %v", err)
	}
	err := svc.requireStoredFileCapacityForTask(userID, "canvas_image", policy)
	if err == nil || !strings.Contains(err.Error(), "账号文件容量已达到") {
		t.Fatalf("requireStoredFileCapacityForTask() error = %v, want database reservation rejection", err)
	}
	if err := svc.requireStoredFileCapacityForTask(userID, "canvas_text", policy); err != nil {
		t.Fatalf("text task should ignore file reservations: %v", err)
	}
}

func TestRequireStoredFileCapacityForTaskReleasesExpiredReservation(t *testing.T) {
	svc, db := newTimelineTaskTestService(t)
	policy := defaultRuntimePolicy()
	userID := "usr-admission-expired"
	limit := gigabytes(policy.Resource.StoredFileGB)
	if err := db.Create(&model.UploadReservation{ID: "expired", UserID: userID, Size: limit, Kind: model.UploadReservationKindUpload, ExpiresAt: time.Now().Add(-time.Minute)}).Error; err != nil {
		t.Fatalf("seed expired reservation: %v", err)
	}
	if err := svc.requireStoredFileCapacityForTask(userID, "canvas_image", policy); err != nil {
		t.Fatalf("expired reservation blocked admission: %v", err)
	}
	var count int64
	if err := db.Model(&model.UploadReservation{}).Where("id = ?", "expired").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("expired reservation rows=%d err=%v", count, err)
	}
}

func TestRequireStoredFileCapacityForTaskChecksDailyUploadHeadroom(t *testing.T) {
	policy := defaultRuntimePolicy()
	dailyLimit := megabytes(policy.Resource.DailyUploadMB)
	generatedFileBytes := megabytes(policy.Resource.GeneratedFileMB)
	userID := "usr-admission-daily"
	day := time.Now().UTC().Format("2006-01-02")

	for _, test := range []struct {
		name    string
		used    int64
		wantErr bool
	}{
		{name: "exactly one maximum file remains", used: dailyLimit - generatedFileBytes, wantErr: true},
		{name: "one byte above maximum file remains", used: dailyLimit - generatedFileBytes - 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, db := newTimelineTaskTestService(t)
			if err := db.Create(&model.UserDailyUploadUsage{ID: userID + ":" + day, UserID: userID, Day: day, Bytes: test.used}).Error; err != nil {
				t.Fatalf("seed daily upload usage: %v", err)
			}
			err := svc.requireStoredFileCapacityForTask(userID, "canvas_image", policy)
			if test.wantErr && (err == nil || !strings.Contains(err.Error(), "最大生成文件")) {
				t.Fatalf("requireStoredFileCapacityForTask() error = %v, want daily headroom rejection", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("requireStoredFileCapacityForTask() error = %v, want nil", err)
			}
		})
	}
}

func TestRequireStoredFileCapacityForTaskChecksAssetQuota(t *testing.T) {
	for _, test := range []struct {
		name      string
		configure func(*RuntimePolicySetting)
		payload   string
		wantErr   string
	}{
		{name: "asset count full", configure: func(policy *RuntimePolicySetting) { policy.Resource.AssetCount = 1 }, wantErr: "账号素材数量已达到"},
		{name: "structured storage full", configure: func(policy *RuntimePolicySetting) { policy.Resource.StructuredDataMB = 1 }, payload: strings.Repeat("x", int(megabytes(1))+1), wantErr: "账号画布和素材数据已达到"},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, db := newTimelineTaskTestService(t)
			policy := defaultRuntimePolicy()
			test.configure(&policy)
			if err := db.Create(&model.Asset{ID: "asset-admission-test", UserID: "usr-admission-asset", PayloadJSON: test.payload}).Error; err != nil {
				t.Fatalf("seed asset: %v", err)
			}
			err := svc.requireStoredFileCapacityForTask("usr-admission-asset", "canvas_image", policy)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("requireStoredFileCapacityForTask() error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestRequireStoredFileCapacityForTaskSkipsFileQuotasForText(t *testing.T) {
	svc, db := newTimelineTaskTestService(t)
	policy := defaultRuntimePolicy()
	policy.Resource.AssetCount = 1
	userID := "usr-admission-text"
	day := time.Now().UTC().Format("2006-01-02")
	if err := db.Create(&model.Asset{ID: "asset-admission-text", UserID: userID}).Error; err != nil {
		t.Fatalf("seed asset: %v", err)
	}
	if err := db.Create(&model.UserDailyUploadUsage{ID: userID + ":" + day, UserID: userID, Day: day, Bytes: megabytes(policy.Resource.DailyUploadMB)}).Error; err != nil {
		t.Fatalf("seed daily upload usage: %v", err)
	}
	if err := db.Create(&model.Resource{ID: "resource-admission-text", UserID: userID, Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "admission-text.bin", Size: gigabytes(policy.Resource.StoredFileGB)}).Error; err != nil {
		t.Fatalf("seed stored resource: %v", err)
	}
	if err := svc.requireStoredFileCapacityForTask(userID, "text", policy); err != nil {
		t.Fatalf("requireStoredFileCapacityForTask(text) error = %v, want nil", err)
	}
}

func imageAdmissionTaskService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	s.activeCancels = make(map[string]context.CancelFunc)
	features := defaultFeatureAvailability()
	features.ImageWorkbenchEnabled = true
	saveAdmissionFeatures(t, s, features)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "image-test")
	for _, item := range []any{
		&model.ModelChannel{ID: "image-channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "图像测试"},
		&model.ChannelModel{ID: "image-cm", ChannelID: "image-channel", ModelKey: "image-test", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile), BillingMode: "fixed_request", UnitPriceMicrocredits: 100, PriceConfigured: true, Enabled: true},
		&model.ChannelModelPriceTier{ID: "image-tier", ChannelModelID: "image-cm", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 100, PriceConfigured: true, Enabled: true},
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	return s, db
}

func imageAdmissionTaskRequest() CreateTaskRequest {
	return CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张测试图片",
		Input: map[string]any{
			"mode": "image", "prompt": "生成一张测试图片",
			"config": map[string]any{"channelId": "image-channel", "model": "image-test", "size": "1024x1024", "imageResolution": "1k"},
		},
	}
}

func TestCreateImageTaskRejectsBeforeBillingWhenStorageFull(t *testing.T) {
	s, db := imageAdmissionTaskService(t)
	policy := defaultRuntimePolicy()
	day := time.Now().UTC().Format("2006-01-02")
	if err := db.Create(&model.UserDailyUploadUsage{ID: "user:" + day, UserID: "user", Day: day, Bytes: 0}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{ID: "full-storage", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "full-storage", Size: gigabytes(policy.Resource.StoredFileGB)}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask("user", imageAdmissionTaskRequest()); err == nil || !strings.Contains(err.Error(), "账号文件容量已达到") {
		t.Fatalf("image task admission = %v, want storage capacity rejection", err)
	}
	for _, table := range []any{&model.Task{}, &model.BillingOrder{}, &model.CreditLedgerEntry{}, &model.UploadReservation{}} {
		var count int64
		if err := db.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("%T rows=%d err=%v before billing/queue", table, count, err)
		}
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "user").Error; err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 10000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("credit account changed before admission: %+v", account)
	}
	if _, err := s.CreateTask("user", creationTextRequest()); err != nil {
		t.Fatalf("text task should not be blocked by stored file capacity: %v", err)
	}
}
