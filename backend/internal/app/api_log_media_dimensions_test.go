package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestAdminAPICallLogDimensionsFollowOwnedPreview(t *testing.T) {
	service, db := generationLogService(t)
	resources := []model.Resource{
		{ID: "artwork", UserID: "artist", Width: 2160, Height: 3840, ThumbnailWidth: 180, ThumbnailHeight: 320},
		{ID: "incomplete", UserID: "artist", Width: 1024},
		{ID: "foreign", UserID: "another-artist", Width: 1280, Height: 720},
	}
	if err := db.Create(&resources).Error; err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"artwork", "incomplete", "foreign", "deleted", "external"} {
		url := resourceFileURL(source)
		if source == "external" {
			url = "https://media.example/image.png"
		}
		result, err := json.Marshal(map[string][]string{"images": {url}})
		if err != nil {
			t.Fatal(err)
		}
		task := model.Task{ID: source, UserID: "artist", Type: "canvas_image", Status: model.TaskStatusSucceeded, ResultJSON: string(result)}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		log := model.ApiCallLog{ID: source, TaskID: source, UserID: "artist", Capability: "image", RequestKind: "create"}
		if err := db.Create(&log).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.ApiCallLog{ID: "other-task-owner", TaskID: "artwork", UserID: "another-artist", Capability: "image", RequestKind: "create"}).Error; err != nil {
		t.Fatal(err)
	}
	page, err := service.AdminAPICallLogs(&model.User{Role: model.UserRoleAdmin}, APICallLogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Logs) != 6 {
		t.Fatalf("got %d logs, want 6", len(page.Logs))
	}
	for _, log := range page.Logs {
		if log.ID == "artwork" {
			if log.MediaWidth != 2160 || log.MediaHeight != 3840 || log.MediaPreviewURL != "/api/admin/api-logs/artwork/media" {
				t.Fatalf("original image dimensions or preview missing: %dx%d %q", log.MediaWidth, log.MediaHeight, log.MediaPreviewURL)
			}
		} else if log.MediaWidth != 0 || log.MediaHeight != 0 {
			t.Errorf("unexpected dimensions for %s: %dx%d", log.ID, log.MediaWidth, log.MediaHeight)
		}
	}
}
