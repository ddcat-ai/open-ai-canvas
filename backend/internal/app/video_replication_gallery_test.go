package app

import (
	"testing"

	"yingce/backend/internal/model"
)

// 作品区一次请求返回完整视图：排除策划稿与未出片的草稿，其余按更新时间倒序带上成片与素材。
func TestVideoReplicationGalleryReturnsFullViewsWithoutDrafts(t *testing.T) {
	svc, project, db := videoReplicationAcceptanceProject(t, VideoReplicationParameters{}, 1)
	userID := project.UserID
	if err := svc.repo.UpdateVideoReplicationProject(userID, project.ID, map[string]any{"status": model.VideoReplicationStatusCompleted}); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.CreateVideoReplicationOutput(&model.VideoReplicationOutput{ID: newID(), ProjectID: project.ID, UserID: userID, IdempotencyKey: "gallery-1", Status: "succeeded", ResourceID: "res-output-1"}); err != nil {
		t.Fatal(err)
	}
	draftWithOutput := model.VideoReplicationProject{ID: newID(), UserID: userID, Title: "有成片的草稿", Status: model.VideoReplicationStatusDraft, ParametersJSON: `{}`}
	emptyDraft := model.VideoReplicationProject{ID: newID(), UserID: userID, Title: "空草稿", Status: model.VideoReplicationStatusDraft, ParametersJSON: `{}`}
	viralPlan := model.VideoReplicationProject{ID: newID(), UserID: userID, Title: "策划稿", Status: model.VideoReplicationStatusAnalyzed, ParametersJSON: `{"viral":{"step":"script"}}`}
	otherUser := model.VideoReplicationProject{ID: newID(), UserID: "someone-else", Title: "别人的", Status: model.VideoReplicationStatusCompleted, ParametersJSON: `{}`}
	for _, item := range []*model.VideoReplicationProject{&draftWithOutput, &emptyDraft, &viralPlan, &otherUser} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.repo.CreateVideoReplicationOutput(&model.VideoReplicationOutput{ID: newID(), ProjectID: draftWithOutput.ID, UserID: userID, IdempotencyKey: "gallery-2", Status: "succeeded", ResourceID: "res-output-2"}); err != nil {
		t.Fatal(err)
	}

	views, err := svc.VideoReplicationGallery(userID, 24)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*VideoReplicationProjectView{}
	for _, view := range views {
		got[view.ID] = view
	}
	if len(views) != 2 || got[project.ID] == nil || got[draftWithOutput.ID] == nil {
		t.Fatalf("gallery must contain the submitted project and the draft with an output only, got %d views", len(views))
	}
	main := got[project.ID]
	if len(main.Outputs) != 1 || main.Outputs[0].ResourceID != "res-output-1" {
		t.Fatalf("gallery view must carry outputs: %+v", main.Outputs)
	}
	if len(main.Assets) == 0 {
		t.Fatal("gallery view must carry assets (reference video for the card)")
	}
	if views[0].UpdatedAt.Before(views[1].UpdatedAt) {
		t.Fatal("gallery must be ordered by updated_at desc")
	}
}
