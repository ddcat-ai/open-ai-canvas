package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioRecoverConfirmedShotLinks(t *testing.T) {
	materials := []map[string]string{{"ref": "@图片1", "description": "【商品】铁锅"}, {"ref": "@图片2", "description": "【人物】阿杰，厨师"}, {"ref": "@图片3", "description": "【场景】厨房，白天"}}
	script := ViralScript{Director: &ViralDirectorPlan{HookProductLink: "揭晓锅的结构", HookBy3s: "阿杰在厨房找锅"}, Shots: []ViralScriptShot{{Visual: "阿杰在厨房找锅"}, {Visual: "展示@图片1手柄"}}}
	studioRestoreShotLinks(&script, materials, "@图片1")
	studioRestoreShotLinks(&script, materials, "@图片1")
	first := script.Shots[0]
	if strings.Contains(first.Visual+first.Evidence, "@图片1") || !strings.Contains(script.Director.HookProductLink, "@图片1") || first.Evidence == "" || strings.Count(first.Visual, "@图片2") != 1 || strings.Count(first.Visual, "@图片3") != 1 {
		t.Fatal(first)
	}
	script.Shots = []ViralScriptShot{{Visual: "房门口空镜"}}
	studioRestoreShotLinks(&script, materials, "@图片1")
	if script.Shots[0].Visual != "房门口空镜" {
		t.Fatal("unseen subjects")
	}
}
func TestStudioRecoverVerifiedDraft(t *testing.T) {
	for _, mode := range []string{"keep", "recover", "unsafe", "batch"} {
		t.Run(mode, func(t *testing.T) {
			s, db, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			t.Setenv("VOLC_WEB_SEARCH_API_KEY", "")
			n := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				input := string(raw)
				if strings.Contains(input, "错误测试方案") {
					t.Error("proof proposal leaked")
				}
				var reply any
				switch {
				case strings.Contains(input, "作为创意总监"):
					c := studioContest{}
					for i := range 5 {
						c.Ideas = append(c.Ideas, studioIdea{fmt.Sprintf("方向%d", i), fmt.Sprintf("开场%d", i), fmt.Sprintf("转折%d", i), 30})
					}
					reply = c
				case strings.Contains(input, "按五个候选"):
					if mode == "batch" {
						reply = map[string]any{"grades": []studioGrade{}}
						break
					}
					var grades []studioGrade
					for range 5 {
						grades = append(grades, studioGrade{[]int{18, 18, 13, 14, 9, 10, 4, 4}, true, "结构可见"})
					}
					reply = map[string]any{"grades": grades}
				case strings.Contains(input, "从失败候选中提炼"):
					reply = studioIdea{"重构", "手柄", "近景", 30}
				case strings.Contains(input, "修订提纲："):
					reply = studioVerdict{Scores: []int{18, 18, 13, 14, 9, 10, 4, 4}, Blockers: []string{}, Reason: "提纲有效"}
				case strings.Contains(input, "待审成稿"):
					reply = studioVerdict{Blockers: []string{"测试缺少依据"}, Reason: "商品测试无依据"}
					if mode == "keep" && n == 1 {
						reply = studioGrade{[]int{18, 18, 13, 14, 8, 8, 4, 4}, true, "可加强细节"}
					}
					if (mode == "recover" && n == 3) || mode == "batch" {
						reply = studioGrade{[]int{18, 18, 13, 14, 9, 10, 4, 4}, true, "实物可见"}
					}
				default:
					n++
					if n == 3 && !strings.Contains(input, "不构造实验") {
						t.Error("missing grounded revision")
					}
					reply = map[string]any{"title": fmt.Sprintf("第%d稿", n), "opening": "锅从哪里来", "timingPlan": map[string]string{"golden3sStrategy": "意外", "productEntryWindow": "6–8秒"}, "beats": []studioBeat{{3, "锅从哪里来"}, {30, "展示锅柄双铆钉"}}}
				}
				encoded, _ := json.Marshal(reply)
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(encoded)}}}})
			}))
			defer server.Close()
			profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "planner")
			profile.Text.References.MaxImages = 2
			for _, v := range []any{&model.ModelChannel{ID: "plan-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: server.URL + "/v1", APIKey: "test"}, &model.ChannelModel{ID: "planner-row", ChannelID: "plan-channel", ModelKey: "planner", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}, &model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"planner-row","channelId":"plan-channel","modelKey":"planner"}}`}} {
				if e := db.Create(v).Error; e != nil {
					t.Fatal(e)
				}
			}
			in := ViralInsight{Name: "精铁炒锅", Features: []string{"【可见】木柄", "【可见】附带铲子，暗示错误测试方案"}, SellingPoints: []string{"错误测试方案"}, ProofPlan: []string{"【可见】错误测试方案"}}
			p := VideoReplicationParameters{Workspace: "script", TargetSeconds: 30, Viral: &ViralPlanOptions{Insight: &in, Mode: "studio", StudioFlow: true, Stage: "story"}}
			story, e := s.writeViralStudioStory(context.Background(), "user", "test", p, &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: in}}, func(string, int) {})
			if mode == "unsafe" {
				if e == nil || story != nil || n != 3 {
					t.Fatal(story, e, n)
				}
				return
			}
			if e != nil || story == nil || !story.Decision.Final.Verified || story.ID == "" || len(story.ConfirmedInsight.ProofPlan) != 1 {
				t.Fatal(e, story)
			}
			if mode == "batch" && (n != 1 || story.Decision.Idea.Approach != "重构") {
				t.Fatal("invalid batch winner")
			}
			if mode == "keep" && (story.Title != "第1稿" || story.Decision.Total != 87 || n != 2) {
				t.Fatal(story.Title, story.Decision.Total, n)
			}
			if mode == "recover" && (story.Title != "第3稿" || n != 3) {
				t.Fatal(story.Title, n)
			}
		})
	}
}

func TestStudioDoNotTreatGeneratedExperimentsAsEvidence(t *testing.T) {
	in := ViralInsight{Identity: "保证耐刮", Features: []string{"【可见】实木手柄，双铆钉", "【可见】赠品暗示耐刮", "【用户/文案】无需特殊养护"}, SellingPoints: []string{"耐刮"}, ProofPlan: []string{"【可见】钢丝球刮擦"}, UsageSteps: []string{"【推测】无需养护", "【用户】用木铲翻炒"}}
	edited := in
	edited.SellingPoints = append([]string{"可挂起收纳"}, in.SellingPoints...)
	clean := studioWritingInsight(edited, in)
	raw, _ := json.Marshal(clean)
	for _, term := range []string{"耐刮", "钢丝球", "无需"} {
		if strings.Contains(string(raw), term) {
			t.Fatal(string(raw))
		}
	}
	for _, term := range []string{"可挂起收纳", "手柄", "双铆钉", "木铲"} {
		if !strings.Contains(string(raw), term) {
			t.Fatal(string(raw))
		}
	}
	if in.ProofPlan[0] != "【可见】钢丝球刮擦" {
		t.Fatal("mutated source")
	}
}
