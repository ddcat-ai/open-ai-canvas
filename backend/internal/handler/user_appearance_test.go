package handler

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestUserAppearanceAcrossAuthenticatedSessions(t *testing.T) {
	router, _, cookie := profileHandlerFixture(t)
	RegisterUserDataRoutes(router.Group("/api"), runtimeService)
	const endpoint = "/api/user-data/appearance"
	if rec := profileRequest(router, http.MethodPatch, endpoint, `{"backgroundPresetId":"2"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous patch: %d", rec.Code)
	}
	if rec := profileRequest(router, http.MethodPatch, endpoint, `{"backgroundMediaType":"video/mp4"}`, cookie); rec.Code != http.StatusBadRequest {
		t.Fatalf("accepted read-only MIME: %d", rec.Code)
	}
	const patch = `{"backgroundPresetId":"2","darkBackgroundColor":"#111111","nightBackgroundDimmed":true,"assistantAvatar":{"choice":"orb"}}`
	if rec := profileRequest(router, http.MethodPatch, endpoint, patch, cookie); rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	rec := profileRequest(router, http.MethodGet, endpoint, "", "profile-other-session.other-token")
	var body struct {
		Code int
		Data struct {
			BackgroundPresetID    string
			DarkBackgroundColor   string
			NightBackgroundDimmed bool
			AssistantAvatar       struct{ Choice string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || body.Code != 0 || body.Data.BackgroundPresetID != "2" || body.Data.DarkBackgroundColor != "#111111" || !body.Data.NightBackgroundDimmed || body.Data.AssistantAvatar.Choice != "orb" {
		t.Fatalf("fresh session: %d %+v", rec.Code, body)
	}
}
