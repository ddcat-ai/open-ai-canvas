package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCommerceTaskPromptProjection(t *testing.T) {
	for _, tc := range []struct {
		name, kind, metadata string
		hidden               bool
	}{
		{"image", "canvas_image", `{"source":"workbench","ecommerceProjectId":"commerce-1"}`, true},
		{"video", "canvas_video", `{"source":"workbench","videoReplicationProjectId":"video-project"}`, true},
		{"legacy_source", "canvas_image", `{"source":"ecommerce-agent"}`, true},
		{"planning_source", "canvas_text", `{"source":"ecommerce-agent","ecommerceProjectId":"commerce-1"}`, true},
		{"ordinary_workbench", "canvas_video", `{"source":"workbench"}`, false},
		{"ordinary_canvas", "canvas_image", `{"source":"canvas"}`, false},
		{"empty_commerce_marker", "canvas_image", `{"source":"workbench","ecommerceProjectId":""}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"mode":"image","prompt":"private top-level instructions","metadata":` + tc.metadata + `,"config":{"apiKey":"never-public"}}`
			var parsed map[string]any
			if err := json.Unmarshal([]byte(input), &parsed); err != nil {
				t.Fatal(err)
			}
			metadata := parsed["metadata"].(map[string]any)
			metadata["nodeId"] = "node-1"
			metadata["prompt"] = "private nested instructions"
			metadata["ecommerceDraft"] = map[string]any{"instruction": "private draft"}
			metadata["providerOptions"] = map[string]any{"x": map[string]any{"prompt_extend": "private extension"}}
			metadata["workbenchKind"] = "image"
			metadata["workbench"] = map[string]any{"parameters": map[string]any{"size": "1024x1024", "prompt": "private snapshot"}, "references": []any{map[string]any{"resourceId": "resource-1", "kind": "image", "role": "reference"}}, "prompt": "private snapshot prompt"}
			raw, _ := json.Marshal(parsed)
			task := model.Task{ID: "task-1", Type: tc.kind, Prompt: "private full generation prompt", InputJSON: string(raw), ResultJSON: `{"mode":"image","images":[{"resourceId":"result-1","url":"/api/resources/result-1/file","revised_prompt":"private revised"}],"prompt":"private echoed prompt"}`}
			before := task
			output := taskForOutput(task)
			summary := taskSummaryForOutput(task)
			if output.PromptHidden != tc.hidden || summary.PromptHidden != tc.hidden {
				t.Fatalf("hidden output=%v summary=%v", output.PromptHidden, summary.PromptHidden)
			}
			if tc.hidden {
				if output.Prompt != "" || summary.Prompt != "" {
					t.Fatal("task prompt escaped output")
				}
				if strings.Contains(output.InputJSON, "private") || strings.Contains(output.InputJSON, "prompt_extend") || strings.Contains(output.InputJSON, "ecommerceDraft") {
					t.Fatalf("protected input leaked: %s", output.InputJSON)
				}
				if !strings.Contains(output.InputJSON, "node-1") || (strings.Contains(tc.metadata, `"source":"workbench"`) && (!strings.Contains(output.InputJSON, "resource-1") || !strings.Contains(output.InputJSON, "1024x1024"))) {
					t.Fatal("safe context lost")
				}
				if tc.kind != "canvas_text" && strings.Contains(output.ResultJSON, "private") {
					t.Fatal("media result echoed prompt")
				}
			} else if output.Prompt != task.Prompt || summary.Prompt != task.Prompt {
				t.Fatal("ordinary creator prompt changed")
			}
			if output.ResultJSON == "" || !strings.Contains(output.ResultJSON, "result-1") {
				t.Fatal("generated media result lost")
			}
			if !reflect.DeepEqual(task, before) {
				t.Fatal("public projection mutated task execution data")
			}
		})
	}
}

func TestCommerceLegacyProjectTaskPromptVisibility(t *testing.T) {
	svc, db := mockEcommerceAgentService(t)
	if err := db.AutoMigrate(&model.Task{}, &model.BillingOrder{}, &model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	project := model.EcommerceProject{ID: "owned-commerce", UserID: "owner", Name: "商品图片"}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	protected := model.Task{ID: "old-commerce-task", UserID: "owner", ProjectID: project.ID, Type: "canvas_image", Status: model.TaskStatusSucceeded, Prompt: "legacy internal generation prompt", InputJSON: `{"mode":"image","metadata":{"source":"workbench"}}`}
	normal := model.Task{ID: "normal-task", UserID: "owner", ProjectID: "ordinary-project", Type: "canvas_image", Status: model.TaskStatusSucceeded, Prompt: "creator own prompt", InputJSON: `{"mode":"image","metadata":{"source":"workbench"}}`}
	for _, task := range []model.Task{protected, normal} {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	detail, err := svc.Task("owner", protected.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.PromptHidden || detail.Prompt != "" {
		t.Fatal("legacy ecommerce project prompt exposed")
	}
	tasks, err := svc.Tasks("owner", 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range tasks {
		if task.ID == protected.ID {
			found = true
			if !task.PromptHidden || task.Prompt != "" {
				t.Fatal("legacy summary exposed prompt")
			}
		}
		if task.ID == normal.ID && (task.PromptHidden || task.Prompt != normal.Prompt) {
			t.Fatal("ordinary prompt hidden")
		}
	}
	if !found {
		t.Fatal("history task missing")
	}
	stored, err := svc.repo.Task(protected.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Prompt != protected.Prompt || stored.InputJSON != protected.InputJSON {
		t.Fatal("backend execution or administrator source changed")
	}
	if _, err := svc.Task("other", protected.ID); err == nil {
		t.Fatal("task ownership bypassed")
	}
	if db.Migrator().HasColumn(&model.Task{}, "prompt_hidden") {
		t.Fatal("computed visibility unexpectedly persisted")
	}
}
