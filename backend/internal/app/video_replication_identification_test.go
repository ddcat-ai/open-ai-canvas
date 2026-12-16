package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoReplicationIdentificationWithMedia(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	f := newVideoReplicationCostFixture(t)
	db := f.db
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&model.AgentStorageUsage{}))
	must(db.Create(&model.AgentStorageUsage{UserID: "owner"}).Error)
	must(db.Model(&model.ModelChannel{}).Where("id=?", "ch-1").Updates(map[string]any{"api_key": "fixture-key", "api_format": "openai"}).Error)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "vision-test")
	profile.Text.References.MaxImages = 6
	must(db.Model(&model.ChannelModel{}).Where("id=?", "cm-text").Updates(map[string]any{"protocol": model.ChannelInterfaceChatCompletion, "capability_config_json": mustEncodeModelCapabilityConfig(t, profile)}).Error)
	must(f.svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"cm-text"}}`}))
	must(f.svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true}`}))
	dir := filepath.Join(f.svc.dataDir, "resources")
	must(os.MkdirAll(dir, 0700))
	clip := filepath.Join(dir, "misleading-name.mp4")
	makeReplicationClip(t, bin, clip, 5, 2, false)
	must(extractVideoReplicationFrame(context.Background(), bin, clip, 200, filepath.Join(dir, "fake-product.jpg")))
	for _, r := range []model.Resource{
		{ID: "clip", UserID: "owner", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "misleading-name.mp4", MimeType: "video/mp4"},
		{ID: "photo", UserID: "owner", Kind: "image", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "fake-product.jpg", MimeType: "image/jpeg"},
	} {
		must(db.Create(&r).Error)
	}
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var images []string
		prompt := ""
		for _, msg := range req.Messages {
			var parts []struct {
				Type, Text string
				Image      struct{ URL string } `json:"image_url"`
			}
			if json.Unmarshal(msg.Content, &parts) != nil {
				continue
			}
			for _, p := range parts {
				if p.Type == "text" {
					prompt += p.Text
				}
				if p.Type == "image_url" {
					images = append(images, p.Image.URL)
				}
			}
		}
		if strings.Contains(prompt, "misleading") || strings.Contains(prompt, "fake-product") {
			t.Error("filename reached model")
		}
		result := map[string]any{"clear": true, "name": "瓢虫投影灯"}
		switch f.calls.Load() {
		case 1:
			if !strings.Contains(prompt, "共同品类") || len(images) != 6 || !strings.Contains(prompt, "红框定位") {
				t.Errorf("images %d prompt %s", len(images), prompt)
				return
			}
			for i, idx := range []int{0, 1, 5} {
				data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(images[idx], "data:image/jpeg;base64,"))
				if err != nil {
					t.Error(err)
					return
				}
				img, err := jpeg.Decode(bytes.NewReader(data))
				if err != nil {
					t.Error(err)
					return
				}
				point := img.Bounds().Max.Div(2)
				if i == 0 {
					point.X = img.Bounds().Dx()/4 + 1
				}
				red, green, blue, _ := img.At(point.X, point.Y).RGBA()
				if (i == 0 && red < 42000) || (i == 1 && blue < 45000) || (i == 2 && green < 22000) {
					t.Errorf("frame %d wrong color %d %d %d", idx, red, green, blue)
				}
			}
		case 2:
			if len(images) != 1 || !strings.Contains(prompt, "只识别主要展示的服装") {
				t.Errorf("apparel: %s %d", prompt, len(images))
			}
			result["name"] = "长袖衬衫"
		case 3:
			result["clear"] = false
		case 4:
			result["name"] = "夹克"
		default:
			t.Errorf("extra upstream call")
		}
		videoReplicationVoiceBudgetReply(w, result)
	})
	src := VideoReplicationIdentificationInput{Kind: "source", ResourceID: "clip", TrimStartMs: 2000, TrimEndMs: 8000, RegionFrameMs: 2500, Regions: []VideoReplicationRegion{{X: .25, Y: .25, W: .5, H: .5}}}
	product := VideoReplicationIdentificationInput{Kind: "product", ResourceID: "photo", Apparel: true}
	identify := func(input VideoReplicationIdentificationInput, want string) {
		t.Helper()
		name, err := f.svc.IdentifyVideoReplicationProduct(context.Background(), "owner", input)
		if err != nil || name != want {
			t.Fatalf("name=%q want=%q err=%v", name, want, err)
		}
	}
	identify(src, "瓢虫投影灯")
	identify(src, "瓢虫投影灯")
	identify(product, "长袖衬衫")
	product.Apparel = false
	identify(product, "")
	identify(product, "夹克")
	if f.calls.Load() != 4 {
		t.Fatal(f.calls.Load())
	}
	if _, err := f.svc.IdentifyVideoReplicationProduct(context.Background(), "other", src); err == nil {
		t.Fatal("cached name leaked")
	}
	for _, bad := range []VideoReplicationIdentificationInput{{Kind: "product", ResourceID: "clip"}, {Kind: "source", ResourceID: "photo"}, {Kind: "source", ResourceID: "clip", TrimStartMs: 1000, TrimEndMs: 7000, RegionFrameMs: 999, Regions: src.Regions}} {
		if _, err := f.svc.IdentifyVideoReplicationProduct(context.Background(), "owner", bad); err == nil {
			t.Fatal("invalid request accepted")
		}
	}
	if len(f.logs(t)) != 4 || len(f.orders(t)) != 4 {
		t.Fatalf("missing metering: logs %d orders %d", len(f.logs(t)), len(f.orders(t)))
	}
	var balance model.CreditAccount
	must(db.First(&balance, "user_id = ?", "owner").Error)
	if balance.AvailableMicrocredits != 1000000 {
		t.Fatalf("user charged: %d", balance.AvailableMicrocredits)
	}
	for _, v := range []any{&model.CreditLedgerEntry{}, &model.Task{}} {
		var n int64
		must(db.Model(v).Count(&n).Error)
		if n != 0 {
			t.Fatalf("unexpected %T count %d", v, n)
		}
	}
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	src.Apparel = true
	go func() { _, err := f.svc.IdentifyVideoReplicationProduct(ctx, "owner", src); done <- err }()
	select {
	case <-started:
	case <-time.After(12 * time.Second):
		t.Fatal("no request")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation delayed")
	}
	for until := time.Now().Add(3 * time.Second); len(replicationIdentifySlots) > 0 && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
	}
	if len(replicationIdentifySlots) != 0 {
		t.Fatal("slot not released")
	}
}

func TestVideoReplicationIdentificationEmptyOnUnclear(t *testing.T) {
	for _, raw := range []string{"左边毛衣", "第一瓶洗发水", "两件外套", "红色玩偶", "蓝色裤子", "未知商品", "疑似纸杯", "不确定", "无法判断", "http://example.com", "shoes", "长款商品名称超过十个汉字", "商品\n名称", "甲和乙，无法确定"} {
		if got := replicationIdentifiedName(raw, 10); got != "" {
			t.Fatalf("unsafe name %q", got)
		}
	}
}
