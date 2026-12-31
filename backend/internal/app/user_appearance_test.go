package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestUserAppearanceBackgroundAttachmentAndRelease(t *testing.T) {
	svc, db, _, actor := newAppearanceTestService(t)
	other := &model.User{ID: "other", Username: "other", Status: model.UserStatusActive, Role: model.UserRoleUser}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	video := model.Resource{ID: "video", UserID: actor.ID, Status: model.ResourceStatusReady, Kind: "video", MimeType: "video/mp4", Size: userBackgroundMaxBytes}
	if err := db.Create(&video).Error; err != nil {
		t.Fatal(err)
	}
	dim, color, preset := true, "#AB12CD", "2"
	if _, err := svc.PatchUserAppearance(other, UserAppearancePatch{BackgroundResourceID: &video.ID}); err == nil {
		t.Fatal("another account attached private media")
	}
	view, err := svc.PatchUserAppearance(actor, UserAppearancePatch{BackgroundColor: &color, DarkBackgroundResourceID: &video.ID, NightBackgroundDimmed: &dim})
	if err != nil || view.BackgroundColor != "#ab12cd" || !view.NightBackgroundDimmed || view.DarkBackgroundMediaType != "video/mp4" || view.DarkBackgroundResourceID != video.ID {
		t.Fatalf("save: %+v %v", view, err)
	}
	refs, err := svc.repo.ResourceReferenceSnapshot(actor.ID, "", []string{video.ID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ref := range refs.Direct {
		if ref.Kind == "个人外观" && ref.ResourceID == video.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing appearance reference: %+v", refs.Direct)
	}
	if err := svc.repo.DeleteDetachedResources([]model.Resource{video}, nil); !errors.Is(err, repository.ErrResourceCleanupStillReferenced) {
		t.Fatalf("deleted attached resource: %v", err)
	}
	if _, err := svc.PatchUserAppearance(actor, UserAppearancePatch{DarkBackgroundResourceID: &video.ID, DarkBackgroundPresetID: &preset}); err == nil {
		t.Fatal("conflicting selections saved")
	}
	if _, err := svc.PatchUserAppearance(actor, UserAppearancePatch{DarkBackgroundPresetID: &preset}); err != nil {
		t.Fatal(err)
	}
	reread, err := svc.UserAppearance(actor)
	if err != nil || reread.DarkBackgroundResourceID != "" || reread.DarkBackgroundMediaType != "" || reread.DarkBackgroundPresetID != preset || reread.BackgroundColor != "#ab12cd" {
		t.Fatalf("replace and reload: %+v %v", reread, err)
	}
	if err := svc.repo.DeleteDetachedResources([]model.Resource{video}, nil); err != nil {
		t.Fatal(err)
	}
	mine, err := svc.UserAppearance(other)
	if err != nil || mine.NightBackgroundDimmed || mine.DarkBackgroundPresetID != "" {
		t.Fatalf("account isolation: %+v %v", mine, err)
	}
}

func TestUserAppearanceRejectsInvalidMediaAndAvatars(t *testing.T) {
	svc, db, _, actor := newAppearanceTestService(t)
	for _, item := range []model.Resource{
		{ID: "large", Kind: "video", MimeType: "video/mp4", Size: userBackgroundMaxBytes + 1, Status: model.ResourceStatusReady},
		{ID: "pending", Kind: "image", MimeType: "image/png", Size: 10, Status: model.ResourceStatusPending},
		{ID: "svg", Kind: "image", MimeType: "image/svg+xml", Size: 10, Status: model.ResourceStatusReady},
		{ID: "mismatch", Kind: "file", MimeType: "image/png", Size: 10, Status: model.ResourceStatusReady},
	} {
		item.UserID = actor.ID
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.PatchUserAppearance(actor, UserAppearancePatch{BackgroundResourceID: &item.ID}); err == nil {
			t.Errorf("accepted invalid background %s", item.ID)
		}
	}
	img := model.Resource{ID: "avatar-image", UserID: actor.ID, Kind: "image", MimeType: "image/png", Size: 1024, Status: model.ResourceStatusReady}
	if err := db.Create(&img).Error; err != nil {
		t.Fatal(err)
	}
	avatar := PersonalAvatarPreference{Choice: "custom", CustomAvatar: &PersonalAvatarAsset{Type: "image", ResourceID: img.ID}}
	view, err := svc.PatchUserAppearance(actor, UserAppearancePatch{AssistantAvatar: &avatar})
	if err != nil || view.AssistantAvatar.CustomAvatar.ResourceID != img.ID {
		t.Fatalf("image avatar: %+v %v", view, err)
	}
	if err := svc.repo.DeleteDetachedResources([]model.Resource{img}, nil); !errors.Is(err, repository.ErrResourceCleanupStillReferenced) {
		t.Fatalf("avatar deletion: %v", err)
	}
	avatar.CustomAvatar.Type = "bundle"
	if _, err := svc.PatchUserAppearance(actor, UserAppearancePatch{AssistantAvatar: &avatar}); err == nil {
		t.Fatal("accepted a PNG as an animation bundle")
	}
	if _, err := svc.PatchUserAppearance(actor, UserAppearancePatch{AssistantAvatar: &PersonalAvatarPreference{Choice: "site"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.DeleteDetachedResources([]model.Resource{img}, nil); err != nil {
		t.Fatal(err)
	}
}
