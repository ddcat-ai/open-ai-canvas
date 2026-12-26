package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestReserveUserUploadQuotaRejectsSingleFileAtLimit(t *testing.T) {
	svc := newResourceTestService(t)
	_, err := svc.reserveUserUploadQuota("user-1", megabytes(defaultRuntimePolicy().Resource.ResourceUploadMB))
	if err == nil || !strings.Contains(err.Error(), "小于 50MB") {
		t.Fatalf("reserveUserUploadQuota() error = %v", err)
	}
}

func TestReserveUserUploadQuotaRejectsDailyTotalAtLimit(t *testing.T) {
	svc := newResourceTestService(t)
	daily := megabytes(defaultRuntimePolicy().Resource.DailyUploadMB)
	chunk := int64(49 << 20)
	for used := int64(0); used+chunk <= daily; used += chunk {
		if _, err := svc.reserveUserUploadQuota("user-1", chunk); err != nil {
			t.Fatal(err)
		}
	}
	// 单文件限(50MB)未命中、今日额度已满 → 拒绝并提示每日上限。
	if _, err := svc.reserveUserUploadQuota("user-1", chunk); err == nil || !strings.Contains(err.Error(), "小于 2GB") {
		t.Fatalf("reserveUserUploadQuota() error = %v", err)
	}
}

func TestReleaseUserUploadQuotaRestoresCapacity(t *testing.T) {
	svc := newResourceTestService(t)
	day, err := svc.reserveUserUploadQuota("user-1", 49<<20)
	if err != nil {
		t.Fatal(err)
	}
	svc.releaseUserUploadQuota("user-1", day, 49<<20)
	if _, err := svc.reserveUserUploadQuota("user-1", 49<<20); err != nil {
		t.Fatal(err)
	}
}

func TestCommitUserUploadQuotaKeepsDailyUsageWithoutPendingStorage(t *testing.T) {
	svc := newResourceTestService(t)
	reservationID, err := svc.reserveUserUploadQuota("user-1", 49<<20)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().UTC().Format("2006-01-02")
	svc.commitUserUploadQuota("user-1", 49<<20, reservationID)
	_, pending, err := svc.repo.UploadStorageSnapshot("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("pending storage = %d", pending)
	}
	usage, err := svc.repo.DailyUploadBytes("user-1", day)
	if err != nil {
		t.Fatal(err)
	}
	if usage != 49<<20 {
		t.Fatalf("daily usage = %d", usage)
	}
}

func TestReserveUserUploadQuotaAllowsOneCrossingAtCapacity(t *testing.T) {
	svc := newResourceTestService(t)
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := svc.repo.Create(&model.Resource{ID: "resource-1", UserID: "user-1", Status: model.ResourceStatusReady, Size: limit}); err != nil {
		t.Fatal(err)
	}
	reservationID, err := svc.reserveUserUploadQuota("user-1", 1)
	if err != nil {
		t.Fatalf("first upload at capacity should cross once: %v", err)
	}
	if _, err := svc.reserveUserUploadQuota("user-1", 1); err == nil || !strings.Contains(err.Error(), "20GB 上限") {
		t.Fatalf("second upload after crossing reservation error = %v", err)
	}
	svc.releaseUserUploadQuota("user-1", reservationID, 1)
	if _, err := svc.reserveUserUploadQuota("user-1", 1); err != nil {
		t.Fatalf("crossing entitlement not released: %v", err)
	}
}

func TestReserveUserUploadQuotaAllowsExactFit(t *testing.T) {
	svc := newResourceTestService(t)
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := svc.repo.Create(&model.Resource{ID: "resource-1", UserID: "user-1", Status: model.ResourceStatusReady, Size: limit - 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.reserveUserUploadQuota("user-1", 1); err != nil {
		t.Fatalf("exact-fit upload rejected: %v", err)
	}
}

func TestReserveChunkUploadSessionReplayHonorsSessionLimit(t *testing.T) {
	svc := newResourceTestService(t)
	key := normalizedResourceUploadKey([]string{"logical-key"})
	if err := svc.repo.Create(&model.Resource{ID: "ready", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "ready.bin", Size: 7, Kind: "file", MimeType: "text/plain", UploadKey: key}); err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	for i := 0; i < 32; i++ {
		if err := svc.ReserveChunkUploadSession("user", fmt.Sprintf("session-%d", i), 7, expires, 32); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Now().UTC().Format("2006-01-02")
	if err := svc.ReserveChunkUploadSession("user", "replay", 7, expires, 32, "logical-key"); err == nil || !strings.Contains(err.Error(), "上传过多") {
		t.Fatalf("replay ignored session limit: %v", err)
	}
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 32*7 {
		t.Fatalf("daily usage after rejected replay=%d", used)
	}
	if err := svc.ReleaseChunkUploadSession("user", "session-0"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReserveChunkUploadSession("user", "replay", 7, expires, 32, "logical-key"); err != nil {
		t.Fatalf("replay rejected with a free session slot: %v", err)
	}
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 31*7 {
		t.Fatalf("replay charged daily usage=%d", used)
	}
	_, pending, err := svc.repo.UploadStorageSnapshot("user")
	if err != nil || pending != 31*7 {
		t.Fatalf("pending reservations after replay=%d err=%v", pending, err)
	}
}

func TestAccountFileStorageUsageUsesStoredFilePolicy(t *testing.T) {
	svc := newResourceTestService(t)
	if err := svc.repo.Create(&model.Resource{ID: "resource-1", UserID: "user-1", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "ready.png", Size: 3 << 20}); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.Create(&model.Resource{ID: "resource-duplicate", UserID: "user-1", Status: model.ResourceStatusReady, Provider: "", ObjectKey: "ready.png", Size: 3 << 20}); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.Create(&model.Resource{ID: "resource-failed", UserID: "user-1", Status: model.ResourceStatusFailed, Provider: "local", ObjectKey: "failed.png", Size: 7 << 20}); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.Create(&model.Resource{ID: "resource-pending", UserID: "user-1", Status: model.ResourceStatusPending, Provider: "local", ObjectKey: "pending.png", Size: 11 << 20}); err != nil {
		t.Fatal(err)
	}
	usage, err := svc.AccountFileStorageUsage("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if usage.UsedBytes != 3<<20 || usage.TotalBytes != gigabytes(defaultRuntimePolicy().Resource.StoredFileGB) {
		t.Fatalf("AccountFileStorageUsage() = %#v", usage)
	}
}
