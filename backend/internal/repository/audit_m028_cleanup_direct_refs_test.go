package repository

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

// A cleanup candidate can acquire a direct reference after the service snapshot
// but before DeleteDetachedResources opens its transaction. The in-transaction
// recheck must reject the row and leave both the resource and the deletion
// outbox untouched.
func TestAuditM028DetachedCleanupRechecksDirectReferencesAfterSnapshot(t *testing.T) {
	repo, db := newWP06Repository(t)
	const userID = "m028-user"

	cases := []struct {
		name   string
		attach func(t *testing.T, resourceID string)
	}{
		{
			name: "project cover",
			attach: func(t *testing.T, resourceID string) {
				t.Helper()
				if err := db.Create(&model.Project{ID: "m028-project", UserID: userID, Name: "封面项目", CoverResourceID: resourceID}).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "workbench tool icon",
			attach: func(t *testing.T, resourceID string) {
				t.Helper()
				if err := db.Create(&model.WorkbenchTool{ID: "m028-tool-icon", Name: "图标工具", IconResourceID: resourceID, Enabled: true}).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "workbench tool cover",
			attach: func(t *testing.T, resourceID string) {
				t.Helper()
				if err := db.Create(&model.WorkbenchTool{ID: "m028-tool-cover", Name: "封面工具", CoverResourceID: resourceID, Enabled: true}).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resourceID := "m028-" + tc.name
			if err := db.Create(&model.Resource{ID: resourceID, UserID: userID, Provider: "local", ObjectKey: resourceID + ".png", Status: model.ResourceStatusReady}).Error; err != nil {
				t.Fatal(err)
			}
			snapshot, err := repo.ResourceReferenceSnapshot(userID, "", []string{resourceID})
			if err != nil {
				t.Fatal(err)
			}
			for _, reference := range snapshot.Direct {
				if reference.ResourceID == resourceID {
					t.Fatalf("snapshot unexpectedly saw a reference before it was attached: %+v", reference)
				}
			}

			tc.attach(t, resourceID)

			job := model.ResourceDeletionJob{
				ID: "m028-job-" + tc.name, UserID: userID, ResourceID: resourceID,
				Provider: "local", ObjectKey: resourceID + ".png", Status: model.ResourceDeletionStatusPending,
			}
			resource := model.Resource{ID: resourceID, UserID: userID, Provider: "local", ObjectKey: resourceID + ".png"}
			err = repo.DeleteDetachedResources([]model.Resource{resource}, []model.ResourceDeletionJob{job})
			if !errors.Is(err, ErrResourceCleanupStillReferenced) {
				t.Fatalf("DeleteDetachedResources err = %v, want ErrResourceCleanupStillReferenced", err)
			}
			var resourceCount, jobCount int64
			if err := db.Model(&model.Resource{}).Where("id = ?", resourceID).Count(&resourceCount).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.ResourceDeletionJob{}).Where("resource_id = ?", resourceID).Count(&jobCount).Error; err != nil {
				t.Fatal(err)
			}
			if resourceCount != 1 || jobCount != 0 {
				t.Fatalf("rejected cleanup changed state: resources=%d deletionJobs=%d, want 1 and 0", resourceCount, jobCount)
			}
		})
	}
}

func TestAuditM028DetachedCleanupRechecksAppearanceSettingAfterSnapshot(t *testing.T) {
	repo, db := newWP06Repository(t)
	const userID = "m028-appearance-user"
	setting := model.SystemSetting{
		Key:       "appearance",
		ValueJSON: `{"logoResourceId":"m028-logo","canvas":{"live2DResourceId":"m028-live2d"},"updates":{"releases":[{"blocks":[{"resourceId":"m028-update"}]}]}}`,
	}
	if err := db.Create(&setting).Error; err != nil {
		t.Fatal(err)
	}
	ids := []string{"m028-logo", "m028-live2d", "m028-update", "m028-unrelated"}
	for _, id := range ids {
		if err := db.Create(&model.Resource{ID: id, UserID: userID, Provider: "local", ObjectKey: id + ".png", Status: model.ResourceStatusReady}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids[:3] {
		resource := model.Resource{ID: id, UserID: userID, Provider: "local", ObjectKey: id + ".png"}
		if err := repo.DeleteDetachedResources([]model.Resource{resource}, nil); !errors.Is(err, ErrResourceCleanupStillReferenced) {
			t.Fatalf("DeleteDetachedResources(%s) err = %v, want ErrResourceCleanupStillReferenced", id, err)
		}
		var count int64
		if err := db.Model(&model.Resource{}).Where("id = ?", id).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("resource %s was deleted despite appearance reference", id)
		}
	}
	unrelated := model.Resource{ID: "m028-unrelated", UserID: userID, Provider: "local", ObjectKey: "m028-unrelated.png"}
	if err := repo.DeleteDetachedResources([]model.Resource{unrelated}, nil); err != nil {
		t.Fatalf("unreferenced resource should be deletable: %v", err)
	}
}
