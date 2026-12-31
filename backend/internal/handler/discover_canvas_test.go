package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newDiscoverHandlerTestRouter(t *testing.T) (*gin.Engine, *service.Service, *gorm.DB, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, ".settings-key"), []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dataDir)
	ConfigureRuntime(svc)
	t.Cleanup(func() { ConfigureRuntime(nil); svc.Close() })
	router := gin.New()
	api := router.Group("/api")
	RegisterFeatureAvailabilityRoutes(api, svc)
	RegisterDiscoverCanvasRoutes(api, svc)
	return router, svc, db, dataDir
}

func testSessionCookie(t *testing.T, db *gorm.DB, userID string) *http.Cookie {
	t.Helper()
	sessionID := "sess-" + userID
	session := model.AuthSession{
		ID:        sessionID,
		UserID:    userID,
		TokenHash: auth.HashToken("discover-test-token"),
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := db.Create(&session).Error; err != nil {
		t.Fatalf("create auth session: %v", err)
	}
	return &http.Cookie{Name: service.SessionCookieName, Value: sessionID + ".discover-test-token"}
}

func TestDiscoverCanvasAndPublicHomeHallHTTPRoutes(t *testing.T) {
	router, _, db, dataDir := newDiscoverHandlerTestRouter(t)

	admin := &model.User{ID: "admin-http", Username: "admin_http", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "user-http", Username: "user_http", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{admin, user} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	adminCookie := testSessionCookie(t, db, admin.ID)
	userCookie := testSessionCookie(t, db, user.ID)

	// 1. 匿名请求 /api/public/home-hall 默认返回 inspirations
	req := httptest.NewRequest(http.MethodGet, "/api/public/home-hall", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /api/public/home-hall = %d %s", res.Code, res.Body.String())
	}
	var homeHallResp struct {
		Code int `json:"code"`
		Data struct {
			HomeHallMode string `json:"homeHallMode"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &homeHallResp); err != nil || homeHallResp.Data.HomeHallMode != platform.HomeHallModeInspirations {
		t.Fatalf("unexpected initial home-hall payload: %s", res.Body.String())
	}

	// 2. 管理员切换为 both 模式，匿名立即读取生效
	patchBody, _ := json.Marshal(map[string]any{"homeHallMode": platform.HomeHallModeBoth})
	req = httptest.NewRequest(http.MethodPatch, "/api/admin/settings/features", bytes.NewReader(patchBody))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(adminCookie)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("PATCH features = %d %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/public/home-hall", nil)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if err := json.Unmarshal(res.Body.Bytes(), &homeHallResp); err != nil || homeHallResp.Data.HomeHallMode != platform.HomeHallModeBoth {
		t.Fatalf("expected updated homeHallMode=both, got %s", res.Body.String())
	}

	// 3. 准备源资源与源画布，非管理员尝试上架被拒绝（403）
	pngHeader := []byte("\x89PNG\r\n\x1a\nfake-png-body-1234567890")
	objectKey := "users/admin-http/real.png"
	fullPath := filepath.Join(dataDir, "resources", filepath.FromSlash(objectKey))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, pngHeader, 0o644); err != nil {
		t.Fatal(err)
	}
	realRes := &model.Resource{
		ID:        "res-http-real",
		UserID:    admin.ID,
		Kind:      "image",
		Status:    model.ResourceStatusReady,
		Provider:  "local",
		ObjectKey: objectKey,
		MimeType:  "image/png",
		Size:      int64(len(pngHeader)),
		Width:     800,
		Height:    1200,
	}
	if err := db.Create(realRes).Error; err != nil {
		t.Fatal(err)
	}
	srcCanvas := &model.CanvasProject{
		ID:          "canvas-http-src",
		UserID:      admin.ID,
		Title:       "HTTP 模板源画布",
		PayloadJSON: `{"id":"canvas-http-src","title":"HTTP 模板源画布","nodes":[{"id":"n1","type":"image","title":"首帧","position":{"x":0,"y":0},"width":300,"height":400,"metadata":{"storageKey":"resource:` + realRes.ID + `"}}],"connections":[]}`,
		Revision:    1,
	}
	if err := db.Create(srcCanvas).Error; err != nil {
		t.Fatal(err)
	}

	createPayload, _ := json.Marshal(map[string]any{
		"sourceCanvasId": srcCanvas.ID,
		"title":          "HTTP 发现模板",
		"category":       "短剧分镜",
		"publishNow":     true,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/admin/discover/canvases", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(userCookie)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin publish, got %d %s", res.Code, res.Body.String())
	}

	// 4. 管理员上架发现画布
	req = httptest.NewRequest(http.MethodPost, "/api/admin/discover/canvases", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(adminCookie)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("admin create discover = %d %s", res.Code, res.Body.String())
	}
	var createResp struct {
		Code int `json:"code"`
		Data struct {
			Item service.DiscoverCanvasItem `json:"item"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &createResp); err != nil || createResp.Data.Item.ID == "" {
		t.Fatalf("unexpected create response: %s", res.Body.String())
	}
	discoverID := createResp.Data.Item.ID

	// 5. 匿名访客浏览列表、详情与资源文件
	req = httptest.NewRequest(http.MethodGet, "/api/public/discover/canvases?category=短剧分镜", nil)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte("HTTP 发现模板")) {
		t.Fatalf("public list failed: %d %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/public/discover/canvases/"+discoverID, nil)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte("/api/public/discover/canvases/"+discoverID+"/resources/"+realRes.ID+"/file")) {
		t.Fatalf("public detail failed: %d %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/public/discover/canvases/"+discoverID+"/resources/"+realRes.ID+"/file", nil)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !bytes.Equal(res.Body.Bytes(), pngHeader) {
		t.Fatalf("public resource delivery failed: %d len=%d body=%s", res.Code, res.Body.Len(), res.Body.String())
	}

	// 6. 普通登录用户点赞与方案 A 一键同款深拷贝
	req = httptest.NewRequest(http.MethodPost, "/api/discover/canvases/"+discoverID+"/like", nil)
	req.AddCookie(userCookie)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte(`"liked":true`)) {
		t.Fatalf("like failed: %d %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/discover/canvases/"+discoverID+"/clone", nil)
	req.AddCookie(userCookie)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("clone failed: %d %s", res.Code, res.Body.String())
	}
	var cloneResp struct {
		Code int `json:"code"`
		Data struct {
			Clone service.DiscoverCloneStatus `json:"clone"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &cloneResp); err != nil || cloneResp.Data.Clone.Status != "succeeded" || cloneResp.Data.Clone.NewCanvasID == "" {
		t.Fatalf("unexpected clone response: %s", res.Body.String())
	}
}

func TestDiscoverCanvasStandaloneCoverDelivery(t *testing.T) {
	router, _, db, _ := newDiscoverHandlerTestRouter(t)
	admin := model.User{ID: "cover-admin", Username: "cover_admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	cookie := testSessionCookie(t, db, admin.ID)
	source := model.CanvasProject{
		ID: "cover-source", UserID: "canvas-author", Title: "封面测试画布",
		PayloadJSON: `{"nodes":[],"connections":[]}`,
	}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://cos.ap-shanghai.myqcloud.com"
	const cdn = "https://media.example.com"
	const bucket = "test-bucket-1250000000"
	setting := model.SystemSetting{Key: "oss", ValueJSON: `{"enabled":true,"provider":"tencent","endpoint":"` + endpoint + `","bucket":"` + bucket + `","cdnBaseUrl":"` + cdn + `","accessKeyId":"fixture-id","accessKeySecret":"fixture-secret","delivery":{"cdnAuthMode":"public","requireCDN":true}}`}
	if err := db.Create(&setting).Error; err != nil {
		t.Fatal(err)
	}
	cover := model.Resource{
		ID: "cover-image", UserID: admin.ID, Kind: "image", Status: model.ResourceStatusReady,
		Provider: "tencent", Endpoint: endpoint, Bucket: bucket,
		ObjectKey: "users/cover-admin/image/cover.png", MimeType: "image/png",
	}
	unrelated := cover
	unrelated.ID = "unrelated-image"
	unrelated.ObjectKey = "users/cover-admin/image/unrelated.png"
	private := cover
	private.ID = "private-image"
	private.UserID = source.UserID
	private.ObjectKey = "users/canvas-author/image/private.png"
	for _, resource := range []*model.Resource{&cover, &unrelated, &private} {
		if err := db.Create(resource).Error; err != nil {
			t.Fatal(err)
		}
	}

	request := func(method, path, body string, auth *http.Cookie, wantStatus int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth != nil {
			req.AddCookie(auth)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != wantStatus {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, res.Code, wantStatus, res.Body.String())
		}
		return res
	}
	readItem := func(res *httptest.ResponseRecorder) service.DiscoverCanvasItem {
		t.Helper()
		var response struct {
			Data struct {
				Item service.DiscoverCanvasItem `json:"item"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil || response.Data.Item.ID == "" {
			t.Fatalf("missing discover item: %s", res.Body.String())
		}
		return response.Data.Item
	}
	const adminPath = "/api/admin/discover/canvases"
	const publicPath = "/api/public/discover/canvases"
	item := readItem(request(http.MethodPost, adminPath, `{"sourceCanvasId":"`+source.ID+`","publishNow":true}`, cookie, http.StatusOK))
	request(http.MethodPatch, adminPath+"/"+item.ID, `{"coverResourceId":"`+private.ID+`"}`, cookie, http.StatusBadRequest)
	if err := db.Model(&model.DiscoverCanvas{}).Where("id = ?", item.ID).Update("cover_resource_id", private.ID).Error; err != nil {
		t.Fatal(err)
	}
	request(http.MethodGet, publicPath+"/"+item.ID+"/resources/"+private.ID+"/file", "", nil, http.StatusNotFound)
	updated := readItem(request(http.MethodPatch, adminPath+"/"+item.ID, `{"coverResourceId":"`+cover.ID+`"}`, cookie, http.StatusOK))
	coverPath := publicPath + "/" + item.ID + "/resources/" + cover.ID + "/file"
	if updated.CoverURL != coverPath || updated.AssetCount != 0 {
		t.Fatalf("unexpected cover URL or snapshot stats: %+v", updated)
	}
	list := request(http.MethodGet, publicPath, "", nil, http.StatusOK)
	if !bytes.Contains(list.Body.Bytes(), []byte(coverPath)) {
		t.Fatalf("public list did not return the cover URL: %s", list.Body.String())
	}
	res := request(http.MethodGet, coverPath, "", nil, http.StatusTemporaryRedirect)
	if location := res.Header().Get("Location"); location != cdn+"/"+cover.ObjectKey {
		t.Fatalf("cover redirect = %q", location)
	}
	request(http.MethodGet, publicPath+"/"+item.ID+"/resources/"+unrelated.ID+"/file", "", nil, http.StatusNotFound)
	refreshed := readItem(request(http.MethodPatch, adminPath+"/"+item.ID, `{"refreshSnapshot":true}`, cookie, http.StatusOK))
	if refreshed.CoverURL != coverPath || refreshed.AssetCount != 0 {
		t.Fatalf("refresh changed the cover or snapshot stats: %+v", refreshed)
	}

	draft := readItem(request(http.MethodPost, adminPath, `{"sourceCanvasId":"`+source.ID+`","coverResourceId":"`+cover.ID+`"}`, cookie, http.StatusOK))
	request(http.MethodGet, publicPath+"/"+draft.ID+"/resources/"+cover.ID+"/file", "", nil, http.StatusNotFound)
	request(http.MethodGet, draft.CoverURL, "", cookie, http.StatusTemporaryRedirect)
}
