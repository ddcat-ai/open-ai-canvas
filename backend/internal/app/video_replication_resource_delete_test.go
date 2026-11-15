package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestVideoReplicationResourcesBlockAdminDeletion(t *testing.T) {
	svc, db, _, admin := newAdminStorageDeleteTestService(t)
	resource := model.Resource{ID: "replication-admin-resource", UserID: "user-1", Kind: "image", Provider: "local", ObjectKey: "users/user-1/image/reference.png", Status: model.ResourceStatusReady}
	project := model.VideoReplicationProject{ID: "replication-admin-project", UserID: resource.UserID, Title: "商品视频", AnalysisJSON: `{"videos":[{"shots":[{"keyframeResourceId":"replication-admin-resource"}]}]}`}
	for _, item := range []any{&resource, &project} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	result, err := svc.DeleteAdminResources(admin, AdminResourceDeleteRequest{ResourceIDs: []string{resource.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Deleted) != 0 || len(result.Blocked) != 1 || len(result.Blocked[0].References) != 1 || result.Blocked[0].References[0].Kind != repository.VideoReplicationResourceReferenceKind {
		t.Fatalf("admin did not report the owning project: %#v", result)
	}
	if err := svc.repo.DeleteAdminResources([]model.Resource{resource}, nil, []model.AdminAuditEvent{{ID: "audit"}}); !errors.Is(err, repository.ErrAdminResourceStillReferenced) {
		t.Fatalf("admin transaction bypassed reference: %v", err)
	}
}

func TestVideoReplicationPersistentResourcesSurviveAssetDeletion(t *testing.T) {
	for _, purge := range []bool{false, true} {
		for _, kind := range []string{"input", "analysis", "storyboard", "plan", "voice", "run", "run-reference", "output"} {
			name := kind
			if purge {
				name += "-purge"
			}
			t.Run(name, func(t *testing.T) {
				svc, db, _ := newResourceDeletionTestService(t)
				id := "replication-resource"
				resource := model.Resource{ID: id, UserID: "user-1", Provider: "local", ObjectKey: "users/user-1/image/reference.png", Status: model.ResourceStatusReady}
				asset := model.Asset{ID: "library-asset", UserID: "user-1", PayloadJSON: `{"data":{"storageKey":"resource:replication-resource"}}`}
				project := model.VideoReplicationProject{ID: "replication-project", UserID: "user-1", Title: "商品视频"}
				var record any
				switch kind {
				case "input":
					record = &model.VideoReplicationAsset{ID: "input", ProjectID: project.ID, UserID: project.UserID, ResourceID: id}
				case "analysis":
					project.AnalysisJSON = `{"videos":[{"audioResourceId":"replication-resource","shots":[{"keyframeResourceId":"replication-resource"}]}]}`
				case "storyboard":
					project.StoryboardJSON = `{"elements":[{"resourceId":"replication-resource"}]}`
				case "plan":
					project.PlanJSON = `{"instrumentalResourceId":"replication-resource","sourceVoiceResourceId":"replication-resource"}`
				case "voice":
					project.VoiceCastJSON = `{"roles":[{"sampleResourceId":"replication-resource"}]}`
				case "run":
					record = &model.VideoReplicationShotRun{ID: "run", ProjectID: project.ID, UserID: project.UserID, OutputResourceID: id}
				case "run-reference":
					record = &model.VideoReplicationShotRun{ID: "run", ProjectID: project.ID, UserID: project.UserID, ParametersJSON: `{"tailFrameResourceId":"replication-resource","references":[{"resourceId":"replication-resource"}]}`}
				case "output":
					record = &model.VideoReplicationOutput{ID: "output", ProjectID: project.ID, UserID: project.UserID, ResourceID: id}
				}
				for _, item := range []any{&resource, &asset, &project, record} {
					if item != nil {
						if err := db.Create(item).Error; err != nil {
							t.Fatal(err)
						}
					}
				}
				refs, err := svc.repo.VideoReplicationResourceReferences("other-user", []string{id})
				if err != nil || len(refs) != 0 {
					t.Fatalf("owner scope: %#v %v", refs, err)
				}
				refs, err = svc.repo.VideoReplicationResourceReferences("user-1", []string{id})
				if err != nil || len(refs) == 0 {
					t.Fatalf("missing persisted reference: %#v %v", refs, err)
				}
				if purge {
					err = svc.PurgeUserAsset("user-1", asset.ID)
				} else {
					err = svc.DeleteUserAsset("user-1", asset.ID)
				}
				if err != nil {
					t.Fatal(err)
				}
				var count int64
				if err := db.Model(&model.Resource{}).Where("id = ?", id).Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("resource count=%d err=%v", count, err)
				}
				if err := db.Model(&model.ResourceDeletionJob{}).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("deletion jobs=%d err=%v", count, err)
				}
				// The transactional recheck must protect both direct and JSON references,
				// even if the service's earlier cleanup snapshot did not see them.
				if err := svc.repo.DeleteDetachedResources([]model.Resource{resource}, nil); !errors.Is(err, repository.ErrResourceCleanupStillReferenced) {
					t.Fatalf("cleanup bypassed reference: %v", err)
				}
			})
		}
	}
}
