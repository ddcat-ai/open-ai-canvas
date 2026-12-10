package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func TestViralReviewFailsClosedOnMissingOrConflictingVerdict(t *testing.T) {
	for _, tc := range []struct {
		output      string
		unavailable bool
	}{
		{`{"issues":[]}`, true},
		{`{"pass":true,"issues":[{"shot":1,"quote":"确认的画面","detail":"存在未证实产品功效"}]}`, true},
		{`{"pass":false,"issues":[]}`, true},
	} {
		t.Run(tc.output, func(t *testing.T) {
			svc, _, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": tc.output}}}})
			}))
			defer upstream.Close()
			cfg := ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: "chat-completion", BaseURL: upstream.URL, Model: "review-test", APIKey: "test"}, TextTimeout: time.Second}
			err := svc.reviewViralScript(context.Background(), cfg, "project", &ViralPlanOptions{Mode: "studio", Format: "pain-solve"}, ViralInsight{}, nil, ViralScript{})
			if err == nil || errors.Is(err, errViralReviewUnavailable) != tc.unavailable {
				t.Fatalf("review did not fail closed: %v", err)
			}
		})
	}
}

func TestViralNarrativeEveryFormatAndLegacy(t *testing.T) {
	seen := map[string]bool{}
	for id := range viraldirector.Formats {
		roles := viraldirector.Structure(id)
		key := strings.Join(roles, "/")
		if len(roles) != 3 || seen[key] {
			t.Fatalf("missing or shared structure for %s: %v", id, roles)
		}
		seen[key] = true
		input := &ViralScriptInputs{Format: id, DirectorVersion: viralNarrativeVersion}
		script := ViralScript{Shots: make([]ViralScriptShot, 3)}
		for i := range script.Shots {
			script.Shots[i].Visual = "@图片1 具体动作"
		}
		if validateViralNarrative(script, input) == nil {
			t.Fatalf("%s accepted generic script without narrative", id)
		}
		for i, role := range roles {
			script.Narrative = append(script.Narrative, ViralNarrativeBeat{Role: role, Shot: i + 1, Action: fmt.Sprintf("角色在镜头%d执行本阶段的具体动作", i+1)})
		}
		if err := validateViralNarrative(script, input); err != nil {
			t.Fatal(err)
		}
		script.Narrative[1].Role = "通用卖点"
		if validateViralNarrative(script, input) == nil {
			t.Fatalf("%s accepted wrong narrative", id)
		}
		script.Narrative[1].Role = roles[1]
		script.Narrative[1].Shot = 4
		if validateViralNarrative(script, input) == nil {
			t.Fatal("accepted missing shot")
		}
		input.DirectorVersion = "2026-11-13.1"
		if err := validateViralNarrative(ViralScript{}, input); err != nil {
			t.Fatalf("legacy draft blocked: %v", err)
		}
	}
}

func TestViralKnowledgeSelectsRelevantWithoutPadding(t *testing.T) {
	entry := func(id, title, guidance string) model.EcommerceKnowledgeEntry {
		return model.EcommerceKnowledgeEntry{ID: id, Title: title, ContentJSON: `{"guidance":` + fmt.Sprintf("%q", guidance) + `}`}
	}
	rows := []model.EcommerceKnowledgeEntry{
		entry("pain", "痛点解决短视频", "先拍具体阻碍，再拍解决动作，在相同条件呈现可见变化。"),
		entry("duplicate", "痛点解决短视频", "先拍具体阻碍，再拍解决动作，在相同条件呈现可见变化。"),
		entry("brand", "品牌广告短视频", "视觉隐喻贯穿镜头，用情绪建立品牌记忆。"),
		entry("image", "电商带货主图", "详情页的图文排版与上架图片布局。"),
		entry("other", "保养说明", "定期检查零件。"),
	}
	pain := selectViralKnowledge(rows, ViralInsight{}, &ViralPlanOptions{Scene: "电商带货", Format: "pain-solve"}, "")
	brand := selectViralKnowledge(rows, ViralInsight{}, &ViralPlanOptions{Scene: "品牌广告", Format: "brand-manifesto"}, "")
	if len(pain) != 1 || pain[0].ID != "duplicate" || len(brand) != 1 || brand[0].ID != "brand" {
		t.Fatalf("irrelevant entries or padding: pain=%v brand=%v", pain, brand)
	}
	if rows := selectViralKnowledge(rows[3:], ViralInsight{}, &ViralPlanOptions{Format: "pain-solve"}, ""); len(rows) != 0 {
		t.Fatalf("irrelevant fallback: %v", rows)
	}
}

func TestViralStudioSendsSceneSubtypePlatformAndChecksNarrative(t *testing.T) {
	for _, id := range []string{"pain-solve", "demo", "talking-sell", "store-visit", "brand-manifesto", "twist", "creative-planning", "emotion"} {
		t.Run(id, func(t *testing.T) {
			svc, db, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			t.Setenv("BRAVE_SEARCH_API_KEY", "")
			info := viraldirector.Formats[id]
			roles := viraldirector.Structure(id)
			script := ViralScript{Title: "类型专项", Director: &ViralDirectorPlan{Tone: "克制", Pacing: "事件递进", HookFirstFrame: "事件开始", HookBy3s: "发生变化", HookProductLink: "@图片1关联事件", HookPayoff: "回应事件", PropPolicy: "真实物理", OpeningStyle: "行动开场", EditStyle: "依动作剪辑"}, TextDesign: &ViralTextDesign{Font: "sans-bold", Primary: "#FFFFFF", Accent: "#222222", Layout: "避让人物", Reason: "克制"}}
			for i := 0; i < 6; i++ {
				script.Shots = append(script.Shots, ViralScriptShot{Start: float64(i * 4), End: float64((i + 1) * 4), Visual: fmt.Sprintf("@图片1 角色执行第%d个可见动作", i+1), Evidence: "@图片1可见细节", Performance: "因事停顿再行动", Transition: "同动作衔接"})
			}
			for i, role := range roles {
				script.Narrative = append(script.Narrative, ViralNarrativeBeat{Role: role, Shot: []int{1, 3, 6}[i], Action: fmt.Sprintf("镜头%d拍出角色本阶段不同的目的性动作", i+1)})
			}
			calls, reviews := 0, 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if strings.Contains(string(body), "独立脚本质检员") {
					reviews++
					pass := id != "pain-solve" || reviews > 1
					issues := []viralScriptReviewIssue{}
					if !pass {
						issues = append(issues, viralScriptReviewIssue{Shot: 1, Quote: "角色执行第1个可见动作", Detail: "痛点没有由已确认特征帮助解决，请重写具体行动"})
					}
					raw, _ := json.Marshal(map[string]any{"pass": pass, "issues": issues})
					_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(raw)}}}})
					return
				}
				calls++
				for _, expected := range []string{viraldirector.SceneRole(info.Scene), info.Label, "【投放平台】小红书", "narrative", strings.Join(roles, " → "), viralAnglesFor(id)[1]} {
					if !strings.Contains(string(body), expected) {
						t.Errorf("request missing %q", expected)
					}
				}
				if strings.Contains(string(body), "你是抖音/小红书爆款电商") {
					t.Error("generic selling identity leaked")
				}
				response := script
				if calls == 1 && id != "pain-solve" {
					response.Narrative = nil
					if id == "emotion" {
						response.Narrative = append([]ViralNarrativeBeat(nil), script.Narrative...)
						response.Narrative[0].Shot = 2
					}
				} // Must repair an upstream generic answer.
				raw, _ := json.Marshal(response)
				if id == "demo" && calls == 1 {
					raw = []byte("invalid JSON response")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(raw)}}}})
			}))
			defer upstream.Close()
			channel := model.ModelChannel{ID: "studio-text", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "test"}
			profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "studio-text")
			profile.Text.References.MaxImages = 2
			planner := model.ChannelModel{ID: "studio-row", ChannelID: channel.ID, ModelKey: "studio-text", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}
			setting := model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"studio-row","channelId":"studio-text","modelKey":"studio-text"}}`}
			for _, row := range []any{&channel, &planner, &setting} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzing}
			if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
				t.Fatal(err)
			}
			auto := true
			options := &ViralPlanOptions{Mode: "studio", Format: id, Scene: info.Scene, Platform: "小红书", AutoMatch: &auto}
			analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: "水杯", Category: "日用"}, Batches: []ViralScriptBatch{{ID: "previous", Scripts: []ViralScript{{ID: "previous-script"}}}}}}
			batch, err := svc.planViralScripts(context.Background(), project.UserID, project, VideoReplicationParameters{Viral: options, TargetSeconds: 24, ShotSeconds: []int{12}}, nil, analysis, func(string, int) {})
			if err != nil {
				t.Fatal(err)
			}
			wantCalls, wantReviews := 2, 1
			if id == "pain-solve" {
				wantReviews = 2
			}
			if calls != wantCalls || reviews != wantReviews || len(batch.Scripts) != 1 || len(batch.Scripts[0].Narrative) != 3 || batch.Inputs.Platform != "小红书" || batch.Inputs.Scene != info.Scene || batch.Inputs.Format != id {
				t.Fatalf("invalid studio batch: calls=%d batch=%+v", calls, batch)
			}
		})
	}
}

func TestViralNarrativeRejectsOpeningAfterFirstShot(t *testing.T) {
	roles := viraldirector.Structure("emotion")
	inputs := &ViralScriptInputs{Format: "emotion", DirectorVersion: viralNarrativeVersion}
	script := ViralScript{Shots: make([]ViralScriptShot, 13)}
	for i, role := range roles {
		script.Narrative = append(script.Narrative, ViralNarrativeBeat{Role: role, Shot: []int{2, 7, 13}[i], Action: fmt.Sprintf("角色在第%d阶段执行不同的可见行动", i+1)})
	}
	if err := validateViralNarrative(script, inputs); err == nil || !strings.Contains(err.Error(), "首镜") {
		t.Fatalf("opening on shot 2 must fail: %v", err)
	}
	if script.Narrative[0].Shot != 2 {
		t.Fatal("validator silently changed the story instead of rejecting it")
	}
}
