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
func TestFreeDetailPipelineWindow(t *testing.T) {
	svc, db, _ := executionFixture(t)
	plan := model.EcommercePlan{Images: []model.EcommercePlanTask{{TaskID: "a", BottomJoin: "暖白"}, {TaskID: "b", BottomJoin: "淡蓝"}, {TaskID: "c", BottomJoin: "米色"}, {}}}
	for _, id := range []string{"a", "b", "c"} {
		if err := db.Create(&model.Task{ID: id, UserID: "user", Type: "image", Status: model.TaskStatusRunning}).Error; err != nil {
			t.Fatal(err)
		}
	}
	check := func(index int, want bool) {
		t.Helper()
		if _, ready, err := svc.freeDetailPipelineEdge("user", plan, index); err != nil || ready != want {
			t.Fatalf("index %d, ready %v err %v", index, ready, err)
		}
	}
	check(1, true)
	check(2, false)
	if _, _, err := svc.freeDetailPipelineEdge("other", plan, 1); err == nil {
		t.Fatal("foreign receipt accepted")
	}
	update := func(id string, status model.TaskStatus) {
		t.Helper()
		if err := db.Model(&model.Task{}).Where("id = ?", id).Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
	}
	update("a", model.TaskStatusSucceeded)
	check(2, true)
	check(3, false)
	update("a", model.TaskStatusRunning)
	update("b", model.TaskStatusSucceeded)
	saveEcommercePackageFixtureImage(t, svc, db, "generated-b", "user")
	if err := db.Model(&model.Task{}).Where("id = ?", "b").Update("result_json", `{"images":[{"url":"resource:generated-b"}]}`).Error; err != nil {
		t.Fatal(err)
	}
	if edge, ok, err := svc.freeDetailPipelineEdge("user", plan, 2); err != nil || !ok || !strings.Contains(edge, "#") {
		t.Fatalf("out of order completed edge %q %v", edge, err)
	}
	check(3, false)
	update("a", model.TaskStatusFailed)
	if _, ok, err := svc.freeDetailPipelineEdge("user", plan, 3); err == nil || ok {
		t.Fatal("failed earlier task ignored")
	}
}
