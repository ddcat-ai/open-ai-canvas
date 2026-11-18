package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCommerceSkillOptionsExposeOnlyOwnedSelectionMetadata(t *testing.T) {
	router, db, _ := skillAuthorizationFixture(t)
	for _, skill := range []model.Skill{
		{ID: "owned", OwnerID: "skill-member", Name: "owned", Status: 1, IsPrivate: true, Instruction: "SECRET_BODY"},
		{ID: "foreign", OwnerID: "skill-admin", Name: "foreign", Status: 1, IsPrivate: true, Instruction: "SECRET_BODY"},
		{ID: "public-uninstalled", OwnerID: "skill-admin", Name: "public-uninstalled", Status: 1, Instruction: "SECRET_BODY"},
	} {
		if err := db.Create(&skill).Error; err != nil {
			t.Fatal(err)
		}
	}
	out := skillAuthorizationRequest(router, http.MethodGet, "/api/ecommerce/skills/options", "skill-member", nil)
	if out.Code != http.StatusOK {
		t.Fatalf("%d %s", out.Code, out.Body.String())
	}
	var response struct {
		Data struct {
			Skills []map[string]any `json:"skills"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	// 夹具中的 legacy-owned-skill 同样属于当前账号；选项只暴露本人拥有或已安装技能，
	// 不包含他人私有技能、未安装公开技能，也不返回正文或管理字段。
	options := map[string]map[string]any{}
	for _, skill := range response.Data.Skills {
		options[skill["skillId"].(string)] = skill
	}
	if len(options) != 2 || options["owned"] == nil || options["legacy-owned-skill"] == nil {
		t.Fatalf("unexpected metadata %s", out.Body.String())
	}
	for _, skill := range options {
		if len(skill) != 4 {
			t.Fatalf("metadata leaked fields: %s", out.Body.String())
		}
	}
	if strings.Contains(out.Body.String(), "SECRET_BODY") || out.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("content or cache boundary failed")
	}
	if unauth := skillAuthorizationRequest(router, http.MethodGet, "/api/ecommerce/skills/options", "", nil); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauth=%d", unauth.Code)
	}
	// 普通用户可读取本人技能，他人私有技能仍由归属校验拒绝。
	if detail := skillAuthorizationRequest(router, http.MethodGet, "/api/skills/owned", "skill-member", nil); detail.Code != http.StatusOK {
		t.Fatalf("own detail=%d", detail.Code)
	}
	if detail := skillAuthorizationRequest(router, http.MethodGet, "/api/skills/foreign", "skill-member", nil); detail.Code != http.StatusForbidden {
		t.Fatalf("foreign detail=%d", detail.Code)
	}
}
