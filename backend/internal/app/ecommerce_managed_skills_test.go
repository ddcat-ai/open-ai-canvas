package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/model"
)

func TestEcommerceManagedSkillSwitchPersistsAndControlsPromptAndKnowledge(t *testing.T) {
	svc, _ := knowledgeTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "user", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if _, err := svc.EcommerceManagedSkills(user); err == nil {
		t.Fatal("non-admin listed management catalog")
	}
	const detail = "ecom-taobao-detail-long-image"
	if err := svc.SetEcommerceManagedSkillEnabled(user, detail, false); err == nil {
		t.Fatal("non-admin changed policy")
	}
	items, err := svc.EcommerceManagedSkills(admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(ecommerceskills.ManagedCatalog()) {
		t.Fatal(len(items))
	}
	for _, item := range items {
		if !item.Enabled || !item.AutoUpdate || item.SourceRef == "" || item.SourceSubdir == "" || item.LastCheckedAt != "" {
			t.Fatalf("new GitHub skill not ready offline: %s", item.ID)
		}
	}
	if _, err := svc.EnsureBuiltinEcommerceKnowledge(); err != nil {
		t.Fatal(err)
	}
	draft := EcommerceDraft{ProductName: "榨汁机", Category: "家电", Platform: "taobao", ImageType: "detail", Count: 9, ReferenceMode: "detail"}
	block, calls, err := svc.ecommerceManagedSkillBlock(draft, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(block, "中文商品详情逐屏策划") || len(calls) == 0 {
		t.Fatal("app did not route product skill")
	}
	history := map[string]any{"ecommerceManagedSkills": calls}
	before := ecommerceManagedImageRules(history)
	if !strings.Contains(before, "跨屏沿用字体") {
		t.Fatal("image execution rules lost")
	}
	if err := svc.SetEcommerceManagedSkillEnabled(admin, detail, false); err != nil {
		t.Fatal(err)
	}
	policy, err := svc.ecommerceManagedSkillPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if policy[detail] {
		t.Fatal("switch not persisted")
	}
	block, calls, err = svc.ecommerceManagedSkillBlock(draft, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range calls {
		if call.ID == detail {
			t.Fatal("disabled skill called")
		}
	}
	for _, entry := range ecommerceManagedSkillKnowledge() {
		if strings.Contains(entry.ID, detail) && ecommerceKnowledgeSkillEnabled(entry, policy, ecommerceDraftKnowledgeRequest(draft)) {
			t.Fatal("disabled skill leaked through knowledge")
		}
	}
	items, err = svc.EcommerceManagedSkills(admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == detail && item.Enabled {
			t.Fatal("management refresh reset switch")
		}
	}
	if err := svc.SetEcommerceManagedSkillEnabled(admin, "ecom-missing", true); err == nil {
		t.Fatal("unknown skill accepted")
	}
	if len(ecommerceManagedSkillKnowledge()) != len(ecommerceskills.ManagedCatalog())*3 {
		t.Fatal("knowledge bundle incomplete")
	}
	if before != ecommerceManagedImageRules(history) {
		t.Fatal("changing selection altered an admitted task snapshot")
	}
	retired := model.EcommerceKnowledgeEntry{KnowledgeDomain: "KB15", ContentJSON: `{"skillId":"ecom-fruit-preparation"}`}
	if ecommerceKnowledgeSkillEnabled(retired, policy, ecommerceDraftKnowledgeRequest(draft)) {
		t.Fatal("retired database knowledge was selected for a new task")
	}
}
