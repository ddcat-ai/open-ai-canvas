package handler

import (
	"encoding/json"
	"net/http"
	"testing"

	"yingce/backend/internal/model"

	"github.com/gin-gonic/gin"
)

func TestDramaSegmentRetryRouteRestoresOnlyTheOwnersFailedJob(t *testing.T) {
	db, _, call := dramaPresetTestAPI(t)
	for _, row := range []any{
		&model.Project{ID: "project", UserID: "owner", Type: "short-drama", Name: "雨夜"},
		&model.DramaProduction{ProjectID: "project", UserID: "owner", Status: model.DramaStatusPaused, SettingsJSON: `{"mediaMode":"manual"}`},
		&model.DramaEpisode{ID: "episode", ProjectID: "project", Number: 1, Stage: model.DramaEpisodeVideo, Revision: 2},
		&model.DramaSegment{ID: "segment", ProjectID: "project", EpisodeID: "episode", Revision: 3, VideoStatus: model.DramaMediaFailed, PromptStatus: model.DramaPromptReview},
		&model.DramaJob{ID: "job", ProjectID: "project", EpisodeID: "episode", ShotID: "segment", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobFailed, TaskID: "original", PayloadJSON: `{"revision":3}`},
		&model.Task{ID: "original", UserID: "owner", ProjectID: "project", Type: "canvas_video", Status: model.TaskStatusSucceeded,
			InputJSON:  `{"metadata":{"source":"drama_production","domainProjectId":"project","episodeId":"episode","shotId":"segment","dramaJobId":"job"}}`,
			ResultJSON: `{"resourceId":"video"}`},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const base = "/project/episodes/episode/segments/"
	const endpoint = base + "generate"
	body := gin.H{"segments": []int{0}, "onlySelected": true, "retryFailed": true}
	call(http.MethodPost, endpoint, "", body, http.StatusUnauthorized)
	call(http.MethodPost, endpoint, "reader", body, http.StatusNotFound)
	call(http.MethodPost, base+"prompts", "owner", body, http.StatusBadRequest)
	call(http.MethodPost, endpoint, "owner", gin.H{"segments": []int{0}, "retryFailed": true}, http.StatusBadRequest)
	call(http.MethodPost, endpoint, "owner", gin.H{"segments": []int{0}, "onlySelected": true, "retryFailed": true, "videoModel": gin.H{}}, http.StatusBadRequest)
	data := call(http.MethodPost, endpoint, "owner", body, http.StatusOK)
	var result struct {
		Queued int `json:"queued"`
	}
	if err := json.Unmarshal(data, &result); err != nil || result.Queued != 1 {
		t.Fatalf("unexpected retry response %s: %v", data, err)
	}
	call(http.MethodPost, endpoint, "owner", body, http.StatusConflict)
	var job model.DramaJob
	if err := db.First(&job, "id = ?", "job").Error; err != nil || job.TaskID != "original" || job.Status != model.DramaJobRunning {
		t.Fatalf("expected original task binding: %+v, %v", job, err)
	}
}
