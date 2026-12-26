package repository

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestUpdateUnknownResourceDimensionsWritesCanonicalObject(t *testing.T) {
	r := objectTestRepository(t)
	source := &model.Resource{ID: "legacy-video", UserID: "alice", Provider: "local", Status: model.ResourceStatusReady, ObjectKey: "alice/legacy.mp4", Kind: "video", MimeType: "video/mp4", Size: 10}
	if err := r.CreateResource(source); err != nil {
		t.Fatal(err)
	}
	object, err := r.EnsureResourceObject(source)
	if err != nil {
		t.Fatal(err)
	}
	if object.Width != 0 || object.Height != 0 {
		t.Fatalf("fixture bound known dimensions: %+v", object)
	}
	// 旧版回填仅更新资源行，权威对象仍缺尺寸。
	if err := r.db.Model(source).Updates(map[string]any{"width": 640, "height": 360}).Error; err != nil {
		t.Fatal(err)
	}
	pending, err := r.UnknownDimensionLocalVideoResources("", 10)
	if err != nil || len(pending) != 1 || pending[0].ID != source.ID {
		t.Fatalf("backfill did not select legacy mismatched resource: %+v, %v", pending, err)
	}

	updated, err := r.UpdateUnknownResourceDimensions("alice", source.ID, 768, 1344)
	if err != nil || !updated {
		t.Fatalf("repair bound resource: updated=%v err=%v", updated, err)
	}
	resolved, err := r.ResourceForUser("alice", source.ID)
	if err != nil || resolved.Width != 768 || resolved.Height != 1344 {
		t.Fatalf("resolved resource = %dx%d err=%v", resolved.Width, resolved.Height, err)
	}
	var storedObject model.ResourceObject
	if err := r.db.First(&storedObject, "id = ?", object.ID).Error; err != nil {
		t.Fatal(err)
	}
	if storedObject.Width != 768 || storedObject.Height != 1344 {
		t.Fatalf("canonical object = %dx%d", storedObject.Width, storedObject.Height)
	}
	var storedRow model.Resource
	if err := r.db.First(&storedRow, "id = ?", source.ID).Error; err != nil {
		t.Fatal(err)
	}
	if storedRow.Width != 768 || storedRow.Height != 1344 {
		t.Fatalf("resource row = %dx%d", storedRow.Width, storedRow.Height)
	}

	// 共享同一物理文件的副本读取到补齐后的尺寸。
	clone, err := r.CloneResourceObjectForUser(source, "bob", "legacy-copy")
	if err != nil {
		t.Fatal(err)
	}
	if clone.Width != 768 || clone.Height != 1344 {
		t.Fatalf("clone dimensions = %dx%d", clone.Width, clone.Height)
	}

	// 幂等：已有尺寸的资源不再接受新的探测值。
	if updated, err := r.UpdateUnknownResourceDimensions("alice", source.ID, 100, 100); err != nil || updated {
		t.Fatalf("second repair: updated=%v err=%v", updated, err)
	}
	if err := r.db.First(&storedObject, "id = ?", object.ID).Error; err != nil || storedObject.Width != 768 {
		t.Fatalf("second repair overwrote canonical object: %dx%d err=%v", storedObject.Width, storedObject.Height, err)
	}
}

func TestUpdateUnknownResourceDimensionsRejectsRetiredObject(t *testing.T) {
	for _, status := range []string{resourceObjectStatusMigrated, "deleting"} {
		t.Run(status, func(t *testing.T) {
			r := objectTestRepository(t)
			source := &model.Resource{ID: "retired-" + status, UserID: "alice", Provider: "local", Status: model.ResourceStatusReady, ObjectKey: "alice/retired.mp4", Kind: "video", MimeType: "video/mp4", Size: 10}
			if err := r.CreateResource(source); err != nil {
				t.Fatal(err)
			}
			if _, err := r.EnsureResourceObject(source); err != nil {
				t.Fatal(err)
			}
			if err := r.db.Model(&model.ResourceObject{}).Where("id = ?", source.ObjectID).Update("status", status).Error; err != nil {
				t.Fatal(err)
			}

			updated, err := r.UpdateUnknownResourceDimensions("alice", source.ID, 768, 1344)
			if err != nil || updated {
				t.Fatalf("%s object repaired: updated=%v err=%v", status, updated, err)
			}
			var object model.ResourceObject
			if err := r.db.First(&object, "id = ?", source.ObjectID).Error; err != nil {
				t.Fatal(err)
			}
			if object.Width != 0 || object.Height != 0 {
				t.Fatalf("%s object was overwritten: %dx%d", status, object.Width, object.Height)
			}
			var row model.Resource
			if err := r.db.First(&row, "id = ?", source.ID).Error; err != nil {
				t.Fatal(err)
			}
			if row.Width != 0 || row.Height != 0 {
				t.Fatalf("%s resource row diverged from unavailable object: %dx%d", status, row.Width, row.Height)
			}
		})
	}
}
