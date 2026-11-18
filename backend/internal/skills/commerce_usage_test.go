package skills

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCommerceSkillUsageKeepsManagementPrivate(t *testing.T) {
	svc, db, admin, member, added := newSkillAuthorizationTest(t)
	options, err := svc.CommerceSkillOptions(member.ID)
	if err != nil || len(options) != 2 {
		t.Fatalf("options=%+v err=%v", options, err)
	}
	encoded, _ := json.Marshal(options)
	if strings.Contains(string(encoded), "Secret") || strings.Contains(string(encoded), "instruction") {
		t.Fatalf("content in metadata: %s", encoded)
	}
	for _, id := range []string{"legacy-skill", added.SkillID} {
		snapshot, err := svc.ResolveCommerceSkill(member.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		body, err := snapshot.ReadText("SKILL.md")
		if err != nil || body.Content == "" {
			t.Fatalf("read=%+v %v", body, err)
		}
		if err := svc.ValidateCommerceSkill(member.ID, snapshot); err != nil {
			t.Fatal(err)
		}
		if _, err := snapshot.ReadText("../SKILL.md"); err == nil {
			t.Fatal("path traversal accepted")
		}
		// 上游权限恢复后，登录用户可读取可见技能详情与文件；管理写操作仍仅管理员。
		if _, err := svc.SkillDetail(member.ID, id); err != nil {
			t.Fatalf("visible detail unreadable: %v", err)
		}
		if _, err := svc.UpdateSkill(member.ID, id, SkillMutationRequest{}); appErrorStatus(err) != http.StatusForbidden {
			t.Fatalf("manage update = %v; want 403", err)
		}
		if _, err := svc.EditSkillPackageFiles(member.ID, id, SkillPackageEditRequest{}); appErrorStatus(err) != http.StatusForbidden {
			t.Fatalf("manage edit = %v; want 403", err)
		}
		if err := svc.DeleteSkill(member.ID, id); appErrorStatus(err) != http.StatusForbidden {
			t.Fatalf("manage delete = %v; want 403", err)
		}
	}
	if _, err := svc.SkillPackageFile(member.ID, added.SkillID, "SKILL.md"); err != nil {
		t.Fatalf("visible package file unreadable: %v", err)
	}
	outsider := createSkillTestUser(t, db, "outside-commerce", model.UserRoleUser, model.UserStatusActive)
	for _, id := range []string{"legacy-skill", added.SkillID, "missing"} {
		if _, err := svc.ResolveCommerceSkill(outsider.ID, id); err == nil {
			t.Fatalf("outsider can use %s", id)
		}
	}
	// An added relationship never grants access to somebody else's private package.
	if err := db.Model(&model.Skill{}).Where("id = ?", added.SkillID).Update("is_private", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveCommerceSkill(member.ID, added.SkillID); err == nil {
		t.Fatal("private package accepted")
	}
	if _, err := svc.ResolveCommerceSkill(admin.ID, "legacy-skill"); err == nil {
		t.Fatal("admin bypassed commerce ownership")
	}
}

func TestCommerceSkillUsageRevalidatesAccountRelationAndVersion(t *testing.T) {
	svc, db, _, member, added := newSkillAuthorizationTest(t)
	snapshot, err := svc.ResolveCommerceSkill(member.ID, added.SkillID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.UserSkillState{}).Where("user_id = ? AND skill_id = ?", member.ID, added.SkillID).Update("added", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.ValidateCommerceSkill(member.ID, snapshot); err == nil {
		t.Fatal("removed installation accepted")
	}
	legacy, err := svc.ResolveCommerceSkill(member.ID, "legacy-skill")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Skill{}).Where("id = ?", "legacy-skill").Update("instruction", "changed content").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.ValidateCommerceSkill(member.ID, legacy); err == nil {
		t.Fatal("changed legacy content accepted")
	}
	if err := db.Model(&model.Skill{}).Where("id = ?", "legacy-skill").Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveCommerceSkill(member.ID, "legacy-skill"); err == nil {
		t.Fatal("disabled skill accepted")
	}
	if err := db.Model(&model.User{}).Where("id = ?", member.ID).Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CommerceSkillOptions(member.ID); err == nil {
		t.Fatal("disabled account listed skills")
	}
	if _, err := svc.ResolveCommerceSkill(member.ID, added.SkillID); err == nil {
		t.Fatal("disabled account used skills")
	}
}
