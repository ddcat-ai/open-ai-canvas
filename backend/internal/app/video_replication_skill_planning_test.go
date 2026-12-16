package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationSkillsPlanningWire(t *testing.T) {
	f := newVideoReplicationCostFixture(t)
	if err := f.db.Model(&model.ModelChannel{}).Where("id = ?", "ch-1").Updates(map[string]any{"api_key": "fixture-key", "api_format": "openai"}).Error; err != nil {
		t.Fatal(err)
	}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "vision-test")
	profile.Text.References.MaxImages, profile.Text.References.MaxVideos = 16, 1
	if err := f.db.Model(&model.ChannelModel{}).Where("id = ?", "cm-text").Updates(map[string]any{"protocol": model.ChannelInterfaceChatCompletion, "capability_config_json": mustEncodeModelCapabilityConfig(t, profile)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"cm-text"}}`}); err != nil {
		t.Fatal(err)
	}
	pixels, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/N3sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.svc.dataDir, "resources")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "toy.png"), pixels, 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.Resource{ID: "toy", UserID: "owner", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png", Provider: "local", ObjectKey: "toy.png", Size: int64(len(pixels))}).Error; err != nil {
		t.Fatal(err)
	}

	sample := VideoReplicationStructure{SourceHintRole: "source", SourceLook: "瓢虫灯", NewSubject: "白色独角兽", Segments: []VideoReplicationStructureSegment{{Index: 1, Presence: "hero", Source: "前景地面瓢虫", Packaging: true}}}
	zero, one := 0, 1
	sample.Segments[0].Placements = []replicationPlacement{
		{1, "product", "surface", &zero, "成人手中", "旧盒图文", "无字新盒"},
		{2, "product", "visible", &one, "盒中", "旧部件", "托起小马"},
		{3, "product", "visible", &one, "地面", "旧外壳", "轻触按钮点亮"},
		{4, "product", "visible", &one, "前景地面", "投影和光束", "原位一只小马面向受光区"},
	}
	sample.Segments[0].Functions = replicationFunctionFixture(3)
	sample.Segments[0].Physical = []replicationPhysicalPlan{
		{2, "俯视", "俯视", "内托承托底部", "四足和侧面按钮可见", "掀盖并托起", "none", "matched"},
		{3, "正面", "正面", "四足着地", "手指触及侧面按钮", "按下后亮灯", "light", "adapted"},
		{4, "背面", "背面", "前景木地板承托", "嘴前出光口向远处", "原位照向地面", "projection", "matched"},
	}
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if f.calls.Load() == 1 {
			for _, s := range []string{"placements", "cuts", "手上", "9500", "productEffect=projection", "functions", "彩虹桥", "origin", "physical", "sourceView"} {
				if !strings.Contains(string(data), s) {
					t.Errorf("structure request missed %s", s)
				}
			}
			videoReplicationVoiceBudgetReply(w, sample)
			return
		}
		for _, s := range []string{"单件原物只换一件", "前景地面", "原位一只小马", "placements", "Seedance 2.0 视频复刻", "彩虹桥", "背向镜头", "内托承托底部"} {
			if !strings.Contains(string(data), s) {
				t.Errorf("planner request missed %s", s)
			}
		}
		videoReplicationVoiceBudgetReply(w, VideoReplicationStoryboard{Shots: []VideoReplicationShot{{Prompt: "举盒，开箱，轻触按钮，前景一只小马向地面投出彩虹桥动画"}}})
	})
	assets := []model.VideoReplicationAsset{{ID: "toy-asset", Category: model.VideoReplicationAssetProductImage, ResourceID: "toy", IsPrimary: true}, {ID: "source", Category: model.VideoReplicationAssetReferenceVideo, ResourceID: "sample", DurationMs: 15000, IsPrimary: true}}
	v := VideoReplicationVideoAnalysis{DurationMs: 15000}
	var start int64
	for _, end := range []int64{3300, 6400, 9500, 15000} {
		v.Shots = append(v.Shots, VideoReplicationSourceShot{StartMs: start, EndMs: end, KeyframeResourceID: "toy", ProductDisplay: "商品互动"})
		start = end
	}
	v.Shots[2].ProductEffect, v.Shots[3].ProductEffect = "light", "projection"
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{v}, Product: map[string]any{"appearance": "彩虹独角兽"}}
	p := VideoReplicationParameters{Workspace: "video", ReplaceMode: "product", SubjectHint: "瓢虫灯", Auto: true, AudioMode: "mute", TargetSeconds: 15, SegmentSeconds: 15, ShotSeconds: []int{15}, Model: "seedance2.0-fast-Y", ReferenceMode: "reference", MaxReferenceVideos: 3, MaxReferenceVideoSeconds: 15, MaxVideoTasks: 1}
	b, err := f.svc.planVideoReplicationAutoStoryboard(context.Background(), f.cfg("vision-test"), &model.VideoReplicationProject{ID: "proj-1", UserID: "owner", VideoType: "product"}, p, assets, a)
	if err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != 2 || len(b.Shots) != 1 || len(a.Structure.Skills) != 1 || len(a.Structure.Segments[0].Placements) != 4 {
		t.Fatal("lost the four cuts of a single task")
	}
	raw, _ := json.Marshal(a)
	saved := videoReplicationSavedAnalysis(&model.VideoReplicationProject{AnalysisJSON: string(raw)})
	prompt, err := replicationPlacementTimeline(saved, "product", videoReplicationTarget{sourceEndMs: 15000})
	if err != nil || !strings.Contains(prompt, "原位一只小马面向受光区") || strings.Contains(prompt, "清除投影和光束") {
		t.Fatal(err, prompt)
	}
	effects, err := replicationFunctionTimeline(saved, b, videoReplicationTarget{sourceEndMs: 15000})
	if err != nil || !strings.Contains(effects, "9.500–15.000秒 投影成像") || !strings.Contains(effects, "彩虹桥") {
		t.Fatal(err, effects)
	}
}
