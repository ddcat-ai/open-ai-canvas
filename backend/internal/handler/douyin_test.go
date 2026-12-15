package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestDouyinAnalysisPriceHTTP(t *testing.T) {
	router, svc, db, _ := newDiscoverHandlerTestRouter(t)
	registerDouyin(router.Group("/api"), svc)
	RegisterVideoReplicationAdminRoutes(router.Group("/api"), svc)
	for _, row := range []any{
		&model.User{ID: "admin", Username: "price-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		&model.User{ID: "user", Username: "price-user", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.DouyinVideo{ID: "123", Board: 1001},
		&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"videoWorkbenchEnabled":false}`},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin, user := testSessionCookie(t, db, "admin"), testSessionCookie(t, db, "user")
	const settings = "/api/admin/video-replication"
	const quote = "/api/shop/douyin/analysis-price"
	const analyze = "/api/shop/douyin/1001/123/analyze?video=1&reportVersion=2&submissionId=price-check"
	request := func(cookie *http.Cookie, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != status {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, out.Code, status, out.Body.String())
		}
		return out.Body.String()
	}
	checkPrice := func(want float64) {
		t.Helper()
		var response struct {
			Data struct{ HotAnalysisCredits *float64 }
		}
		body := request(user, "GET", quote, "", 200)
		if err := json.Unmarshal([]byte(body), &response); err != nil || response.Data.HotAnalysisCredits == nil || *response.Data.HotAnalysisCredits != want {
			t.Fatalf("expected price %v, got %s", want, body)
		}
	}
	request(nil, "GET", quote, "", 401)
	request(user, "PUT", settings, `{"hotAnalysisCredits":0}`, 403)
	checkPrice(0.5)
	for _, price := range []string{"-1", "10001", "0.0000001"} {
		request(admin, "PUT", settings, `{"hotAnalysisCredits":`+price+`}`, 400)
	}
	checkPrice(0.5)
	request(admin, "PUT", settings, `{"hotAnalysisCredits":0}`, 200)
	request(admin, "PUT", settings, `{"maxVideoMB":100}`, 200)
	checkPrice(0)
	request(admin, "PUT", settings, `{"hotAnalysisCredits":1.25,"viralRecognizeCredits":2}`, 200)
	checkPrice(1.25)
	for _, body := range []string{`{}`, `{"confirmedCredits":0}`, `{"confirmedCredits":0.5}`} {
		if !strings.Contains(request(user, "POST", analyze, body, 409), "hot_analysis_price_changed") {
			t.Fatal("missing price conflict reason")
		}
	}
	if !strings.Contains(request(user, "POST", analyze, `{"confirmedCredits":1.25}`, 400), "积分不足") {
		t.Fatal("confirmed request did not reach balance check")
	}
	var count int64
	if err := db.Model(&model.BillingOrder{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected requests created orders: %d %v", count, err)
	}
}
