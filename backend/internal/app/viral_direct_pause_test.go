package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestViralDirectAnalysisRespectsPauseAndPreservesScript(t *testing.T) {
	for _, when := range []string{"before-analysis", "during-planning", "not-paused"} {
		t.Run(when, func(t *testing.T) {
			svc, db, params, images := newViralBillingFixture(t, "fixed_request", []int{15})
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			params.TargetSeconds, params.ShotSeconds = 15, []int{15}
			params.Viral = &ViralPlanOptions{Stage: "script", Mode: "direct", Confirmed: true, Scene: "电商带货"}
			lease := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
			paramsJSON, _ := json.Marshal(params)
			project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzing, ParametersJSON: string(paramsJSON), AnalysisLeaseUntil: &lease, StoryboardJSON: `{"shots":[]}`}
			if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
				t.Fatal(err)
			}
			images[0].ID, images[0].ProjectID, images[0].UserID = newID(), project.ID, project.UserID
			if err := db.Create(&images[0]).Error; err != nil {
				t.Fatal(err)
			}
			analysisJSON, _ := json.Marshal(VideoReplicationAnalysis{
				MediaDigest: viralMediaDigest(images, params),
				Viral:       &ViralPlanAnalysis{ModelFamily: "minimax", Materials: []ViralMaterialAnalysis{{ResourceID: images[0].ResourceID, Name: "图片1", Description: "【商品】杯子"}}},
			})
			if err := svc.repo.UpdateVideoReplicationProject("user", project.ID, map[string]any{"analysis_json": string(analysisJSON)}); err != nil {
				t.Fatal(err)
			}
			pause := func() {
				t.Helper()
				if _, err := svc.PauseVideoReplication("user", project.ID, true); err != nil {
					t.Error(err)
				}
			}
			if when == "before-analysis" {
				pause()
			}
			planningCalls, reviewCalls := 0, 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				system, _, stream, _ := viralChunkRequest(t, r)
				if strings.Contains(system, "独立脚本质检员") {
					reviewCalls++
					if !strings.Contains(system, studioContinuityReview) {
						t.Error("direct review missing continuity")
					}
					viralChunkRespond(w, map[string]any{"pass": true, "issues": []any{}}, stream)
					return
				}
				if !strings.Contains(system, studioCausality) || !strings.Contains(system, studioShotContinuity) {
					t.Error("direct missing action continuity")
				}
				planningCalls++
				if when == "during-planning" {
					pause()
				}
				viralChunkRespond(w, ViralScript{Title: "杯子展示", Overview: []string{"保持杯身外观"}, Shots: []ViralScriptShot{
					{Start: 0, End: 5, Visual: "@图片1 杯子放在桌上", Performance: "无人出镜", Transition: "沿杯口推进"},
					{Start: 5, End: 10, Visual: "@图片1 杯身细节", Performance: "无人出镜", Transition: "缓慢拉远"},
					{Start: 10, End: 15, Visual: "@图片1 完整外观", Performance: "无人出镜"},
				}}, stream)
			}))
			defer upstream.Close()
			channel := model.ModelChannel{ID: "pause-planner", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "test"}
			profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "pause-text")
			profile.Text.References.MaxImages = 2
			planner := model.ChannelModel{ID: "pause-text-row", ChannelID: channel.ID, ModelKey: "pause-text", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}
			for _, row := range []any{&channel, &planner} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"pause-text-row","channelId":"pause-planner","modelKey":"pause-text"}}`}); err != nil {
				t.Fatal(err)
			}
			if err := svc.runVideoReplicationAnalysis("user", project.ID, lease); err != nil {
				t.Fatal(err)
			}
			saved, err := svc.repo.VideoReplicationProject("user", project.ID)
			if err != nil {
				t.Fatal(err)
			}
			var analysis VideoReplicationAnalysis
			if err := json.Unmarshal([]byte(saved.AnalysisJSON), &analysis); err != nil || analysis.Viral == nil || !analysis.Viral.ScriptReady || len(analysis.Viral.Batches) != 1 || planningCalls != 1 || reviewCalls != 1 {
				t.Fatalf("script not preserved: %+v calls=%d err=%v", analysis, planningCalls, err)
			}
			var projects, orders, tasks int64
			db.Model(&model.VideoReplicationProject{}).Count(&projects)
			db.Model(&model.BillingOrder{}).Where("capability = ?", "video").Count(&orders)
			db.Model(&model.Task{}).Count(&tasks)
			if when != "not-paused" {
				if !saved.Paused || saved.Stage != "视频脚本已生成" || saved.Error != "" || projects != 1 || orders != 0 || tasks != 0 {
					t.Fatalf("paused direct dispatched or lost script: project=%+v projects=%d videoOrders=%d tasks=%d", saved, projects, orders, tasks)
				}
			} else if saved.Paused || saved.Stage != "已提交视频" || projects != 2 || orders != 1 || tasks != 1 {
				t.Fatalf("ordinary direct dispatch changed: project=%+v projects=%d videoOrders=%d tasks=%d", saved, projects, orders, tasks)
			}
		})
	}
}

func TestViralDirectDispatchRechecksPersistedPause(t *testing.T) {
	svc, db, params, _ := newViralBillingFixture(t, "fixed_request", []int{15})
	params.Viral = &ViralPlanOptions{Mode: "direct", Stage: "script"}
	raw, _ := json.Marshal(params)
	project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzed, Stage: viralDirectSubmitting, Paused: true, ParametersJSON: string(raw)}
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.generateViralVideo("user", project.ID, ViralGenerateInput{IdempotencyKey: "paused-direct-handoff"}, "", true); !errors.Is(err, errViralDirectPaused) {
		t.Fatalf("automatic handoff ignored persisted pause: %v", err)
	}
	var tasks, orders int64
	db.Model(&model.Task{}).Count(&tasks)
	db.Model(&model.BillingOrder{}).Count(&orders)
	if tasks != 0 || orders != 0 {
		t.Fatalf("paused handoff created tasks=%d orders=%d", tasks, orders)
	}
}
