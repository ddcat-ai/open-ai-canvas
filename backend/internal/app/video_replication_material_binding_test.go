package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationIdentificationMaterialMedia(t *testing.T) {
	requireVideoReplicationFFmpeg(t)
	f := newVideoReplicationCostFixture(t)
	db := f.db
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&model.AgentStorageUsage{}, &model.VideoReplicationAsset{}))
	must(db.Create(&model.AgentStorageUsage{UserID: "owner"}).Error)
	must(db.Model(&model.ModelChannel{}).Where("id=?", "ch-1").Updates(map[string]any{"api_key": "fixture-key", "api_format": "openai"}).Error)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "vision-test")
	profile.Text.References.MaxImages = 6
	must(db.Model(&model.ChannelModel{}).Where("id=?", "cm-text").Updates(map[string]any{"protocol": model.ChannelInterfaceChatCompletion, "capability_config_json": mustEncodeModelCapabilityConfig(t, profile)}).Error)
	must(f.svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"cm-text"}}`}))
	must(f.svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true}`}))
	dir := filepath.Join(f.svc.dataDir, "resources")
	must(os.MkdirAll(dir, 0700))
	categories := []string{model.VideoReplicationAssetPackagingImage, model.VideoReplicationAssetProductDetailImage, model.VideoReplicationAssetProductImage}
	colors := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
	names := []string{"红色彩盒", "绿色说明卡", "蓝色机身"}
	roles := []string{"packaging", "card", "body"}
	var assets []model.VideoReplicationAsset
	for i, category := range categories {
		id := fmt.Sprint(i)
		file := id + ".jpg"
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				img.Set(x, y, colors[i])
			}
		}
		fd, err := os.Create(filepath.Join(dir, file))
		must(err)
		must(jpeg.Encode(fd, img, nil))
		must(fd.Close())
		must(db.Create(&model.Resource{ID: "r" + id, UserID: "owner", Kind: "image", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: file, MimeType: "image/jpeg"}).Error)
		asset := model.VideoReplicationAsset{ID: "a" + id, UserID: "owner", ProjectID: "project", Category: category, ResourceID: "r" + id}
		must(db.Create(&asset).Error)
		assets = append(assets, asset)
	}
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var urls []string
		var text string
		for _, msg := range req.Messages {
			var parts []struct {
				Type, Text string
				Image      struct{ URL string } `json:"image_url"`
			}
			if json.Unmarshal(msg.Content, &parts) != nil {
				continue
			}
			for _, p := range parts {
				if p.Type == "image_url" {
					urls = append(urls, p.Image.URL)
				}
				text += p.Text
			}
		}
		if len(urls) != 1 {
			t.Errorf("images=%d", len(urls))
			return
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(urls[0], "data:image/jpeg;base64,"))
		if err != nil {
			t.Error(err)
			return
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Error(err)
			return
		}
		a, b, c, _ := img.At(30, 30).RGBA()
		idx := 0
		if b > a {
			idx = 1
		}
		if c > a && c > b {
			idx = 2
		}
		if !strings.Contains(text, categories[idx]) || !strings.Contains(text, "visualRole") {
			t.Errorf("image routed to wrong category: %d", idx)
		}
		videoReplicationVoiceBudgetReply(w, map[string]any{"product": map[string]string{"visualRole": roles[idx], "evidence": names[idx]}})
	})
	cfg, err := f.svc.videoReplicationTextConfig("owner", true)
	must(err)
	a := &VideoReplicationAnalysis{}
	must(f.svc.profileVideoReplicationAssets(context.Background(), cfg, "owner", "project", a, videoReplicationAssetViews(assets), nil, "商品名"))
	if !replicationProfilesComplete(a, assets) || a.Product["evidence"] != "蓝色机身" || f.calls.Load() != 3 {
		t.Fatalf("bad analysis %+v", a)
	}
	var rows int64
	must(db.Model(&model.VideoReplicationAsset{}).Where("profile_json<>''").Count(&rows).Error)
	if rows != 3 {
		t.Fatalf("persisted profiles: %d", rows)
	}
	refs := videoReplicationReferences("product", VideoReplicationParameters{ReferenceMode: "reference", MaxReferenceImages: 3}, assets, nil)
	must(videoReplicationValidateReferences("product", assets, refs))
	s := replicationMaterialBindings(a, refs)
	for i, n := range []string{"蓝色机身", "绿色说明卡", "红色彩盒"} {
		if len(refs) != 3 || refs[i]["resourceId"] != fmt.Sprintf("r%d", 2-i) || !strings.Contains(strings.Split(s, fmt.Sprintf("@图片%d", i+1))[1], n) {
			t.Fatalf("binding %s %+v", s, refs)
		}
	}
	if videoReplicationValidateReferences("product", assets, refs[:2]) == nil {
		t.Fatal("missing package reference permitted")
	}
	a.Materials[0] = a.Materials[1]
	if replicationProfilesComplete(a, assets) {
		t.Fatal("duplicate profiles hiding missing material")
	}
}
