package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestFreeDetailContinuityBlocksInvalidPredecessor(t *testing.T) {
	svc, db, _ := executionFixture(t)
	plan := model.EcommercePlan{Images: []model.EcommercePlanTask{{ID: "first", TaskID: "predecessor"}, {ID: "second"}}}
	task := model.Task{ID: "predecessor", UserID: "user", Type: "image", Status: model.TaskStatusRunning}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []model.TaskStatus{model.TaskStatusRunning, model.TaskStatusFailed, model.TaskStatusCancelled, model.TaskStatusSucceeded} {
		if err := db.Model(&task).Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
		_, ready, err := svc.freeDetailPreviousEdge("user", plan, 1)
		if ready || (status == model.TaskStatusRunning && err != nil) || (status != model.TaskStatusRunning && err == nil) {
			t.Fatalf("status %s: ready=%v err=%v", status, ready, err)
		}
	}
	saveEcommercePackageFixtureImage(t, svc, db, "foreign-output", "other")
	if err := db.Model(&task).Update("result_json", `{"url":"resource:foreign-output"}`).Error; err != nil {
		t.Fatal(err)
	}
	if _, ready, err := svc.freeDetailPreviousEdge("user", plan, 1); ready || err == nil {
		t.Fatal("foreign image accepted")
	}
	if _, ready, err := svc.freeDetailPreviousEdge("other", plan, 1); ready || err == nil {
		t.Fatal("foreign task accepted")
	}
}

func TestFreeDetailWholePageContextIncludesNeighbors(t *testing.T) {
	plan := model.EcommercePlan{Images: []model.EcommercePlanTask{{ID: "a", MainVisual: "开篇场景"}, {ID: "b", MainVisual: "材质细节"}, {ID: "c", MainVisual: "选购收束"}}}
	prompt := ecommerceFreeDetailImagePrompt(plan, plan.Images[1])
	for _, want := range []string{"开篇场景", "材质细节", "选购收束", "第2/3段", "切片边界不是内容章节边界"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing %s", want)
		}
	}
}
