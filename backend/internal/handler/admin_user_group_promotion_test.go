package handler

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func TestAdminGroupImagePromotionCRUD(t *testing.T) {
	router, db, cookie := profileHandlerFixture(t)
	registerAdminUserGroupRoutes(router.Group("/api"), runtimeService)
	const base = "/api/admin/user-groups"
	const fields = `"code":"promo","name":"Promotion","ratioBasisPoints":10000`
	const promo = `{"channelModelIds":["channel-image"],"logicalModelIds":["logical-image"],"startsAt":"2026-12-01T10:00:00+08:00","endsAt":"2026-12-02T10:00:00+08:00"}`
	body := func(p string) string {
		if p == "" {
			return "{" + fields + "}"
		}
		return "{" + fields + `,"freeImagePromotion":` + p + "}"
	}
	call := func(method, path, payload, token string, status int) string {
		t.Helper()
		rec := profileRequest(router, method, path, payload, token)
		if rec.Code != status {
			t.Fatalf("%s %s status %d: %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	for _, action := range []struct{ method, path string }{{"GET", base}, {"POST", base}, {"PATCH", base + "/missing"}, {"DELETE", base + "/missing"}} {
		call(action.method, action.path, body(""), "", 401)
		call(action.method, action.path, body(""), cookie, 403)
	}
	if err := db.Model(&model.User{}).Where("id=?", "profile-user").Update("role", model.UserRoleAdmin).Error; err != nil {
		t.Fatal(err)
	}
	archived := time.Now()
	for _, row := range []any{&model.ModelChannel{ID: "system", Scope: model.ChannelScopeSystem}, &model.ModelChannel{ID: "personal", Scope: "user"}, &model.ChannelModel{ID: "channel-image", ChannelID: "system", Capability: "image", ModelKey: "actual-key"}, &model.ChannelModel{ID: "private-image", ChannelID: "personal", Capability: "image", ModelKey: "actual-key"}, &model.LogicalModel{ID: "logical-image", Code: "image-code", Capability: "image"}, &model.LogicalModel{ID: "text", Code: "text-code", Capability: "text"}, &model.LogicalModel{ID: "archived", Code: "archived-code", Capability: "image", ArchivedAt: &archived}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var saved struct {
		Data struct {
			Group service.UserGroupView `json:"group"`
		} `json:"data"`
	}
	created := call("POST", base, body(promo), cookie, 200)
	if err := json.Unmarshal([]byte(created), &saved); err != nil || saved.Data.Group.ID == "" || saved.Data.Group.FreeImagePromotion == nil {
		t.Fatalf("create contract: %s (%v)", created, err)
	}
	path := base + "/" + saved.Data.Group.ID
	call("PATCH", path, body(""), cookie, 200)
	for _, invalid := range []string{"{}", `[]`, strings.Replace(promo, "logical-image", "image-code", 1), strings.Replace(promo, "logical-image", "archived", 1), strings.Replace(promo, "logical-image", "text", 1), strings.Replace(promo, "channel-image", "private-image", 1), strings.Replace(promo, "channel-image", "actual-key", 1), strings.Replace(promo, `"channel-image"`, `"channel-image","channel-image"`, 1), strings.Replace(promo, "2026-12-02", "2026-12-01", 1), strings.Replace(promo, "10:00:00+08:00", "10:00:00", 1), strings.Replace(promo, `"logicalModelIds":["logical-image"]`, `"enabled":false`, 1)} {
		call("PATCH", path, body(invalid), cookie, 400)
	}
	list := call("GET", base, "", cookie, 200)
	if !strings.Contains(list, `"channelModelIds":["channel-image"]`) || !strings.Contains(list, `"logicalModelIds":["logical-image"]`) || !strings.Contains(list, "2026-12-01T02:00:00Z") {
		t.Fatalf("lost normalized promotion: %s", list)
	}
	if response := call("PATCH", path, body("null"), cookie, 200); !strings.Contains(response, `"freeImagePromotion":null`) {
		t.Fatalf("failed to clear: %s", response)
	}
	call("DELETE", path, "", cookie, 200)
	if list := call("GET", base, "", cookie, 200); strings.Contains(list, saved.Data.Group.ID) {
		t.Fatalf("deleted group present: %s", list)
	}
}
