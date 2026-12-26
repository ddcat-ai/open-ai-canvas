package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// TestM026PhysicalDeleteFailureKeepsOutboxObligation 守的是 AGENTS.md 第 4 节与事务 Outbox 的交界：
// 业务记录在事务内随 Outbox 任务一起删除，对象清理义务由 resource_deletion_jobs 承担。
// 因此物理删除失败时任务不得被丢弃：必须保留 PENDING 状态、记录原因、按退避重排，对象留在原位等待人工或下次重试。
func TestM026PhysicalDeleteFailureKeepsOutboxObligation(t *testing.T) {
	svc, db, dataDir := newResourceDeletionTestService(t)
	objectKey := "users/user-1/image/blocked.png"
	// 用目录代替文件：deleteLocalResourceObject 拒绝删除目录，确定性模拟物理删除失败。
	blockedPath := filepath.Join(dataDir, "resources", filepath.FromSlash(objectKey))
	if err := os.MkdirAll(blockedPath, 0o750); err != nil {
		t.Fatal(err)
	}
	res := model.Resource{ID: "res-m026-blocked", UserID: "user-1", Provider: "local", ObjectKey: objectKey, Status: model.ResourceStatusReady}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	job := model.ResourceDeletionJob{
		ID: "del-job-m026", UserID: "user-1", ResourceID: res.ID,
		Provider: "local", ObjectKey: objectKey,
		Status: model.ResourceDeletionStatusPending, NextAttemptAt: time.Now().Add(-time.Minute),
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}

	svc.drainResourceDeletionJobs(1)

	var got model.ResourceDeletionJob
	if err := db.First(&got, "id = ?", job.ID).Error; err != nil {
		t.Fatalf("physical delete failure dropped outbox job: %v", err)
	}
	if got.Status != model.ResourceDeletionStatusPending || got.LastError == "" || got.Attempts < 1 {
		t.Fatalf("outbox job = status %q attempts %d err %q, want pending with attempts >= 1 and reason", got.Status, got.Attempts, got.LastError)
	}
	if !got.NextAttemptAt.After(time.Now()) {
		t.Fatalf("outbox job not rescheduled: next=%v", got.NextAttemptAt)
	}
	// 对象未被确认删除，文件必须留在原位，不能静默丢失为孤儿。
	if _, err := os.Stat(blockedPath); err != nil {
		t.Fatalf("blocked object disappeared: %v", err)
	}
	// worker 只清对象，不替业务层删记录；记录删除完全由事务负责。
	var resCount int64
	if err := db.Model(&model.Resource{}).Where("id = ?", res.ID).Count(&resCount).Error; err != nil {
		t.Fatal(err)
	}
	if resCount != 1 {
		t.Fatalf("deletion worker must not delete resource records itself, resources=%d", resCount)
	}
}
