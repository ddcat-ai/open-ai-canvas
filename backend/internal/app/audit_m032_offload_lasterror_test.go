package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// 补传任务的 LastError 会持久化到 ResourceOffloadJob 并随后台诊断回传，存储 SDK 的
// 原始错误文本可能带 endpoint、URL 或 IP，落库前必须与计费原因一样脱敏。
func TestAuditM032OffloadLastErrorRedactsStorageEndpoint(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	staged := filepath.Join(t.TempDir(), "staged.png")
	if err := os.WriteFile(staged, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ID: "task-m032", UserID: "user-1", Prompt: "p"}
	res := &model.Resource{ID: "res-m032", UserID: "user-1", Kind: "image", MimeType: "image/png", Size: 4, Provider: "s3", ObjectKey: "bucket-key"}
	cause := errors.New(`Put "https://oss-endpoint-m032.example.com/bucket/obj?X-Amz-Signature=secret": dial tcp 10.20.30.40:443: connect: timeout`)
	if err := svc.fallbackTaskMediaToLocal(task, res, staged, cause); err != nil {
		t.Fatalf("fallbackTaskMediaToLocal failed: %v", err)
	}

	var job model.ResourceOffloadJob
	if err := db.First(&job, "resource_id = ?", res.ID).Error; err != nil {
		t.Fatal(err)
	}
	if job.LastError == "" {
		t.Fatal("LastError is empty, want redacted storage error")
	}
	for _, leaked := range []string{"oss-endpoint-m032.example.com", "10.20.30.40", "X-Amz-Signature"} {
		if strings.Contains(job.LastError, leaked) {
			t.Fatalf("LastError leaked %q: %q", leaked, job.LastError)
		}
	}
	if !strings.Contains(job.LastError, "connect: timeout") {
		t.Fatalf("LastError lost the actionable reason: %q", job.LastError)
	}
}
