package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestTaskHistoryHTTP(t *testing.T) {
	t.Setenv("REDIS_URL", "")
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			dsn := ":memory:"
			if driver == "postgres" {
				dsn = os.Getenv("CANVAS_TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
				}
			}
			db, err := database.Open(database.Config{Driver: driver, DSN: dsn})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			tx := db.Begin()
			defer tx.Rollback()
			if driver == "postgres" {
				schema := fmt.Sprintf("task_history_%d", time.Now().UnixNano())
				for _, stmt := range []string{"CREATE SCHEMA " + schema, "SET LOCAL search_path TO " + schema} {
					if err := tx.Exec(stmt).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := tx.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.Task{}, &model.ApiCallLog{}, &model.BillingOrder{}); err != nil {
				t.Fatal(err)
			}
			if err := tx.Create(&model.User{ID: "owner", Username: "owner", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
				t.Fatal(err)
			}
			if err := tx.Create(&model.AuthSession{ID: "history", UserID: "owner", TokenHash: auth.HashToken("sample"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
				t.Fatal(err)
			}
			start := time.Date(2026, 2, 1, 9, 15, 0, 123456000, time.UTC)
			var tasks []model.Task
			for i := 0; i < 106; i++ {
				// ID 与创建时间反向排列，每三条同一时间，页边界会穿过时间相同的任务。
				result := `{"video":{"resourceId":"clip","url":"/api/resources/clip/file"}}`
				if i%3 == 0 {
					result = `{"video":{"storageKey":"resource:clip","dataUrl":""}}`
				} else if i%3 == 1 {
					result = `{"video":{"resourceId":"clip"}}`
				}
				tasks = append(tasks, model.Task{
					ID: fmt.Sprintf("id-%03d", i), UserID: "owner", ProjectID: "board", Type: "canvas_video", Status: model.TaskStatusSucceeded,
					CreatedAt: start.Add(-time.Duration(i/3) * time.Second), ResultJSON: result,
				})
			}
			tasks = append(tasks,
				model.Task{ID: "someone-else", UserID: "other", ProjectID: "board", Type: "canvas_video", Status: model.TaskStatusSucceeded},
				model.Task{ID: "another-board", UserID: "owner", ProjectID: "other", Type: "canvas_video", Status: model.TaskStatusSucceeded},
				model.Task{ID: "failed", UserID: "owner", ProjectID: "board", Type: "canvas_video", Status: model.TaskStatusFailed},
				model.Task{ID: "generating", UserID: "owner", ProjectID: "board", Type: "canvas_image", Status: model.TaskStatusRunning},
			)
			if err := tx.Create(&tasks).Error; err != nil {
				t.Fatal(err)
			}
			svc := service.New(repository.New(tx), t.TempDir())
			defer svc.Close()
			router := gin.New()
			registerTaskReadRoutes(router.Group("/api"), svc)
			get := func(query string, want int, data any) {
				t.Helper()
				rec := profileRequest(router, http.MethodGet, "/api/tasks?"+query, "", "history.sample")
				var envelope struct {
					Code int
					Data json.RawMessage
				}
				if rec.Code != want || json.Unmarshal(rec.Body.Bytes(), &envelope) != nil || (envelope.Code == 0) != (want == 200) {
					t.Fatalf("unexpected history response %d: %.300s", rec.Code, rec.Body.String())
				}
				if data != nil {
					if err := json.Unmarshal(envelope.Data, data); err != nil {
						t.Fatal(err)
					}
				}
			}
			var legacy []service.TaskSummary
			get("projectId=board&pageSize=30", 200, &legacy)
			if len(legacy) != 30 {
				t.Fatalf("expected 30 summaries, got %d", len(legacy))
			}
			const query = "pagination=cursor&projectId=board&pageSize=29&videoResultsOnly=true"
			cursor := ""
			seen := map[string]bool{}
			for i := 0; i < 4; i++ {
				var page service.TaskHistoryPage
				get(query+"&cursor="+cursor, 200, &page)
				if len(page.Tasks) != min(29, 106-29*i) || (page.NextCursor == "") != (i == 3) {
					t.Fatalf("unexpected page %d: %d tasks", i, len(page.Tasks))
				}
				for _, task := range page.Tasks {
					if seen[task.ID] || task.PreviewURL != "/api/resources/clip/file" || task.PreviewKind != "video" || task.ProjectID != "board" || task.Type != "canvas_video" || task.Status != model.TaskStatusSucceeded {
						t.Fatalf("duplicate or incorrect task %s", task.ID)
					}
					seen[task.ID] = true
				}
				cursor = page.NextCursor
				if i == 0 {
					if err := tx.Create(&model.Task{ID: "newer", UserID: "owner", ProjectID: "board", Type: "canvas_video", Status: model.TaskStatusSucceeded, CreatedAt: start.Add(time.Hour)}).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			var active service.TaskHistoryPage
			get("pagination=cursor&activeOnly=true", 200, &active)
			if len(active.Tasks) != 1 || active.Tasks[0].ID != "generating" {
				t.Fatal("active status filter was lost")
			}
			for _, invalid := range []string{"pagination=cursor&cursor=bad", "pagination=cursor&pageSize=101", "pagination=cursor&videoResultsOnly=true", query + "&activeOnly=true", "pagination=invalid", "cursor=invalid"} {
				get(invalid, 400, nil)
			}
		})
	}
}
