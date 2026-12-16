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
	"time"
	"yingce/backend/internal/model"
)

func TestStudioContestLimits(t *testing.T) {
	c := studioContest{}
	for i := range 5 {
		c.Ideas = append(c.Ideas, studioIdea{fmt.Sprint(i), fmt.Sprint(i), fmt.Sprint(i), 30})
	}
	if !c.valid(0) || c.valid(1) {
		t.Fatal("source alignment")
	}
	a := studioGrade{[]int{20, 20, 15, 15, 10, 10, 5, 5}, true, "完整"}
	grades := []studioGrade{a, a, a, a, a}
	grades[0].Verified = false
	c.Ideas[1].Seconds = 33
	grades[2].Scores = []int{21, 20, 15, 15, 10, 10, 5, 5}
	if c.winner(grades, 30) != 3 {
		t.Fatal("invalid winner")
	}
	for _, end := range []int{28, 33, 0, 3} {
		if studioPlot([]studioBeat{{3, "开场"}, {end, "结尾"}}, 30) != "" {
			t.Fatal("duration")
		}
	}
	now := time.Now()
	old := now.Add(-10 * 24 * time.Hour).Unix()
	recent := now.Add(-time.Hour).Unix()
	v := model.DouyinVideo{ID: "123", Title: "标题", Board: 1002, Rank: 1, Published: &old, Industry: "宠物", VideoURL: "https://v.douyinvod.com/clip"}
	first, _ := studioBoardEntry(v, ViralInsight{Category: "宠物"}, now)
	v.Published = &recent
	second, _ := studioBoardEntry(v, ViralInsight{}, now)
	rows := []studioExample{first, second}
	studioSort(rows, now)
	if rows[0].PublishTime != second.PublishTime || first.Video != "" {
		t.Fatal("recency or permission")
	}
}
func TestStudioContestPipeline(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "")
	t.Setenv("DOUYIN_STUDIO_AUTHORIZED_IDS", "")
	now := time.Now().Add(-time.Hour).Unix()
	malformed := 0
	judge, write, repairs, timing, reviews := 0, 0, 0, 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		input := string(data)
		if strings.Contains(input, "蜜蜂安抚挂件") && (!strings.Contains(input, "13846") || !strings.Contains(input, "套挂在门把手上")) {
			t.Error("missing demo evidence")
		}
		var reply any
		switch {
		case strings.Contains(input, "作为创意总监"):
			if strings.Contains(input, "铃铛") && (!strings.Contains(input, "Hook 六分类") || !strings.Contains(input, "github:ad-creative") || strings.Contains(input, "Permission is hereby granted")) {
				t.Error("expected selected GitHub passages in 30s story request")
			}
			c := studioContest{}
			if strings.Contains(input, "SandBase") {
				c.Lessons = []string{"标题反差，原片未知", "多余总评"}
			}
			for i := range 5 {
				c.Ideas = append(c.Ideas, studioIdea{fmt.Sprintf("方向%d", i), fmt.Sprintf("钩子%d", i), fmt.Sprintf("弧线%d", i), 30})
			}
			reply = c
		case strings.Contains(input, "只补缺项"):
			repairs++
			if !strings.Contains(input, "只生成 0 个全新方向") {
				t.Error("valid ideas discarded")
			}
			reply = studioContest{Lessons: []string{"标题反差，原片未知"}}
		case strings.Contains(input, "只修正剧情时间分配"):
			timing++
			write++
			reply = map[string]any{"beats": []studioBeat{{3, "铃响"}, {30, "回扣"}}}
		case strings.Contains(input, "从失败候选中提炼"):
			if !strings.Contains(input, "未经确认的降噪") || !strings.Contains(input, "弧线4") {
				t.Error("missing failed idea or feedback")
			}
			reply = studioIdea{"修订方向", "铃响", "误会解除", 30}
		case strings.Contains(input, "修订提纲："):
			reply = studioVerdict{Scores: []int{19, 18, 13, 14, 9, 10, 4, 5}, Blockers: []string{}, Reason: "有回扣"}
		case strings.Contains(input, "按五个候选"):
			judge++
			grades := []studioGrade{}
			if judge <= 2 {
				for _, scores := range studioRejectedScores[judge-1] {
					grades = append(grades, studioGrade{scores, false, "未经确认的降噪"})
				}
				reply = map[string]any{"grades": grades}
				break
			}
			for i := range 5 {
				grades = append(grades, studioGrade{[]int{16 + i, 18, 14, 12, 9, 10, 4, 5}, judge > 1, "动作可信"})
			}
			reply = map[string]any{"grades": grades}
		case strings.Contains(input, "待审成稿"):
			if !strings.Contains(input, "商品和道具不列入 assets") || strings.Contains(input, `\"seconds\":0`) {
				t.Error("incorrect review contract")
			}
			if reviews >= 5 {
				reviews++
				reply = studioVerdict{Scores: []int{18}, Blockers: []string{}, Reason: "缺项"}
				break
			}
			if reviews == 4 && malformed == 0 {
				malformed++
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"scores":[19,18,13`}}}})
				return
			}
			if reviews == 4 && !strings.Contains(input, "上次未收到完整评分") {
				t.Error("expected compact review retry")
			}
			reviews++
			reply = studioGrade{[]int{19, 18, 13, 14, 9, 10, 4, 5}, reviews > 1, "修正提前露品"}
			if reviews == 4 {
				reply = studioVerdict{Reason: "商品功能未证实", Blockers: []string{"自动唱歌"}, Fixes: []studioCorrection{{"自动唱歌", "松手后轻晃"}}}
			}
			if reviews == 5 && !strings.Contains(input, "松手后轻晃，回扣") {
				t.Error("patch not submitted for independent review")
			}
		case strings.Contains(input, "入选原创创意"):
			write++
			end := 30
			if write == 3 && (!strings.Contains(input, "修正提前露品") || !strings.Contains(input, "回扣")) {
				t.Error("missing draft feedback")
			}
			if write == 5 {
				reply = map[string]any{"title": "蜜蜂", "opening": "铃响", "timingPlan": map[string]string{"golden3sStrategy": "声音", "productEntryWindow": "6–8秒"}, "beats": []studioBeat{{3, "铃响"}, {30, "自动唱歌，回扣"}}}
				break
			}
			if write == 1 {
				end = 33
			}
			reply = map[string]any{"title": "测试", "opening": "铃响", "timingPlan": map[string]string{"golden3sStrategy": "声音", "productEntryWindow": "6–8秒"}, "beats": []studioBeat{{3, "铃响"}, {end, "回扣"}}}
		default:
			t.Error("unexpected call")
		}
		encoded, _ := json.Marshal(reply)
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(encoded)}}}})
	}))
	defer server.Close()
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "planner")
	profile.Text.References.MaxImages = 2
	for _, v := range []any{&model.ModelChannel{ID: "plan-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: server.URL + "/v1", APIKey: "test"}, &model.ChannelModel{ID: "planner-row", ChannelID: "plan-channel", ModelKey: "planner", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}, &model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"planner-row","channelId":"plan-channel","modelKey":"planner"}}`}, &model.DouyinVideo{ID: "123", Title: "标题", Board: 1002, Rank: 1, Published: &now}} {
		if e := db.Create(v).Error; e != nil {
			t.Fatal(e)
		}
	}
	for _, on := range []bool{false, true} {
		p := VideoReplicationParameters{Workspace: "script", TargetSeconds: 30, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, WebSearch: on, Stage: "story", StudioChoices: viralStudioChoices{Creative: "ancient-absurd-commerce", Hook: "giant-entry"}}}
		story, e := s.writeViralStudioStory(context.Background(), "user", "test", p, &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: "铃铛"}}}, func(string, int) {})
		if e != nil {
			t.Fatal(e, judge, write)
		}
		if story.Decision.Total != 92 || story.Decision.Idea.Approach != map[bool]string{false: "修订方向", true: "方向4"}[on] || !strings.Contains(story.Plot, "3–30秒") || (story.WebResearch != nil) != on || on && len(story.Decision.Lessons) != 1 {
			t.Fatalf("%+v", story)
		}
	}
	if judge != 3 || write != 4 || reviews != 3 || repairs != 1 || timing != 1 {
		t.Fatal(judge, write)
	}
	p := VideoReplicationParameters{Workspace: "script", TargetSeconds: 30, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, Stage: "story"}}
	analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: "蜜蜂安抚挂件"}, Reference: &ViralReferenceScript{Shots: []VideoReplicationSourceShot{{EndMs: 13846, Action: "手将夹环套挂在门把手上后撤离，按压头部后松开，玩具轻晃"}}}}}
	story, err := s.writeViralStudioStory(context.Background(), "user", "test", p, analysis, func(string, int) {})
	if err != nil || reviews != 5 || malformed != 1 || write != 5 || story.Plot != "0–3秒 铃响\n3–30秒 松手后轻晃，回扣" {
		t.Fatal(err, reviews, write, story)
	}
	story, err = s.writeViralStudioStory(context.Background(), "user", "test", p, analysis, func(string, int) {})
	if story != nil || err == nil || !strings.Contains(err.Error(), "未返回完整评分") || reviews != 7 || write != 6 {
		t.Fatal("incomplete reviews must stop after one retry", err, reviews, write)
	}
}
func TestStudioFastConfigAndPartialIdeas(t *testing.T) {
	cfg := studioFastConfig(ecommerceProviderConfig{})
	b := map[string]any{}
	input := canvasGenerationInput{Config: providerConfig{Model: "qwen3.8-omni-flash", BaseURL: qianwenPlanningTestURL}, Metadata: cfg.TextMetadata, TextOptions: canvasTextOptions{ThinkingLevel: cfg.TextThinkingLevel}}
	if !applyQianwenViralThinking(b, input, "chat-completion") || b["reasoning_effort"] != "none" {
		t.Fatal(b)
	}
	kept := studioKeepIdeas([]studioIdea{{"a", "b", "c", 30}, {"d", "b", "f", 30}, {"d", "e", "f", 30}, {"i", "j", "k", 33}}, 30)
	if len(kept) != 2 || kept[1].Hook != "e" {
		t.Fatal(kept)
	}
}
func TestStudioDescriptionOnlyVisualBrief(t *testing.T) {
	out := viralStudioStory{Opening: "【场景：书房】【角色：小翠】推门", Plot: "【角色：小翠】转身", Assets: []viralStudioStoryAsset{
		{Kind: "character", Name: "小翠", Description: "青衣，发髻，细眉"},
		{Kind: "scene", Name: "书房", Description: "朱门与木制书案", VoiceOnly: true},
	}}
	if !normalizeViralStudioStory(&out, true) || !matchStudioAssets(&out, true) || len(out.Assets) != 2 || !strings.Contains(out.Assets[0].Prompt, "三视图") || !strings.Contains(out.Assets[1].Prompt, "空镜") || out.Assets[1].VoiceOnly {
		t.Fatal(out)
	}
	bad := studioGrade{[]int{18, 17, 13, 14, 9, 8, 4, 4}, false, "提前露出"}
	if bad.sum() >= 0 || !strings.Contains(studioReviewFailure(bad).Error(), "出场") {
		t.Fatal("invalid grading")
	}
}

// Score vectors from the two rejected rounds. The test provider supplies
// synthetic content and a separately reviewed replacement.
var studioRejectedScores = [][][]int{
	{{18, 16, 12, 10, 9, 10, 4, 4}, {17, 15, 13, 11, 8, 9, 5, 4}, {19, 17, 14, 13, 9, 10, 4, 5}, {16, 14, 11, 9, 8, 9, 3, 3}, {15, 13, 12, 10, 7, 9, 5, 4}},
	{{18, 16, 12, 13, 8, 9, 4, 4}, {15, 14, 10, 12, 7, 8, 3, 3}, {19, 17, 13, 14, 8, 9, 4, 4}, {16, 15, 11, 13, 7, 8, 4, 4}, {17, 16, 12, 13, 8, 9, 4, 4}},
}

func TestStudioExplicitBlockers(t *testing.T) {
	v := studioVerdict{Scores: studioRejectedScores[0][2], Reason: "可加强质感"}
	if v.grade().sum() >= 0 {
		t.Fatal("missing verification")
	}
	v.Blockers = []string{}
	if v.grade().sum() != 91 {
		t.Fatal("advice should only affect scores")
	}
	v.Blockers = []string{"商品悬浮"}
	yes := true
	v.Verified = &yes
	if v.grade().sum() >= 0 {
		t.Fatal("hard failure with high score")
	}
	v.Blockers = []string{}
	v.Scores = studioRejectedScores[1][1]
	if v.grade().sum() >= studioPass {
		t.Fatal("low score")
	}
}
func TestStudioEvidenceScope(t *testing.T) {
	beats := []studioBeat{{3, "看一看"}, {20, "看一看，自动唱歌"}, {30, "结尾"}}
	for _, q := range []string{"看一看", "不存在", "自动唱歌"} {
		repl := "轻晃"
		if q == "自动唱歌" {
			repl = "3–45秒"
		}
		if _, ok := studioCorrectBeats(beats, []studioCorrection{{q, repl}}, 30); ok {
			t.Fatal(q)
		}
	}
	if studioEvidence(nil) != nil {
		t.Fatal("fabricated evidence")
	}
	msg := studioEvidenceFailure(studioGrade{}, []studioCorrection{{"自动唱歌", "轻晃"}}, beats).Error()
	if !strings.Contains(msg, "3–20 秒") || !strings.Contains(msg, "自动唱歌") {
		t.Fatal(msg)
	}
}
