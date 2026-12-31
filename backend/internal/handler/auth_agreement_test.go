package handler

import (
	"net/http"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func TestLoginRejectsMissingFalseAndInvalidAgreementTypes(t *testing.T) {
	router, db, _ := profileHandlerFixture(t)
	var before int64
	if err := db.Model(&model.AuthSession{}).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"username":"profile-user","password":"old-password"}`,
		`{"username":"profile-user","password":"old-password","acceptedTerms":false}`,
		`{"username":"profile-user","password":"old-password","acceptedTerms":null}`,
		`{"username":"profile-user","password":"old-password","acceptedTerms":"true"}`,
		`{"username":"profile-user","password":"old-password","acceptedTerms":1}`,
	} {
		rec := profileRequest(router, http.MethodPost, "/api/auth/login", body, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("login body %s returned %d: %s", body, rec.Code, rec.Body.String())
		}
		for _, cookie := range rec.Result().Cookies() {
			if cookie.Name == service.SessionCookieName {
				t.Fatalf("rejected login %s issued a session cookie", body)
			}
		}
	}
	var after int64
	if err := db.Model(&model.AuthSession{}).Count(&after).Error; err != nil || after != before {
		t.Fatalf("rejected logins changed sessions: before=%d after=%d err=%v", before, after, err)
	}

	rec := profileRequest(router, http.MethodPost, "/api/auth/login", `{"username":"profile-user","password":"old-password","acceptedTerms":true}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("accepted login returned %d: %s", rec.Code, rec.Body.String())
	}
	if err := db.Model(&model.AuthSession{}).Count(&after).Error; err != nil || after != before+1 {
		t.Fatalf("accepted login sessions: before=%d after=%d err=%v", before, after, err)
	}
}

func TestAuthBindingEntrypointsRejectInvalidAgreementTypesAtJSONBoundary(t *testing.T) {
	router, _, _ := profileHandlerFixture(t)
	for _, path := range []string{"/api/auth/register", "/api/auth/verification/login"} {
		rec := profileRequest(router, http.MethodPost, path, `{"acceptedTerms":"true"}`, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s invalid type returned %d: %s", path, rec.Code, rec.Body.String())
		}
	}
}
