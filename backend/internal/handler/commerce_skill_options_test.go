package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCommerceSkillOptionsExposeOnlyOwnedSelectionMetadata(t *testing.T) {
	router, db := skillAuthorizationFixture(t)
	if err := db.AutoMigrate(&model.Skill{}, &model.UserSkillState{}); err != nil {
		t.Fatal(err)
	}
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
	// 夹具中的公开技能已加入当前账号，因此元数据包含 owned 与公开技能两项；每项只有 4 个字段。
	if len(response.Data.Skills) != 2 || response.Data.Skills[0]["skillId"] != "owned" {
		t.Fatalf("unexpected metadata %s", out.Body.String())
	}
	for _, skill := range response.Data.Skills {
		if len(skill) != 4 {
			t.Fatalf("metadata leaked fields: %#v", skill)
		}
	}
	if strings.Contains(out.Body.String(), "SECRET_BODY") || out.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("content or cache boundary failed")
	}
	if unauth := skillAuthorizationRequest(router, http.MethodGet, "/api/ecommerce/skills/options", "", nil); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauth=%d", unauth.Code)
	}
	// 本人技能可读；他人私有技能仍然不可读（正文归属校验不因登录而放开）。
	if detail := skillAuthorizationRequest(router, http.MethodGet, "/api/skills/owned", "skill-member", nil); detail.Code != http.StatusOK {
		t.Fatalf("own detail=%d %s", detail.Code, detail.Body.String())
	}
	if detail := skillAuthorizationRequest(router, http.MethodGet, "/api/skills/foreign", "skill-member", nil); detail.Code != http.StatusForbidden {
		t.Fatalf("foreign detail=%d", detail.Code)
	}
}
