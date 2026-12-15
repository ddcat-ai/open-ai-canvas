package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestDouyinAnalysis(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://studio.example.com")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "不可信视频标题数组") {
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"items":[{"industry":"服装","evidence":"羽绒服"},{"industry":"宠物","evidence":"小猫"}]}`}}}})
			return
		}
		if strings.Contains(string(data), "已附视频") {
			if strings.Contains(string(data), "short-source") {
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": douyinReportFixture}}}})
				return
			}
			if !strings.Contains(string(data), "video_url") || !strings.Contains(string(data), "https://studio.example.com/api/public/resources/dy-original/file") {
				t.Error("missing video")
			}
			if strings.Contains(string(data), "测试标题") || !strings.Contains(string(data), "原片实测 147.000 秒") {
				t.Error("video evidence should use measured duration without title")
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": douyinReportFixture}}}})
			return
		}
		if !strings.Contains(string(data), "测试标题") || strings.Contains(string(data), "douyinvod") {
			t.Error("unexpected model input")
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"topic":"选题","script":"脚本","prompt":"提示","hook":"不应显示","comments":"不应显示"}`}}}})
	}))
	defer upstream.Close()
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "planner")
	profile.Text.References.MaxImages = 2
	profile.Text.References.MaxVideos = 1
	for _, v := range []any{
		&model.DouyinVideo{ID: "1", Board: 1001, Title: "测试标题", VideoURL: "https://v.douyinvod.com/video"},
		&model.Resource{ID: "dy-original", UserID: "user", Provider: "local", Kind: "video", Status: model.ResourceStatusReady, DurationMs: 147000, UploadKey: normalizedResourceUploadKey([]string{"douyin-remix:1"})},
		&model.DouyinVideo{ID: "2", Board: 1002, Rank: 1, Industry: "未分类", Title: "新款羽绒服"},
		&model.DouyinVideo{ID: "3", Board: 1002, Rank: 2, Industry: "未分类", Title: "你好"},
		&model.ModelChannel{ID: "plan-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "test"},
		&model.ChannelModel{ID: "planner-row", ChannelID: "plan-channel", ModelKey: "planner", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)},
		&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"planner-row","channelId":"plan-channel","modelKey":"planner"},"planning":{"channelModelId":"planner-row","channelId":"plan-channel","modelKey":"planner"}}`},
	} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.videoReplicationTextConfig("user", false); err != nil {
		t.Fatal(err)
	}
	result, e := s.AnalyzeDouyin(context.Background(), "user", 1001, "1", false, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(result)
	if strings.Contains(string(data), "不应显示") || !strings.Contains(string(data), "选题") {
		t.Fatal(string(data))
	}
	if _, e = s.AnalyzeDouyin(context.Background(), "user", 1001, "1", false, "", nil); e == nil {
		t.Fatal("rate")
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	setting, err := s.videoReplicationSetting()
	if err != nil {
		t.Fatal(err)
	}
	price := 1.25
	setting.HotAnalysisCredits = &price
	if _, err := s.UpdateVideoReplicationSetting(admin, setting); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CreditAccount{}).Where("user_id=?", "user").Update("available_microcredits", 3*CreditScale).Error; err != nil {
		t.Fatal(err)
	}
	s.douyin.last = nil
	result, e = s.AnalyzeDouyin(context.Background(), "user", 1001, "1", true, "custom-price", &price)
	if e != nil {
		t.Fatal(e)
	}
	data, _ = json.Marshal(result)
	if strings.Contains(string(data), "不应显示") || !strings.Contains(string(data), "水流冲过鱼块") || !strings.Contains(string(data), "保持蓝色托盘朝向") {
		t.Fatal(string(data))
	}
	if a, err := s.repo.CreditAccount("user"); err != nil || a.AvailableMicrocredits != 1750000 || a.ReservedMicrocredits != 0 {
		t.Fatalf("unexpected charge: %+v %v", a, err)
	}
	if _, err := s.billHotAnalysis("user", "bad-timeline", viralFeeMicro(price), func() (any, error) {
		return s.analyzeDouyinVideo(context.Background(), "user", "https://v.douyinvod.com/short-source", 12000)
	}); err == nil || !strings.Contains(err.Error(), "分镜不完整") {
		t.Fatalf("expected out-of-bounds report to fail before settlement, got %v", err)
	}
	if a, err := s.repo.CreditAccount("user"); err != nil || a.AvailableMicrocredits != 1750000 || a.ReservedMicrocredits != 0 {
		t.Fatalf("invalid report did not release reserved credits: %+v %v", a, err)
	}
	price = 0
	if _, err := s.UpdateVideoReplicationSetting(admin, setting); err != nil {
		t.Fatal(err)
	}
	s.douyin.last = nil
	if _, err := s.AnalyzeDouyin(context.Background(), "user", 1001, "1", true, "free-analysis", &price); err != nil {
		t.Fatal(err)
	}
	var orders int64
	if err := db.Model(&model.BillingOrder{}).Where("scene = ?", sceneHotAnalysis).Count(&orders).Error; err != nil || orders != 2 {
		t.Fatalf("free analysis created an order: %d %v", orders, err)
	}
	s.douyin.last = nil
	if _, e = s.ClassifyDouyin(context.Background(), "user", 1002); e != nil {
		t.Fatal(e)
	}
	rows, e := s.douyinRows(1002)
	if e != nil || len(rows) != 2 || rows[0].Industry != "服装" || rows[1].Industry != "未分类" {
		t.Fatal(rows, e)
	}
}

type douyinTransport func(*http.Request) (*http.Response, error)

func (f douyinTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDouyinPartialFailure(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	for _, v := range []any{&model.DouyinSetting{ID: 1, Board: 1001, MaxPages: 3}, &model.DouyinVideo{Board: 1001, ID: "88"}} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SANDBASE_API_KEY", "secret-value")
	old := sandHTTP
	defer func() { sandHTTP = old }()
	calls := 0
	sandHTTP = &http.Client{Transport: douyinTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != sandEndpoint || r.Header.Get("Authorization") != "Bearer secret-value" {
			t.Fatal("wrong endpoint or authorization")
		}
		status, body := 200, `{"outputs":[{"data":{"code":0,"data":{"objs":[{"item_id":"1","item_title":"#宠物"}],"page":{"page":1,"page_size":50,"total":120}}}}]}`
		if calls > 1 {
			status, body = 429, "secret-value"
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if _, err := s.SyncDouyin(context.Background(), true); err != nil || calls != 0 {
		t.Fatal("unexpected scheduled run")
	}
	if _, err := s.SyncDouyin(context.Background(), false); err == nil || calls != 2 {
		t.Fatal("second page failure")
	}
	if _, err := s.SyncDouyin(context.Background(), false); err == nil || calls != 2 {
		t.Fatal("cooldown")
	}
	if _, err := s.DouyinDetail(1001, "88"); err != nil {
		t.Fatal("lost snapshot")
	}
	stats, err := s.repo.DouyinStats()
	if err != nil || stats.Failed != 1 || stats.Calls != 2 || stats.Succeeded != 0 || stats.Errors[0].Problem != "SandBase HTTP 429" {
		t.Fatal("incorrect audit")
	}
}
func TestDouyinGuards(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	cfg := model.DouyinSetting{ID: 1, Board: 1001, MaxPages: 1}
	if e := db.Create(&cfg).Error; e != nil {
		t.Fatal(e)
	}
	if ok, e := s.repo.ClaimDouyin(cfg, "one", false); !ok || e != nil {
		t.Fatal(e)
	}
	if ok, _ := s.repo.ClaimDouyin(cfg, "two", false); ok {
		t.Fatal("duplicate lease")
	}
	rows := []model.DouyinVideo{{Board: 1001, Rank: 1, ID: "12", Title: "猫咪"}}
	for range 2 {
		if e := s.repo.PublishDouyin("one", 1001, rows, []string{"test"}); e != nil {
			t.Fatal(e)
		}
	}
	if e := s.repo.PublishDouyin("one", 1001, append(rows, rows...), []string{"test"}); e == nil {
		t.Fatal("duplicate write")
	}
	old, e := s.repo.DouyinBoard(1001)
	if e != nil || len(old) != 1 || old[0].ID != "12" {
		t.Fatal("lost snapshot")
	}
	for _, raw := range []string{`{}`, `{"outputs":[{"data":{"code":42}}]}`, `{"outputs":[{"data":{"code":0,"data":{"objs":[]}}}]}`} {
		if _, _, e := parseDouyin([]byte(raw), 1001, 1); e == nil {
			t.Fatal("invalid payload")
		}
	}
	if v, _ := douyinIndustry("不是宠物 #宠物店铺"); v != "未分类" {
		t.Fatal(v)
	}
	if v, _ := douyinIndustry("嗨 #萌宠"); v != "宠物" {
		t.Fatal(v)
	}
}
