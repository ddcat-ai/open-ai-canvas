package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// 上传成功后发现资源行已不是这份本地文件时，需要重新读取资源行再决定取消还是重试。
// 读取遇到临时数据库故障（不是记录不存在）不能按“资源已删除”取消补传，
// 否则资源会永久留在本地兜底磁盘上，只能人工处理。
func TestAuditM036OffloadSwitchMissRetriesOnLookupError(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	owner := "worker-m036"
	resource := &model.Resource{ID: "res-m036", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "offload/m036.png", MimeType: "image/png", Size: 4}
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	job := &model.ResourceOffloadJob{
		ID:              "job-m036",
		UserID:          "user-1",
		ResourceID:      resource.ID,
		Size:            4,
		LocalObjectKey:  "offload/m036.png",
		TargetProvider:  "s3",
		TargetBucket:    "bucket",
		TargetObjectKey: "remote/m036.png",
		Status:          model.ResourceOffloadStatusProcessing,
		Attempts:        1,
		LeaseOwner:      owner,
		NextAttemptAt:   time.Now(),
	}
	if err := db.Create(job).Error; err != nil {
		t.Fatal(err)
	}

	// 资源表不可用模拟数据库瞬时故障，Resource 查询返回普通错误而不是记录不存在。
	if err := db.Migrator().DropTable(&model.Resource{}); err != nil {
		t.Fatalf("drop resources table: %v", err)
	}

	svc.handleOffloadSwitchMiss(job, owner)

	var stored model.ResourceOffloadJob
	if err := db.First(&stored, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.ResourceOffloadStatusPending {
		t.Fatalf("status = %q, want pending: a transient lookup error must not cancel the offload", stored.Status)
	}
	if stored.LastErrorCode != "resource_lookup_failed" {
		t.Fatalf("lastErrorCode = %q, want resource_lookup_failed", stored.LastErrorCode)
	}
	if stored.LeaseOwner != "" {
		t.Fatalf("leaseOwner = %q, want released lease", stored.LeaseOwner)
	}
	if !stored.NextAttemptAt.After(time.Now()) {
		t.Fatalf("nextAttemptAt = %v, want a future retry time", stored.NextAttemptAt)
	}
}
