package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestLegacyCommerceTaskLifecycleResponseHidesPrompt(t *testing.T) {
	svc, db, _, _ := ecommerceCreationTestService(t)
	project := model.EcommerceProject{ID: "legacy-lifecycle-project", UserID: "user", Name: "商品图片", DraftJSON: "{}", PlanJSON: "{}", Revision: 1}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"retry", "cancel"} {
		t.Run(action, func(t *testing.T) {
			secret := "legacy-internal-instruction-" + action
			status := model.TaskStatusFailed
			expected := model.TaskStatusQueued
			if action == "cancel" {
				status = model.TaskStatusQueued
				expected = model.TaskStatusCancelled
			}
			input := `{"mode":"image","prompt":"` + secret + `","metadata":{"source":"workbench","privateSnapshot":{"prompt":"` + secret + `"}}}`
			original := model.Task{ID: "legacy-" + action, UserID: "user", ProjectID: project.ID, Type: "canvas_image", Status: status, Stage: "等待队列调度", Prompt: secret, InputJSON: input}
			if err := db.Create(&original).Error; err != nil {
				t.Fatal(err)
			}
			var output *model.Task
			var err error
			if action == "retry" {
				output, err = svc.RetryTask("user", original.ID)
			} else {
				output, err = svc.CancelTask(context.Background(), "user", original.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(output)
			if err != nil {
				t.Fatal(err)
			}
			if !output.PromptHidden || output.Prompt != "" || strings.Contains(string(raw), secret) {
				t.Fatalf("%s leaked legacy prompt: %s", action, raw)
			}
			if output.Status != expected {
				t.Fatalf("%s status=%s want=%s", action, output.Status, expected)
			}
			stored, err := svc.repo.TaskForUser("user", original.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Prompt != secret || stored.InputJSON != input || stored.PromptHidden {
				t.Fatalf("%s modified internal prompt/input: %+v", action, stored)
			}
			if stored.BillingOrderID != "" || stored.ProviderRequestID != "" {
				t.Fatalf("%s unexpectedly created billing/upstream state: %+v", action, stored)
			}
		})
	}
}
