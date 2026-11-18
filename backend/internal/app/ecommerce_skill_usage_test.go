package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCommerceInstalledSkillsStayServerSideAndPlanningOnly(t *testing.T) {
	svc, db, _, _ := ecommerceCreationTestService(t)
	skillAdministratorFixture(t, db, "user")
	skill, err := svc.CreateSkill("user", SkillMutationRequest{SkillName: "method", Description: "method", Instruction: "# PRIVATE_COMMERCE_METHOD\nUse varied angles", Tag: "others", IsPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.User{}).Where("id = ?", "user").Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(EcommerceDraft{SkillIDs: []string{skill.SkillID}})
	if err := db.Model(project).Update("draft_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"mode": "text", "metadata": map[string]any{"source": "ecommerce-agent", "stage": "planning", "ecommerceProjectId": project.ID, "ecommerceDraft": map[string]any{"skillIds": []string{"forged"}}}}
	prompt, err := svc.prepareCommerceInstalledSkills("user", input, "plan")
	if err != nil || !strings.Contains(prompt, "PRIVATE_COMMERCE_METHOD") {
		t.Fatalf("planning: %q %v", prompt, err)
	}
	encoded, _ := json.Marshal(input)
	task := model.Task{Type: "canvas_text", UserID: "user", ProjectID: project.ID, Prompt: prompt, InputJSON: string(encoded)}
	output, _ := json.Marshal(taskForOutput(task))
	if strings.Contains(string(output), "PRIVATE_COMMERCE_METHOD") {
		t.Fatalf("task response leaked content: %s", output)
	}
	summary, _ := json.Marshal(taskSummaryForOutput(task))
	if strings.Contains(string(summary), "PRIVATE_COMMERCE_METHOD") {
		t.Fatalf("task list leaked content: %s", summary)
	}
	if !strings.Contains(task.Prompt, "PRIVATE_COMMERCE_METHOD") || !strings.Contains(task.InputJSON, "PRIVATE_COMMERCE_METHOD") {
		t.Fatal("output projection altered persisted worker/admin audit content")
	}
	// 上游权限恢复后，登录用户可读取本人已安装技能的策划正文；他人私有技能仍由归属校验拒绝。
	if prompt, err := svc.EcommerceSkillPrompt("user", []string{skill.SkillID}); err != nil || !strings.Contains(prompt, "PRIVATE_COMMERCE_METHOD") {
		t.Fatalf("own installed skill prompt: %q %v", prompt, err)
	}
	if _, err := svc.EcommerceSkillPrompt("intruder", []string{skill.SkillID}); err == nil {
		t.Fatal("foreign private skill crossed the commerce planner boundary")
	}
	if _, _, err := svc.commerceSkillContext("user", []string{skill.SkillID, skill.SkillID}); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := svc.prepareCommerceInstalledSkills("other", input, "plan"); err == nil {
		t.Fatal("foreign project accepted")
	}
	for _, stage := range []string{"creative-directions", "product-understanding", ""} {
		input["metadata"].(map[string]any)["stage"] = stage
		got, err := svc.prepareCommerceInstalledSkills("user", input, "original")
		if err != nil || got != "original" {
			t.Fatalf("stage %s was altered: %q %v", stage, got, err)
		}
	}
	input["metadata"].(map[string]any)["stage"] = "planning"
	input["mode"] = "image"
	if got, err := svc.prepareCommerceInstalledSkills("user", input, "image"); err != nil || got != "image" {
		t.Fatalf("image altered: %q %v", got, err)
	}
}
