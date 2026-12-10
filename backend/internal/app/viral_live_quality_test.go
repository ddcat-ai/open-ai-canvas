package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

// Explicit release-only acceptance. Credentials stay on the host, and all
// projects, settings, and accounting are created in a disposable SQLite DB.
// No video/image generation, production mutations, or user-credit operations.
func TestViralLiveStudioQuality(t *testing.T) {
	path := os.Getenv("CANVAS_VIRAL_LIVE_QA_FIXTURE")
	if path == "" {
		t.Skip("opt-in upstream planning acceptance")
	}
	var fixture struct {
		Channel                                              model.ModelChannel
		Planner                                              model.ChannelModel
		APIKey, SecretKey, HeadersJSON, CapabilityConfigJSON string
		Setting                                              model.SystemSetting
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("cannot read private QA fixture")
	}
	if json.Unmarshal(raw, &fixture) != nil {
		t.Fatal("invalid private QA fixture")
	}
	fixture.Channel.APIKey, fixture.Channel.SecretKey, fixture.Channel.HeadersJSON = fixture.APIKey, fixture.SecretKey, fixture.HeadersJSON
	fixture.Planner.CapabilityConfigJSON = fixture.CapabilityConfigJSON
	for _, id := range []string{"pain-solve", "demo", "store-visit", "brand-manifesto", "twist", "creative-planning"} {
		t.Run(id, func(t *testing.T) {
			svc, db, _, _ := creationTestService(t)
			for _, row := range []any{&fixture.Channel, &fixture.Planner, &fixture.Setting} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			lease := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)
			project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzing, AnalysisLeaseUntil: &lease}
			if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
				t.Fatal(err)
			}
			auto := true
			platform := "小红书"
			if id == "twist" {
				platform = "抖音"
			}
			brief := "原创24秒短片。商品外观和功能只用已给资料，不虚构保温、防漏、耐摔、材质和认证。人物与场景可以创意演绎，不冒充既有经历。"
			if id == "store-visit" {
				brief += "本片用于杯具体验店：店员接待顾客，并演示透过杯身观察余量的体验服务。门店和人物是演绎设定，不提供真实地址、价格或客户评价。"
			}
			options := &ViralPlanOptions{Mode: "studio", Format: id, Scene: viraldirector.Formats[id].Scene, Platform: platform, AutoMatch: &auto, Language: "普通话", Supplement: brief}
			asset := model.VideoReplicationAsset{ResourceID: "qa-cup", Category: model.VideoReplicationAssetProductImage, Name: "透明旋盖水杯"}
			analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: "透明旋盖水杯", Category: "日用水杯", Features: []string{"透明杯身，白色旋盖，杯内可见清水", "透明杯身可直接看到剩余水量", "可旋开杯盖后倒水"}}, Materials: []ViralMaterialAnalysis{{ResourceID: "qa-cup", Name: "图片1", Description: "【商品】透明直筒杯身与白色旋盖，可见内部剩余水量。只确认外观和旋开、倒水动作，其他产品能力均未确认。"}}}}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			var public strings.Builder
			ctx = withEcommerceOutputDelta(ctx, func(delta string) { public.WriteString(delta) })
			batch, err := svc.planViralScripts(ctx, project.UserID, project, VideoReplicationParameters{Viral: options, TargetSeconds: 24, ShotSeconds: []int{12}, Ratio: "9:16"}, []model.VideoReplicationAsset{asset}, analysis, func(stage string, _ int) { t.Log(stage) })
			out := os.Getenv("CANVAS_VIRAL_LIVE_QA_OUTPUT")
			if out != "" {
				_ = os.WriteFile(filepath.Join(out, id+".public.txt"), []byte(public.String()), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(batch.Scripts) != 1 {
				t.Fatal("missing planned script")
			}
			if err := validateViralDirection(batch.Scripts[0], batch.Inputs); err != nil {
				t.Fatal(err)
			}
			if out == "" {
				t.Fatal("QA output directory required")
			}
			data, _ := json.MarshalIndent(batch, "", "  ")
			if err := os.WriteFile(filepath.Join(out, id+".json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			t.Logf("saved %s script with %d shots, platform=%s", id, len(batch.Scripts[0].Shots), batch.Inputs.Platform)
		})
	}
}
