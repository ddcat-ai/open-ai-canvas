package app

import (
	"bytes"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestChunkQuotaRejectsSingleFileLimit(t *testing.T) {
	svc := newResourceTestService(t)
	if _, err := svc.reserveChunkedUploadQuota("user-1", megabytes(defaultRuntimePolicy().Resource.ResourceUploadMB)); err == nil {
		t.Fatal("chunked upload accepted a file at the exclusive single-file limit")
	}
}

func TestChunkQuotaReservedUploadConsumesOnce(t *testing.T) {
	svc := newResourceTestService(t)
	if err := svc.ReserveChunkUploadSession("user", "session", 7, time.Now().Add(time.Hour), 32); err != nil {
		t.Fatal(err)
	}
	day := time.Now().UTC().Format("2006-01-02")
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 7 {
		t.Fatalf("quota before receiving bytes=%d", used)
	}
	resource, err := svc.UploadReservedResourceFile("user", "session", "test.txt", 7, "file", 0, 0, 0, bytes.NewReader([]byte("payload")), "logical-key")
	if err != nil {
		t.Fatal(err)
	}
	if resource.Size != 7 {
		t.Fatalf("size=%d", resource.Size)
	}
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 7 {
		t.Fatalf("quota after completion=%d", used)
	}
	if err := svc.ReserveChunkUploadSession("user", "retry", 7, time.Now().Add(time.Hour), 32); err != nil {
		t.Fatal(err)
	}
	reused, err := svc.UploadReservedResourceFile("user", "retry", "test.txt", 7, "file", 0, 0, 0, bytes.NewReader([]byte("payload")), "logical-key")
	if err != nil || reused.ID != resource.ID {
		t.Fatalf("retry=%v err=%v", reused, err)
	}
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 7 {
		t.Fatalf("quota after replay=%d", used)
	}
}

func TestChunkQuotaFailedCompletionReleases(t *testing.T) {
	svc := newResourceTestService(t)
	if err := svc.ReserveChunkUploadSession("user", "failed", 7, time.Now().Add(time.Hour), 32); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UploadReservedResourceFile("user", "failed", "test.txt", 7, "file", 0, 0, 0, nil); err == nil {
		t.Fatal("nil file accepted")
	}
	if used, _ := svc.repo.DailyUploadBytes("user", time.Now().UTC().Format("2006-01-02")); used != 0 {
		t.Fatalf("failed upload retained quota=%d", used)
	}
}

func TestChunkFailureRetryReusesAdmittedReservation(t *testing.T) {
	svc := newResourceTestService(t)
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	payload := testPNG(t, 4, 4)
	size := int64(len(payload))
	if err := svc.repo.Create(&model.Resource{ID: "seed", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "seed", Size: limit - size - 1}); err != nil {
		t.Fatal(err)
	}
	key := normalizedResourceUploadKey([]string{"logical-key"})
	failed := model.Resource{ID: "failed", UserID: "user", Kind: "image", Status: model.ResourceStatusFailed, Provider: "local", ObjectKey: "users/user/failed.png", MimeType: "image/png", Size: size, UploadKey: key}
	if err := svc.repo.Create(&failed); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReserveChunkUploadSession("user", "session", size, time.Now().Add(time.Hour), 32); err != nil {
		t.Fatal(err)
	}
	// 另一个上传在账号接近容量时取得唯一的跨线资格。若失败重试先释放原预留
	// 再重新申请，这一步之后的新申请会被跨线资格挡住。
	if err := svc.repo.ReserveUploadSession(&model.UploadReservation{ID: "competing", UserID: "user", Size: 2, ExpiresAt: time.Now().Add(time.Hour)}, megabytes(defaultRuntimePolicy().Resource.DailyUploadMB), limit, 32); err != nil {
		t.Fatal(err)
	}
	resource, err := svc.UploadReservedResourceFile("user", "session", "retry.png", size, "image", 4, 4, 0, bytes.NewReader(payload), "logical-key")
	if err != nil {
		t.Fatalf("chunk retry lost its admitted reservation: %v", err)
	}
	if resource.ID != failed.ID || resource.Status != model.ResourceStatusReady {
		t.Fatalf("retried resource = %+v", resource)
	}
	day := time.Now().UTC().Format("2006-01-02")
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != size+2 {
		t.Fatalf("daily usage after retry=%d want=%d", used, size+2)
	}
	_, pending, err := svc.repo.UploadStorageSnapshot("user")
	if err != nil || pending != 2 {
		t.Fatalf("pending reservations after retry=%d err=%v", pending, err)
	}
}

func TestChunkQuotaReplayAfterCrossingDoesNotConsumeAnotherEntitlement(t *testing.T) {
	svc := newResourceTestService(t)
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	if err := svc.repo.Create(&model.Resource{ID: "seed", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "seed", Size: limit}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReserveChunkUploadSession("user", "first", 7, time.Now().Add(time.Hour), 32); err != nil {
		t.Fatalf("current upload should cross once: %v", err)
	}
	first, err := svc.UploadReservedResourceFile("user", "first", "test.txt", 7, "file", 0, 0, 0, bytes.NewReader([]byte("payload")), "logical-key")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().UTC().Format("2006-01-02")
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 7 {
		t.Fatalf("daily usage after crossing=%d", used)
	}
	if err := svc.ReserveChunkUploadSession("user", "replay", 7, time.Now().Add(time.Hour), 32, "logical-key"); err != nil {
		t.Fatalf("replay reservation rejected after crossing: %v", err)
	}
	replayed, err := svc.UploadReservedResourceFile("user", "replay", "test.txt", 7, "file", 0, 0, 0, bytes.NewReader([]byte("payload")), "logical-key")
	if err != nil || replayed.ID != first.ID {
		t.Fatalf("replay=%v err=%v", replayed, err)
	}
	if used, _ := svc.repo.DailyUploadBytes("user", day); used != 7 {
		t.Fatalf("replay charged daily usage=%d", used)
	}
	if err := svc.ReserveChunkUploadSession("user", "new", 7, time.Now().Add(time.Hour), 32, "new-key"); err == nil {
		t.Fatal("new upload accepted after capacity was crossed")
	}
	_, pending, err := svc.repo.UploadStorageSnapshot("user")
	if err != nil || pending != 0 {
		t.Fatalf("pending reservations after replay=%d err=%v", pending, err)
	}
}
