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
	if len(response.Data.Skills) != 1 || response.Data.Skills[0]["skillId"] != "owned" || len(response.Data.Skills[0]) != 4 {
		t.Fatalf("unexpected metadata %s", out.Body.String())
	}
	if strings.Contains(out.Body.String(), "SECRET_BODY") || out.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("content or cache boundary failed")
	}
	if unauth := skillAuthorizationRequest(router, http.MethodGet, "/api/ecommerce/skills/options", "", nil); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauth=%d", unauth.Code)
	}
	if detail := skillAuthorizationRequest(router, http.MethodGet, "/api/skills/owned", "skill-member", nil); detail.Code != http.StatusForbidden {
		t.Fatalf("detail=%d", detail.Code)
	}
}
