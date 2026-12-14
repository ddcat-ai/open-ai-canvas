package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCommerceMediaPromptUserChannels(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskLog{}, &model.TaskTextDelta{}, &model.TaskResourceReference{}, &model.ApiCallLog{}, &model.BillingOrder{}, &model.EcommerceProject{}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db)}
	now := time.Now().UTC()
	if err := db.Create(&model.EcommerceProject{ID: "legacy-project", UserID: "owner", DraftJSON: "{}", PlanJSON: "{}", Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, kind, project, input string
		hidden                   bool
	}{
		{"image", "canvas_image", "", `{"mode":"image","metadata":{"ecommerceProjectId":"commerce"}}`, true},
		{"video", "canvas_video", "", `{"mode":"video","metadata":{"videoReplicationProjectId":"replication"}}`, true},
		{"legacy", "canvas_image", "legacy-project", `{"mode":"image"}`, true},
		{"planning", "canvas_text", "", `{"mode":"text","metadata":{"source":"ecommerce-agent","ecommerceProjectId":"commerce"}}`, true},
		{"ordinary", "canvas_image", "", `{"mode":"image"}`, false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			secret := "internal-prompt-" + tc.id
			task := model.Task{ID: tc.id, UserID: "owner", Type: tc.kind, ProjectID: tc.project, InputJSON: tc.input, Prompt: secret, TextDraft: secret, ResultJSON: `{"text":"` + secret + `"}`, Error: secret, Status: model.TaskStatusSucceeded, Stage: "已完成", Progress: 100, CreatedAt: now.Add(-time.Hour), UpdatedAt: now}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			log := model.TaskLog{ID: "log-" + tc.id, UserID: "owner", TaskID: tc.id, Message: secret, Payload: secret, CreatedAt: now.Add(-time.Minute)}
			if err := db.Create(&log).Error; err != nil {
				t.Fatal(err)
			}
			call := model.ApiCallLog{ID: "call-" + tc.id, UserID: "owner", TaskID: tc.id, Error: secret, RequestBody: secret, ResponseBody: secret, CreatedAt: now.Add(-time.Minute)}
			if err := db.Create(&call).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.TaskTextDelta{ID: "delta-" + tc.id, UserID: "owner", TaskID: tc.id, Sequence: 1, Content: secret, ExpiresAt: now.Add(time.Hour)}).Error; err != nil {
				t.Fatal(err)
			}
			logs, err := svc.TaskLogs("owner", tc.id)
			if err != nil {
				t.Fatal(err)
			}
			replay, err := svc.CachedTaskTextReplay(context.Background(), "owner", tc.id, 0)
			if err != nil {
				t.Fatal(err)
			}
			// The task predates this window, but its recent logs must still be classified.
			collection, err := svc.collectDiagnosticData("owner", DiagnosticExportRequest{From: now.Add(-2 * time.Minute).Format(time.RFC3339Nano), To: now.Format(time.RFC3339Nano)})
			if err != nil {
				t.Fatal(err)
			}
			for label, value := range map[string]any{"logs": logs, "replay": replay} {
				raw, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				hidden := tc.hidden && (label != "replay" || tc.kind != "canvas_text")
				if strings.Contains(string(raw), secret) == hidden {
					t.Fatalf("%s hidden=%v: %s", label, hidden, raw)
				}
			}
			for _, entry := range collection.TaskLogs {
				if entry.TaskID != tc.id {
					continue
				}
				raw, _ := json.Marshal(entry)
				if strings.Contains(string(raw), secret) == tc.hidden {
					t.Fatalf("diagnostic logs hidden=%v: %s", tc.hidden, raw)
				}
			}
			for _, entry := range collection.APICalls {
				if entry.TaskID != tc.id {
					continue
				}
				raw, _ := json.Marshal(entry)
				if strings.Contains(string(raw), secret) == tc.hidden {
					t.Fatalf("diagnostic calls hidden=%v: %s", tc.hidden, raw)
				}
			}
			scoped, err := svc.collectDiagnosticData("owner", DiagnosticExportRequest{TaskID: tc.id})
			if err != nil {
				t.Fatal(err)
			}
			rawTask, _ := json.Marshal(scoped.Tasks)
			if strings.Contains(string(rawTask), secret) == tc.hidden {
				t.Fatalf("diagnostic task hidden=%v: %s", tc.hidden, rawTask)
			}
			stored, err := svc.repo.APICallLog(call.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.RequestBody != secret || stored.ResponseBody != secret || stored.Error != secret {
				t.Fatalf("internal log changed: %+v", stored)
			}
			if _, err := svc.TaskLogs("other", tc.id); err == nil {
				t.Fatal("foreign logs readable")
			}
			if _, err := svc.TaskTextReplay("other", tc.id, 0); err == nil {
				t.Fatal("foreign replay readable")
			}
		})
	}
	t.Run("complete-planning-replay", func(t *testing.T) {
		task := model.Task{ID: "planning-replay", UserID: "owner", Type: "canvas_text", Status: model.TaskStatusTextReplay, Prompt: "private-planning-instruction", InputJSON: `{"mode":"text","prompt":"private-planning-instruction","metadata":{"source":"ecommerce-agent","ecommerceProjectId":"commerce"}}`}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		output, err := svc.CompleteTextReplayTask("owner", task.ID, "public-plan-result")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(output)
		if strings.Contains(string(raw), "private-planning-instruction") || !output.PromptHidden || !strings.Contains(output.ResultJSON, "public-plan-result") {
			t.Fatalf("unsafe or unusable planning replay completion: %s", raw)
		}
	})
}
