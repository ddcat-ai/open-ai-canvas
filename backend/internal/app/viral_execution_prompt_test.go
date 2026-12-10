package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestViralExecutionDoesNotRepeatPreviewDirection(t *testing.T) {
	script := ViralScript{
		Director: &ViralDirectorPlan{Tone: "浪漫轻喜剧", Pacing: "先快后缓", PropPolicy: "只用参考商品", HookFirstFrame: "开场困惑"},
		Shots:    []ViralScriptShot{{Start: 0, End: 3, Performance: "侧耳后摇头", Transition: "视线转向男子"}},
	}
	prompt := "用户修改：保留红色灯笼。\n浪漫轻喜剧；先快后缓；只用参考商品。\n侧耳后摇头；视线转向男子。"
	if added := viralMissingDirection(script, prompt, 0, 15); added != "" {
		t.Fatalf("preview direction was duplicated: %s", added)
	}
	if got := prompt + viralMissingDirection(script, prompt, 0, 15); got != prompt {
		t.Fatal("the user's edited prompt must remain intact")
	}
}

func TestViralRetryRejectsMissingSegmentsBeforeChangingCompletedWork(t *testing.T) {
	svc, db, _, _ := creationTestService(t)
	params, _ := json.Marshal(VideoReplicationParameters{ViralSource: "original-draft", ViralReviewPlan: &ViralCreativeReviewPlan{
		Script: ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 2, Voiceover: "太吵了，听不清他说话。"}}},
	}})
	now := time.Now()
	project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusCompleted,
		ParametersJSON: string(params), StoryboardJSON: `{"shots":[]}`, PlanConfirmedAt: &now}
	plan, _ := json.Marshal(VideoReplicationPlan{Strategy: VideoReplicationStrategyNative, Digest: videoReplicationDigest(project)})
	project.PlanJSON = string(plan)
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.regenerateViralVideo(project); err == nil || !strings.Contains(err.Error(), "没有可提交的片段") {
		t.Fatalf("missing saved segments were not blocked: %v", err)
	}
	for _, table := range []string{"tasks", "billing_orders", "video_replication_shot_runs"} {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("retry changed %s: count=%d err=%v", table, count, err)
		}
	}
	stored, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || stored.Status != model.VideoReplicationStatusCompleted {
		t.Fatalf("rejected retry changed the existing work: %+v %v", stored, err)
	}
}

func TestViralExecutionAddsOnlyMissingCurrentShotConstraints(t *testing.T) {
	script := ViralScript{Director: &ViralDirectorPlan{HookFirstFrame: "不应重演开场"}, Shots: []ViralScriptShot{
		{Start: 0, End: 15, Performance: "不应带入的前段动作"},
		{Start: 15, End: 18, Performance: "戴好耳机", Transition: "看向对方"},
		{Start: 30, End: 33, Performance: "不应带入的后段动作"},
	}}
	added := viralMissingDirection(script, "戴好耳机", 15, 30)
	if !strings.Contains(added, "0-3秒：衔接=看向对方") || strings.Contains(added, "戴好耳机") || strings.Contains(added, "不应") {
		t.Fatalf("wrong segment constraints: %s", added)
	}
}

func TestViralSpeechExecutionPrioritizesIntelligibleDialogue(t *testing.T) {
	rule := viralRealismInstructions(&ViralScriptInputs{}, true)
	for _, want := range []string{"逐字", "不念角色标签", "观众听清", "环境声与音乐让位", "3–4 字"} {
		if !strings.Contains(rule, want) {
			t.Fatalf("missing speech contract %q", want)
		}
	}
	if strings.Contains(viralRealismInstructions(&ViralScriptInputs{DisplayOnly: true}, true), "对白逐字") || strings.Contains(viralRealismInstructions(nil, false), "对白逐字") {
		t.Fatal("silent/display-only video must not be instructed to speak")
	}
	if rule := viralTailRule(3); !strings.Contains(rule, "尾帧不提供声音") || strings.Contains(rule, "背景音乐也延续上一段") {
		t.Fatal("a still image cannot carry audio continuity")
	}
}
