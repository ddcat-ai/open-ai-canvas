package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestEcommerceServiceKeysEncryptedOverridesAndAudit(t *testing.T) {
	s, db := mockEcommerceAgentService(t)
	if err := db.AutoMigrate(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "owner", Role: model.UserRoleAdmin}
	member := &model.User{ID: "member", Role: model.UserRoleUser}
	input := " fixture-edited "
	for _, actor := range []*model.User{nil, member} {
		if _, err := s.AdminEcommerceServices(actor); err == nil {
			t.Fatal("service status not restricted")
		}
		if err := s.UpdateEcommerceServiceKey(actor, volcService, &input); err == nil {
			t.Fatal("unauthorized save")
		}
		if err := s.UpdateEcommerceServiceKey(actor, volcService, nil); err == nil {
			t.Fatal("unauthorized removal")
		}
		if _, err := s.TestEcommerceService(context.Background(), actor, volcService, &input); err == nil {
			t.Fatal("unauthorized test")
		}
	}
	for provider, env := range ecommerceServiceEnv {
		t.Setenv(env, "fixture-server")
		if err := s.UpdateEcommerceServiceKey(admin, provider, &input); err != nil {
			t.Fatal(err)
		}
		row, err := s.repo.SystemSetting(ecommerceKeyPrefix + provider)
		if err != nil || row.UpdatedBy != admin.ID || !strings.Contains(row.ValueJSON, encryptedSettingPrefix) || strings.Contains(row.ValueJSON, "fixture-") {
			t.Fatal("unsafe stored override", err)
		}
		key, info, err := s.ecommerceServiceKey(provider)
		if err != nil || key != "fixture-edited" || info.Source != "admin" || !info.HasEnvironment || info.Unreadable {
			t.Fatal("incorrect override", err)
		}
		row.ValueJSON = `"fixture-plaintext"`
		if err := s.repo.SaveSystemSetting(row); err != nil {
			t.Fatal(err)
		}
		if key, info, err = s.ecommerceServiceKey(provider); err == nil || key != "" || !info.Unreadable {
			t.Fatal("damaged override fell back to environment")
		}
		statuses, err := s.AdminEcommerceServices(admin)
		if err != nil || len(statuses) != 3 {
			t.Fatal("admin cannot repair damaged configuration")
		}
		raw, _ := json.Marshal(statuses)
		if strings.Contains(string(raw), "fixture-") || !strings.Contains(string(raw), `"unreadable":true`) {
			t.Fatal("invalid status for damaged record")
		}
		if err := s.UpdateEcommerceServiceKey(admin, provider, nil); err != nil {
			t.Fatal(err)
		}
		if key, info, err = s.ecommerceServiceKey(provider); err != nil || key != "fixture-server" || info.Source != "environment" {
			t.Fatal("failed to restore server value")
		}
	}
	var audits []model.AdminAuditEvent
	if err := db.Find(&audits).Error; err != nil || len(audits) != 6 {
		t.Fatal("missing audit", err)
	}
	encoded, _ := json.Marshal(audits)
	if strings.Contains(string(encoded), "fixture-") {
		t.Fatal("audit disclosed credential")
	}
	if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateEcommerceServiceKey(admin, volcService, &input); err == nil {
		t.Fatal("missing audit commit guard")
	}
	if row, err := s.repo.SystemSettingOptional(ecommerceKeyPrefix + volcService); err != nil || row != nil {
		t.Fatal("write was not rolled back")
	}
}

func TestEcommerceServiceTestUsesOneReadAndNoBoardWrites(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	admin := &model.User{ID: "owner", Role: model.UserRoleAdmin}
	t.Setenv("VOLC_WEB_SEARCH_URL", "")
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	for _, tc := range []struct{ provider, host, body string }{
		{sandbaseService, "api.sandbase.ai", `{"outputs":[{"data":{"code":0,"data":{"objs":[{"item_id":"1","item_title":"#宠物"}],"page":{"page":1,"page_size":50,"total":120}}}}]}`},
		{volcService, "open.feedcoopapi.com", `{"Result":{"WebResults":[]}}`},
		{braveService, "api.search.brave.com", `{"web":{"results":[]}}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			t.Setenv(ecommerceServiceEnv[tc.provider], "fixture-server")
			current, draft := "fixture-stored", "fixture-new"
			calls := 0
			expected, body := "fixture-server", tc.body
			http.DefaultTransport = viralSearchTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				auth := req.Header.Get("Authorization") == "Bearer "+expected
				if tc.provider == braveService {
					auth = req.Header.Get("X-Subscription-Token") == expected
				}
				if !auth || req.URL.Host != tc.host || strings.Contains(req.URL.String(), "fixture-") {
					t.Fatal("unexpected outbound request")
				}
				if tc.provider == volcService {
					var params struct {
						Query string
						Count int
					}
					if json.NewDecoder(req.Body).Decode(&params) != nil || params.Query != "电子商务" || params.Count != 1 {
						t.Fatal("unexpected test query")
					}
				}
				if body == "" {
					return nil, errors.New("fixture-sensitive-transport")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			probe := func(d *string, source string) {
				t.Helper()
				n := calls
				r, err := s.TestEcommerceService(context.Background(), admin, tc.provider, d)
				if err != nil || calls != n+1 || r.Source != source || r.ElapsedMS < 0 {
					t.Fatal("invalid probe", err)
				}
			}
			probe(nil, "environment")
			if err := s.UpdateEcommerceServiceKey(admin, tc.provider, &current); err != nil {
				t.Fatal(err)
			}
			expected = draft
			probe(&draft, "draft")
			expected = current
			probe(nil, "admin")
			if calls != 3 {
				t.Fatal("unexpected additional external requests")
			}
			for _, body = range []string{"", `{}`, `{"ResponseMetadata":{"Error":{"Code":"fixture-sensitive"}},"message":"fixture-sensitive"}`} {
				n := calls
				r, err := s.TestEcommerceService(context.Background(), admin, tc.provider, nil)
				if err == nil || r != nil || strings.Contains(err.Error(), "fixture-") || calls != n+1 {
					t.Fatal("invalid response accepted, retried or exposed")
				}
			}
		})
	}
	stats, err := s.repo.DouyinStats()
	rows, readErr := s.repo.DouyinBoard(1001)
	if err != nil || readErr != nil || stats.Calls != 0 || len(rows) > 0 {
		t.Fatal("connectivity test modified collection state")
	}
	var events []model.AdminAuditEvent
	if err := db.Where("action = ?", "ecommerce_service.test").Find(&events).Error; err != nil || len(events) != 18 {
		t.Fatal("missing audit attempts", err)
	}
	for _, event := range events {
		if strings.Contains(event.MetadataJSON, "fixture-") {
			t.Fatal("test audit includes sensitive data")
		}
	}
}

func TestEcommerceServiceSavedKeysReachBusinessCalls(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	actor := &model.User{ID: "owner", Role: model.UserRoleAdmin}
	for _, env := range ecommerceServiceEnv {
		t.Setenv(env, "")
	}
	t.Setenv("VOLC_WEB_SEARCH_URL", "")
	if err := db.Create(&model.DouyinSetting{ID: 1, Board: 1001, MaxPages: 1, IntervalHours: 24}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfigureDouyin(1001, 1, true, 24); err == nil {
		t.Fatal("enabled without credentials")
	}
	save := func(provider, input string) {
		t.Helper()
		if err := s.UpdateEcommerceServiceKey(actor, provider, &input); err != nil {
			t.Fatal(err)
		}
	}
	save(sandbaseService, "fixture-sand")
	if _, err := s.ConfigureDouyin(1001, 1, true, 24); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateEcommerceServiceKey(actor, sandbaseService, nil); err == nil {
		t.Fatal("removed only active scheduler credential")
	}
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: ecommerceKeyPrefix + sandbaseService, ValueJSON: `"broken"`}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfigureDouyin(1001, 1, false, 24); err != nil {
		t.Fatal("must be able to turn off collection with an unreadable key", err)
	}
	save(sandbaseService, "fixture-sand")
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	var searches atomic.Int32
	volcKey := "fixture-volc-" + newID()
	today := time.Now().UTC().Format("2006-01-02")
	http.DefaultTransport = viralSearchTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Host {
		case "api.sandbase.ai":
			if req.Header.Get("Authorization") != "Bearer fixture-sand" {
				t.Error("wrong SandBase key")
			}
			body = `{"outputs":[{"data":{"code":0,"data":{"objs":[{"item_id":"12","item_title":"#宠物"}],"page":{"page":1,"page_size":50,"total":1}}}}]}`
		case "open.feedcoopapi.com":
			searches.Add(1)
			if req.Header.Get("Authorization") != "Bearer "+volcKey {
				t.Error("wrong Volc key")
			}
			body = `{"Result":{"WebResults":[{"Title":"案例","Url":"https://www.douyin.com/video/1","PublishTime":"` + today + `"}]}}`
		case "api.search.brave.com":
			if req.Header.Get("X-Subscription-Token") != "fixture-brave" {
				t.Error("wrong Brave key")
			}
			body = `{"web":{"results":[{"title":"趋势","url":"https://www.douyin.com/video/11","page_age":"` + today + `"}]}}`
		default:
			t.Error("unexpected search host")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := context.Background()
	if _, err := s.SyncDouyin(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateEcommerceServiceKey(actor, sandbaseService, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncDouyin(ctx, false); err == nil {
		t.Fatal("removed key still available")
	}
	opts := &ViralPlanOptions{Mode: "studio", WebSearch: true}
	draft := EcommerceDraft{ProductName: "测试杯", WebSearch: true, Platform: "taobao"}
	for round := 1; round <= 2; round++ {
		save(volcService, volcKey)
		if got := s.searchEcommerceDetailBenchmarks(ctx, draft); got.Status != "found" {
			t.Fatal("detail search unavailable")
		}
		if got := s.searchViralStudioTrendsWithStyle(ctx, opts, "水杯", "抖音", ""); got.Status != "found" {
			t.Fatal("studio search unavailable")
		}
		if searches.Load() != int32(round*6) {
			t.Fatal("stale credential cache")
		}
		volcKey += "-rotated"
	}
	save(braveService, "fixture-brave")
	if got, err := s.viralTrendContext(ctx, ViralInsight{Name: "杯子"}, opts, "抖音"); err != nil || !strings.Contains(got, "趋势") {
		t.Fatal("Brave search unavailable", err)
	}
}
