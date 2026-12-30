package repository

import (
	"errors"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestResourceObjectDeletionSerializesNewClaims(t *testing.T) {
	r := objectTestRepository(t)
	source := &model.Resource{ID: "serial", UserID: "alice", Provider: "local", Status: model.ResourceStatusReady, ObjectKey: "serial.png"}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(source); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteResource(source.UserID, source.ID); err != nil {
		t.Fatal(err)
	}
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- r.WithResourceObjectDeletion(source, func(*model.Resource) error { close(entered); <-release; return nil })
	}()
	<-entered
	if _, err := r.CloneResourceObjectForUser(source, "bob", "during-delete"); !errors.Is(err, ErrResourceObjectUnavailable) {
		t.Fatalf("claim while physical deletion executing: %v", err)
	}
	if err := r.PinResourceObject(&model.ResourceObjectPin{ID: "late-pin", ObjectID: source.ObjectID, OwnerID: "bob", ExpiresAt: time.Now().Add(time.Hour)}); !errors.Is(err, ErrResourceObjectUnavailable) {
		t.Fatalf("pin while physical deletion executing: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func objectTestRepository(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "objects.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Resource{}, &model.ResourceObject{}, &model.ResourceObjectPin{}, &model.StorageLocation{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return New(db)
}

func TestBindUntrackedResourceStorageDoesNotOverwriteChangedIdentity(t *testing.T) {
	r := objectTestRepository(t)
	source := &model.Resource{ID: "binding", UserID: "alice", Status: model.ResourceStatusReady, Provider: "aliyun", Bucket: "first", ObjectKey: "file.png"}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	stale := *source
	source.Bucket = "second"
	if err := r.SaveResource(source); err != nil {
		t.Fatal(err)
	}
	bound, err := r.BindUntrackedResourceStorage(&stale, "wrong-location")
	if err != nil || bound.StorageSettingID != "" || bound.Bucket != "second" {
		t.Fatalf("覆盖了已迁移文件：%v", err)
	}
	source.StorageSettingID = "existing"
	if err := r.SaveResource(source); err != nil {
		t.Fatal(err)
	}
	bound, err = r.BindUntrackedResourceStorage(bound, "new-location")
	if err != nil || bound.StorageSettingID != "existing" {
		t.Fatalf("覆盖了已有位置：%v", err)
	}
}

func TestResourceObjectCloneAndDeletionProtection(t *testing.T) {
	r := objectTestRepository(t)
	source := &model.Resource{ID: "source", UserID: "alice", Provider: "local", ObjectKey: "users/alice/image.png", Status: model.ResourceStatusReady, Size: 42, Kind: "image"}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	object, err := r.EnsureResourceObject(source)
	if err != nil {
		t.Fatal(err)
	}
	clone, err := r.CloneResourceObjectForUser(source, "bob", "copy")
	if err != nil {
		t.Fatal(err)
	}
	if clone.ObjectID != object.ID || clone.UserID != "bob" {
		t.Fatalf("invalid clone: %+v", clone)
	}
	if err := r.DeleteResource("alice", source.ID); err != nil {
		t.Fatal(err)
	}
	called := false
	err = r.WithResourceObjectDeletion(source, func(*model.Resource) error { called = true; return nil })
	if err != nil || called {
		t.Fatalf("live clone deleted: called=%v err=%v", called, err)
	}
	if _, err := r.CloneResourceObjectForUser(clone, "bob", "copy2"); err != nil {
		t.Fatal(err)
	}
	size, err := r.UserStoredFileBytes("bob")
	if err != nil || size != 42 {
		t.Fatalf("size=%d err=%v", size, err)
	}
	if err := r.db.Where("user_id = ?", "bob").Delete(&model.Resource{}).Error; err != nil {
		t.Fatal(err)
	}
	pin := &model.ResourceObjectPin{ID: "export", ObjectID: object.ID, OwnerID: "alice", ExpiresAt: time.Now().Add(time.Hour)}
	if err := r.PinResourceObject(pin); err != nil {
		t.Fatal(err)
	}
	if bytes, err := r.UserStoredFileBytes("alice"); err != nil || bytes != 42 {
		t.Fatalf("held quota bytes=%d err=%v", bytes, err)
	}
	if stats, err := r.ResourceStorageSummary(); err != nil || stats.PhysicalBytes != 42 || stats.ResourceCount != 0 {
		t.Fatalf("held physical bytes=%+v err=%v", stats, err)
	}
	if err := r.WithResourceObjectDeletion(source, func(*model.Resource) error { called = true; return nil }); !errors.Is(err, ErrResourceObjectRetained) || called {
		t.Fatalf("pin lost: %v", err)
	}
	if err := r.ReleaseResourceObjectPins("alice", []string{"export"}); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("storage unavailable")
	if err := r.WithResourceObjectDeletion(source, func(*model.Resource) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := r.CloneResourceObjectForUser(source, "bob", "retry"); !errors.Is(err, ErrResourceObjectUnavailable) {
		t.Fatalf("partially deleted object must reject new references: %v", err)
	}
	if err := r.WithResourceObjectDeletion(source, func(*model.Resource) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("last ref not reclaimed: %v", err)
	}
	if _, err := r.CloneResourceObjectForUser(source, "bob", "late"); err == nil {
		t.Fatal("deleted object accepted clone")
	}
}

func TestResourceObjectRejectsPersonalOSS(t *testing.T) {
	r := objectTestRepository(t)
	if err := r.CreateStorageLocation(&model.StorageLocation{ID: "personal", Scope: "user", OwnerID: "alice", Provider: "s3", LocationDigest: "personal"}); err != nil {
		t.Fatal(err)
	}
	resource := &model.Resource{ID: "private", UserID: "alice", Status: model.ResourceStatusReady, Provider: "s3", StorageSettingID: "personal", ObjectKey: "key"}
	if err := r.CreateResource(resource); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(resource); !errors.Is(err, ErrResourceObjectNotTransferable) {
		t.Fatalf("personal OSS accepted: %v", err)
	}
}

func TestResourceObjectDistinguishesUnknownStorageAndReadFailure(t *testing.T) {
	r := objectTestRepository(t)
	for _, setting := range []string{"", "missing-location"} {
		resource := &model.Resource{ID: "unknown-" + setting, UserID: "alice", Status: model.ResourceStatusReady, Provider: "s3", StorageSettingID: setting, ObjectKey: "key"}
		if err := r.CreateResource(resource); err != nil {
			t.Fatal(err)
		}
		if _, err := r.EnsureResourceObject(resource); !errors.Is(err, ErrResourceObjectStorageUnknown) {
			t.Fatalf("归属不明被误判：%v", err)
		}
	}
	failure := errors.New("storage database failed")
	if err := r.db.Callback().Query().Before("gorm:query").Register("test:storage-read-failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "storage_locations" {
			tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.db.Callback().Query().Remove("test:storage-read-failure") })
	resource, err := r.ResourceForUser("alice", "unknown-missing-location")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(resource); !errors.Is(err, failure) {
		t.Fatalf("数据库错误被吞掉：%v", err)
	}
}

func TestResourceObjectSharesDerivedFilesAndTranscodeClaim(t *testing.T) {
	r := objectTestRepository(t)
	source := &model.Resource{ID: "video", UserID: "alice", Provider: "local", Status: model.ResourceStatusReady, ObjectKey: "video.mp4", Kind: "video"}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(source); err != nil {
		t.Fatal(err)
	}
	clone, err := r.CloneResourceObjectForUser(source, "bob", "video-copy")
	if err != nil {
		t.Fatal(err)
	}
	if claimed, err := r.ClaimPlaybackTranscode(clone.ID); err != nil || !claimed {
		t.Fatalf("first claim=%v err=%v", claimed, err)
	}
	if claimed, err := r.ClaimPlaybackTranscode(source.ID); err != nil || claimed {
		t.Fatalf("duplicate transcode claim=%v err=%v", claimed, err)
	}
	clone.PlaybackStatus = model.PlaybackStatusReady
	clone.PlaybackObjectKey = "video-copy.mp4"
	if err := r.SaveResourcePlayback(clone); err != nil {
		t.Fatal(err)
	}
	if _, err := r.UpdateResourceThumbnail(clone, map[string]any{"thumbnail_status": model.ThumbnailStatusReady, "thumbnail_size": int64(9)}); err != nil {
		t.Fatal(err)
	}
	resolved, err := r.ResourceForUser("alice", source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.PlaybackObjectKey != clone.PlaybackObjectKey || resolved.ThumbnailStatus != model.ThumbnailStatusReady || resolved.UserID != "alice" || resolved.ID != source.ID {
		t.Fatalf("derived files not shared: %+v", resolved)
	}
}

func TestResourceDerivedWritesPreserveConcurrentUpdates(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(fmt.Sprintf("shared=%v", shared), func(t *testing.T) {
			r := objectTestRepository(t)
			source := &model.Resource{ID: "video", UserID: "alice", Provider: "local", Status: model.ResourceStatusReady, ObjectKey: "video.mp4", Kind: "video"}
			if err := r.CreateResource(source); err != nil {
				t.Fatal(err)
			}
			if shared {
				if _, err := r.EnsureResourceObject(source); err != nil {
					t.Fatal(err)
				}
				if _, err := r.CloneResourceObjectForUser(source, "bob", "copy"); err != nil {
					t.Fatal(err)
				}
			}
			stale := *source
			if updated, err := r.UpdateResourceThumbnail(source, map[string]any{"thumbnail_status": model.ThumbnailStatusReady, "thumbnail_mime_type": "image/jpeg", "thumbnail_size": int64(123), "thumbnail_width": 160, "thumbnail_height": 90}); err != nil || !updated {
				t.Fatalf("thumbnail=%v %v", updated, err)
			}
			stale.PlaybackStatus, stale.PlaybackObjectKey = model.PlaybackStatusReady, "playback.mp4"
			if err := r.SaveResourcePlayback(&stale); err != nil {
				t.Fatal(err)
			}
			// 旧缩略图任务再次提交时不能擦掉刚保存的播放结果。
			if _, err := r.UpdateResourceThumbnail(source, map[string]any{"thumbnail_status": model.ThumbnailStatusReady}); err != nil {
				t.Fatal(err)
			}
			if shared {
				// 普通元数据保存也不能把两个派生状态回退到旧快照。
				if err := r.SaveResource(source); err != nil {
					t.Fatal(err)
				}
			}
			ids := []string{source.ID}
			if shared {
				ids = append(ids, "copy")
			}
			for _, id := range ids {
				got, err := r.Resource(id)
				if err != nil {
					t.Fatal(err)
				}
				if got.PlaybackStatus != model.PlaybackStatusReady || got.PlaybackObjectKey != "playback.mp4" || got.ThumbnailStatus != model.ThumbnailStatusReady || got.ThumbnailSize != 123 || got.ThumbnailWidth != 160 || got.ThumbnailHeight != 90 {
					t.Fatalf("交错更新丢失：%+v", got)
				}
			}
		})
	}
}

func TestResourceObjectWaitsForExistingOffload(t *testing.T) {
	r := objectTestRepository(t)
	if err := r.db.AutoMigrate(&model.ResourceOffloadJob{}); err != nil {
		t.Fatal(err)
	}
	source := &model.Resource{ID: "fallback", UserID: "alice", Provider: "local", ObjectKey: "fallback.png", Status: model.ResourceStatusReady}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	location := &model.StorageLocation{ID: "platform", Scope: "platform", Provider: "s3", LocationDigest: "platform"}
	if err := r.CreateStorageLocation(location); err != nil {
		t.Fatal(err)
	}
	job := &model.ResourceOffloadJob{ID: "offload", ResourceID: source.ID, UserID: source.UserID, LocalObjectKey: source.ObjectKey, TargetProvider: "s3", TargetEndpoint: "https://example.com", TargetBucket: "bucket", TargetStorageSettingID: location.ID, TargetObjectKey: "uploaded.png", Status: model.ResourceOffloadStatusPending}
	if err := r.UpsertResourceOffloadJob(job); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(source); !errors.Is(err, ErrResourceObjectOffloadPending) {
		t.Fatalf("pending offload objectified: %v", err)
	}
	if switched, err := r.SwitchResourceToObjectStorage(job, "etag"); err != nil || !switched {
		t.Fatalf("existing offload blocked: switched=%v err=%v", switched, err)
	}
	ready, err := r.Resource(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(ready); err != nil {
		t.Fatalf("completed offload cannot objectify: %v", err)
	}
	if referenced, err := r.LocalObjectReferenced(source.ObjectKey); err != nil || referenced {
		t.Fatalf("old local fallback cannot be cleaned: %v %v", referenced, err)
	}
}

func TestResourceObjectPlaybackScanUsesAuthoritativeState(t *testing.T) {
	r := objectTestRepository(t)
	source := &model.Resource{ID: "transcoding", UserID: "alice", Provider: "local", ObjectKey: "video.mp4", Kind: "video", Status: model.ResourceStatusReady, PlaybackStatus: model.PlaybackStatusProcessing}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureResourceObject(source); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CloneResourceObjectForUser(source, "bob", "copy"); err != nil {
		t.Fatal(err)
	}
	source.PlaybackStatus = model.PlaybackStatusReady
	source.PlaybackObjectKey = "transcoding.mp4"
	if err := r.SaveResourcePlayback(source); err != nil {
		t.Fatal(err)
	}
	if err := r.ResetStuckPlaybackTranscodes(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PlaybackPendingVideos(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("已完成对象重新进入启动回填：%#v", pending)
	}

	// 源行可比对象更早完成；扫描仍须按对象状态返回可处理的投影。
	if err := r.db.Model(&model.ResourceObject{}).Where("id = ?", source.ObjectID).Update("playback_status", model.PlaybackStatusNone).Error; err != nil {
		t.Fatal(err)
	}
	legacy, err := r.PlaybackNoneVideos(20)
	if err != nil || len(legacy) != 2 {
		t.Fatalf("对象 none 状态未进入补判定：%#v %v", legacy, err)
	}
	for _, resource := range legacy {
		if resource.PlaybackStatus != model.PlaybackStatusNone || resource.PlaybackObjectKey != source.PlaybackObjectKey {
			t.Fatalf("扫描返回过期资源状态：%#v", resource)
		}
	}
	if err := r.db.Model(&model.ResourceObject{}).Where("id = ?", source.ObjectID).Update("playback_status", model.PlaybackStatusProcessing).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.ResetStuckPlaybackTranscodes(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	pending, err = r.PlaybackPendingVideos(20)
	if err != nil || len(pending) != 2 {
		t.Fatalf("未完成对象不能重启恢复：%#v %v", pending, err)
	}
	for _, resource := range pending {
		if resource.PlaybackStatus != "" {
			t.Fatalf("回填投影仍保留旧状态：%#v", resource)
		}
	}
}

func TestResetStuckPlaybackTranscodesLeavesFreshProcessingForOtherInstances(t *testing.T) {
	r := objectTestRepository(t)
	fresh := &model.Resource{ID: "fresh-processing", UserID: "alice", Provider: "local", ObjectKey: "fresh.mp4", Kind: "video", Status: model.ResourceStatusReady, PlaybackStatus: model.PlaybackStatusProcessing}
	if err := r.CreateResource(fresh); err != nil {
		t.Fatal(err)
	}
	if err := r.ResetStuckPlaybackTranscodes(time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	stored, err := r.Resource(fresh.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PlaybackStatus != model.PlaybackStatusProcessing {
		t.Fatalf("fresh processing row was reset by another instance: %q", stored.PlaybackStatus)
	}
}

func TestResourceObjectPlaybackScanBatchesObjectQueries(t *testing.T) {
	for _, status := range []string{"", model.PlaybackStatusNone} {
		for _, count := range []int{0, 1, 2, 100} {
			t.Run(fmt.Sprintf("status=%s/count=%d", status, count), func(t *testing.T) {
				r := objectTestRepository(t)
				objects := []model.ResourceObject{
					{ID: "object-a", ResourceID: "origin-a", Status: "ready", Provider: "local", ObjectKey: "a.mp4", Kind: "video", PlaybackStatus: status, PlaybackObjectKey: "a-playback.mp4"},
					{ID: "object-b", ResourceID: "origin-b", Status: "ready", Provider: "local", ObjectKey: "b.mp4", Kind: "video", PlaybackStatus: status, PlaybackObjectKey: "b-playback.mp4"},
				}
				if err := r.db.Create(&objects).Error; err != nil {
					t.Fatal(err)
				}
				var resources []model.Resource
				for index := 0; index < count; index++ {
					uploadKey := fmt.Sprintf("upload-%03d", index)
					resource := model.Resource{ID: fmt.Sprintf("copy-%03d", index), UserID: fmt.Sprintf("user-%03d", index), UploadKey: &uploadKey, Provider: "local", ObjectKey: "stale.mp4", Kind: "video", Status: model.ResourceStatusReady, ObjectID: objects[index%2].ID, PlaybackStatus: model.PlaybackStatusProcessing}
					if index == count-1 {
						resource.ObjectID, resource.ObjectKey, resource.PlaybackStatus = "", "legacy.mp4", status
					}
					resources = append(resources, resource)
				}
				if len(resources) > 0 {
					if err := r.db.Create(&resources).Error; err != nil {
						t.Fatal(err)
					}
				}
				resourceQueries, objectQueries := 0, 0
				if err := r.db.Callback().Query().After("gorm:query").Register("test:count-playback-scan", func(tx *gorm.DB) {
					if tx.Statement.Table == "resources" {
						resourceQueries++
					}
					if tx.Statement.Table == "resource_objects" {
						objectQueries++
					}
				}); err != nil {
					t.Fatal(err)
				}
				got, err := r.localVideosWithPlaybackStatus(status, 100)
				if err != nil || len(got) != count {
					t.Fatalf("批量扫描结果错误：len=%d err=%v", len(got), err)
				}
				wantObjectQueries := 0
				if count > 1 {
					wantObjectQueries = 1
				}
				if resourceQueries != 1 || objectQueries != wantObjectQueries {
					t.Fatalf("扫描查询次数随资源数增长：资源查询=%d 对象查询=%d", resourceQueries, objectQueries)
				}
				for index, resource := range got {
					original := resources[index]
					if resource.ID != original.ID || resource.UserID != original.UserID || resource.UploadKey == nil || *resource.UploadKey != *original.UploadKey || !resource.CreatedAt.Equal(original.CreatedAt) || !resource.UpdatedAt.Equal(original.UpdatedAt) || resource.PlaybackStatus != status {
						t.Fatalf("批量投影改变资源业务身份或返回旧状态：%#v", resource)
					}
					if original.ObjectID != "" && (resource.ObjectKey != objects[index%2].ObjectKey || resource.PlaybackObjectKey != objects[index%2].PlaybackObjectKey) {
						t.Fatalf("共享对象未覆盖物理位置和播放副本：%#v", resource)
					}
				}
			})
		}
	}
}

func TestResourceObjectPlaybackScanRejectsObjectChangedAfterSelection(t *testing.T) {
	for _, remove := range []bool{false, true} {
		t.Run(fmt.Sprintf("remove=%t", remove), func(t *testing.T) {
			r := objectTestRepository(t)
			source := &model.Resource{ID: "race-source", UserID: "alice", Provider: "local", ObjectKey: "race.mp4", Kind: "video", Status: model.ResourceStatusReady}
			if err := r.CreateResource(source); err != nil {
				t.Fatal(err)
			}
			if _, err := r.EnsureResourceObject(source); err != nil {
				t.Fatal(err)
			}
			if err := r.db.Callback().Query().After("gorm:query").Register("test:change-object-after-selection", func(tx *gorm.DB) {
				if tx.Statement.Table != "resources" {
					return
				}
				var err error
				if remove {
					err = r.db.Delete(&model.ResourceObject{}, "id = ?", source.ObjectID).Error
				} else {
					err = r.db.Model(&model.ResourceObject{}).Where("id = ?", source.ObjectID).Update("status", "deleting").Error
				}
				if err != nil {
					t.Error(err)
				}
			}); err != nil {
				t.Fatal(err)
			}
			got, err := r.PlaybackPendingVideos(20)
			want := ErrResourceObjectUnavailable
			if remove {
				want = gorm.ErrRecordNotFound
			}
			if got != nil || !errors.Is(err, want) {
				t.Fatalf("对象失效后仍返回可用资源：%#v err=%v", got, err)
			}
		})
	}
}

func TestRemotePlaybackCandidatesWithResourceObjects(t *testing.T) {
	r := objectTestRepository(t)
	obj := &model.ResourceObject{
		ID: "obj-remote-vid", Provider: "s3", Bucket: "yingpix",
		ObjectKey: "yingpix/users/u1/video/big.mp4", MimeType: "video/mp4",
		Size: 20 << 20, Status: "ready", PlaybackStatus: model.PlaybackStatusNone,
	}
	if err := r.db.Create(obj).Error; err != nil {
		t.Fatal(err)
	}
	res := &model.Resource{
		ID: "res-remote-vid", UserID: "u1", ObjectID: obj.ID, Kind: "video",
		Status: model.ResourceStatusReady, Provider: "s3", Bucket: "yingpix",
		ObjectKey: obj.ObjectKey, MimeType: "video/mp4", Size: 20 << 20,
		PlaybackStatus: model.PlaybackStatusNone,
	}
	if err := r.db.Create(res).Error; err != nil {
		t.Fatal(err)
	}
	got, err := r.RemotePlaybackCandidates(4<<20, 10)
	if err != nil {
		t.Fatalf("RemotePlaybackCandidates() error = %v", err)
	}
	if len(got) != 1 || got[0].ID != res.ID {
		t.Fatalf("RemotePlaybackCandidates() = %#v, want [%s]", got, res.ID)
	}
}
