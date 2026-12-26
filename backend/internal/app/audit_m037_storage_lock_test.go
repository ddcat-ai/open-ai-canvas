package app

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 守 go-resource-media-01-012：闲置资源清理的用户引用快照会读取该用户全部画布、
// 素材、创作会话与任务日志，这段扫描必须在全局 storageMu 之外完成，否则每小时的扫描
// 会让全站上传配额与素材删除排队等待。这里把快照里的画布 payload 查询拖慢，
// 再在这个窗口内尝试获取 storageMu：拿不到就说明重扫描又回到了锁内。
func TestDetachedResourceCleanupScansReferencesOutsideStorageMu(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	old := time.Now().Add(-48 * time.Hour)
	resource := model.Resource{
		ID: "resource-lock-scope", UserID: "user-lock-scope", Status: model.ResourceStatusReady,
		Provider: "unsupported-test-provider", ObjectKey: "users/user-lock-scope/image/lock.png",
		CreatedAt: old, UpdatedAt: old,
	}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	// 一张画布让引用快照真的去读画布 payload。
	canvas := model.CanvasProject{ID: "canvas-lock-scope", UserID: resource.UserID, Title: "画布", PayloadJSON: `{"nodes":[]}`}
	if err := db.Create(&canvas).Error; err != nil {
		t.Fatal(err)
	}

	var slowScan atomic.Bool
	scanStarted := make(chan struct{})
	var once sync.Once
	err := db.Callback().Query().Before("gorm:query").Register("audit_m037_slow_canvas_scan", func(tx *gorm.DB) {
		if !slowScan.Load() || !strings.Contains(tx.Statement.Table, "canvas_projects") {
			return
		}
		once.Do(func() {
			close(scanStarted)
			time.Sleep(300 * time.Millisecond)
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	lockFree := make(chan bool, 1)
	go func() {
		select {
		case <-scanStarted:
		case <-time.After(10 * time.Second):
			lockFree <- false
			return
		}
		deadline := time.Now().Add(200 * time.Millisecond)
		for time.Now().Before(deadline) {
			if svc.storageMu.TryLock() {
				svc.storageMu.Unlock()
				lockFree <- true
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		lockFree <- false
	}()

	slowScan.Store(true)
	cleanupErr := svc.cleanupDetachedUserResources(resource.UserID, []model.Resource{resource})
	slowScan.Store(false)
	if cleanupErr != nil {
		t.Fatalf("cleanupDetachedUserResources() error = %v", cleanupErr)
	}

	if free := <-lockFree; !free {
		t.Fatal("storageMu was held while scanning user reference documents; move the heavy scan outside the global lock")
	}
	var remaining int64
	if err := db.Model(&model.Resource{}).Where("id = ?", resource.ID).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("detached resource was not removed: count=%d", remaining)
	}
}
