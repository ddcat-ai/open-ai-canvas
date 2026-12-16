package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/app"
	"yingce/backend/internal/model"
)

func TestAdminShopClipASRHTTP(t *testing.T) {
	router, svc, db, _ := newDiscoverHandlerTestRouter(t)
	registerShopClipASR(router.Group("/api"), svc)
	for _, role := range []model.UserRole{model.UserRoleAdmin, model.UserRoleUser} {
		if err := db.Create(&model.User{ID: string(role), Username: "clip_speech_" + string(role), Role: role, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin := testSessionCookie(t, db, string(model.UserRoleAdmin))
	user := testSessionCookie(t, db, string(model.UserRoleUser))
	t.Setenv("CANVAS_SHOP_CLIP_WHISPER_BASE_URL", "")
	t.Setenv("CANVAS_WHISPER_BASE_URL", "")
	request := func(cookie *http.Cookie, method, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/shop-clips/asr", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var out struct {
			Code int `json:"code"`
		}
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil || (out.Code == 0) != (status == 200) || strings.Contains(w.Body.String(), "baseUrl") {
			t.Fatalf("%s: status=%d code=%d", method, w.Code, out.Code)
		}
		return w.Body.String()
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		request(nil, method, "{}", 401)
		request(user, method, "{}", 403)
	}
	initial := request(admin, "GET", "", 200)
	if !strings.Contains(initial, `"models":[]`) || !strings.Contains(initial, `"source":"none"`) {
		t.Fatal("unexpected empty state")
	}
	for _, body := range []string{`{}`, `null`, `{"channelModelId":"missing","language":"auto"}`, `{"channelModelId":"bad","language":"xx"}`, `{"language":"zh","baseUrl":"alternate"}`, `{}{}`, strings.Repeat("a", 1100)} {
		request(admin, "PUT", body, 400)
	}
	if request(admin, "DELETE", "", 200) != initial {
		t.Error("reset changed inherited configuration")
	}

	// 已按次定价的千问音频模型也应出现在设置列表，不能要求管理员重新配置 Token 价格。
	if err := svc.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: string(model.UserRoleAdmin), Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "asr-channel", UserID: actor.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "语音渠道", BaseURL: "https://example.com", ModelsJSON: "[]"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	const key = "qwen-audio-3.1-asr-flash"
	cm, err := svc.SaveAdminChannelModel(actor, channel.ID, "", app.ChannelModelRequest{
		ModelKey: key, ProviderModelKey: key, DisplayName: key, Capability: "audio", Protocol: "qianwenai-maas-asr",
		BillingMode: "fixed_request", PriceConfigured: true, UnitPriceMicrocredits: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	options := request(admin, "GET", "", 200)
	if !strings.Contains(options, `"id":"`+cm.ID+`"`) || !strings.Contains(options, key) || !strings.Contains(options, `"source":"none"`) {
		t.Fatalf("priced audio model missing before selection: %s", options)
	}
	selected := request(admin, "PUT", `{"channelModelId":"`+cm.ID+`","language":"auto"}`, 200)
	if !strings.Contains(selected, `"channelModelId":"`+cm.ID+`"`) || !strings.Contains(selected, `"source":"admin"`) {
		t.Fatalf("failed to select audio model: %s", selected)
	}
}
