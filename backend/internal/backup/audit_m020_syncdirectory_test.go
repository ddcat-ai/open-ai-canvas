package backup

import (
	"path/filepath"
	"runtime"
	"testing"
)

// syncDirectory 是备份发布步骤的落盘确认：Unix 实现必须真实报告失败，
// Windows 实现按平台约定恒返回 nil（无目录 fsync，见 disk_windows.go 注释）。
func TestAuditM020SyncDirectoryReportsMissingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 无目录 fsync，syncDirectory 按平台约定返回 nil")
	}
	directory := t.TempDir()
	if err := syncDirectory(directory); err != nil {
		t.Fatalf("同步已存在的目录失败: %v", err)
	}
	if err := syncDirectory(filepath.Join(directory, "missing")); err == nil {
		t.Fatal("同步不存在的目录应当返回错误，而不是被当成已持久化")
	}
}
