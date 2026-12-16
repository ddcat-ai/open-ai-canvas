package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/viraldirector"
)

func TestVideoReplicationModelFamily(t *testing.T) {
	cases := []struct {
		want   string
		params VideoReplicationParameters
	}{
		{VideoReplicationKnowledgeSeedance, VideoReplicationParameters{Model: "doubao-seedance-2-0-mini-260128"}},
		{VideoReplicationKnowledgeKling, VideoReplicationParameters{Model: "kling-v4", ModelLabel: "可灵 4.0"}},
		{VideoReplicationKnowledgeKling, VideoReplicationParameters{Model: "kling/kling-v3-omni-video-generation"}},
		{VideoReplicationKnowledgeMiniMax, VideoReplicationParameters{Model: "lec-minimax-h3-768p"}},
		{VideoReplicationKnowledgeMiniMax, VideoReplicationParameters{Model: "x", ModelLabel: "海螺 02"}},
		{VideoReplicationKnowledgeGrok, VideoReplicationParameters{Model: "grok-imagine-video-1.5-1080p"}},
		{VideoReplicationKnowledgeWan, VideoReplicationParameters{Model: "wan3.0-video-prime-1080p"}},
		{VideoReplicationKnowledgeWan, VideoReplicationParameters{Model: "wan2.7-r2v-2026-06-12"}},
		{VideoReplicationKnowledgeHappyHorse, VideoReplicationParameters{Model: "happyhorse-1.1-r2v"}},
		{VideoReplicationKnowledgeVidu, VideoReplicationParameters{Model: "vidu/viduq3-pro_text2video"}},
		{VideoReplicationKnowledgeVeo, VideoReplicationParameters{Model: "veo-3.1-generate-preview"}},
		{VideoReplicationKnowledgeGeminiOmni, VideoReplicationParameters{Model: "gemini-omni-video", ModelLabel: "Gemini Omni"}},
		{VideoReplicationKnowledgeMuse, VideoReplicationParameters{Model: "muse2-model"}},
		{"", VideoReplicationParameters{Model: "sora-2", ModelLabel: "Sora 2"}},
		{"", VideoReplicationParameters{Model: "gpt-4o-omni"}},
	}
	for _, item := range cases {
		if got := videoReplicationModelFamily(item.params); got != item.want {
			t.Fatalf("%s/%s: got %q want %q", item.params.Model, item.params.ModelLabel, got, item.want)
		}
	}
	for _, spec := range videoReplicationKnowledgeSpecs {
		if strings.TrimSpace(spec.content) == "" || videoReplicationKnowledgeNegative(spec.id) == "" {
			t.Fatalf("knowledge %s needs built-in content and a negative prompt", spec.id)
		}
	}
	if videoReplicationModelFamily(VideoReplicationParameters{Model: "x", ModelLabel: "Seedance 2.0"}) != VideoReplicationKnowledgeSeedance {
		t.Fatal("logical model label should match seedance")
	}
}

func TestVideoReplicationKnowledgeDefaultsAndToggle(t *testing.T) {
	var setting VideoReplicationSetting
	enabled, content := setting.knowledge(VideoReplicationKnowledgeSeedance)
	if !enabled || !strings.Contains(content, "Seedance 2.5") {
		t.Fatal("seedance knowledge should default to enabled built-in content")
	}
	if enabled, content := setting.knowledge(VideoReplicationKnowledgeKling); !enabled || !strings.Contains(content, "可灵 4.0") {
		t.Fatal("kling knowledge should default to enabled built-in content")
	}
	saved, err := normalizeVideoReplicationKnowledge([]VideoReplicationKnowledgeBase{{ID: "seedance", Enabled: false, Content: content}, {ID: "kling", Enabled: true, Content: "自定义"}})
	if err != nil {
		t.Fatal(err)
	}
	if saved[0].Content != "" {
		t.Fatal("content equal to default should not be stored")
	}
	setting.Knowledge = saved
	if enabled, _ := setting.knowledge(VideoReplicationKnowledgeSeedance); enabled {
		t.Fatal("disabled knowledge should stay disabled")
	}
	if _, content := setting.knowledge(VideoReplicationKnowledgeKling); content != "自定义" {
		t.Fatal("custom content should be used")
	}
	if _, err := normalizeVideoReplicationKnowledge([]VideoReplicationKnowledgeBase{{ID: "other"}}); err == nil {
		t.Fatal("unknown knowledge id should be rejected")
	}
}

func TestVideoScriptKnowledgeDefaultsCoverFormatsAndModels(t *testing.T) {
	formatCount, modelCount, categoryCount, dramaCount := 0, 0, 0, 0
	for _, spec := range videoScriptKnowledgeSpecs {
		if strings.TrimSpace(spec.content) == "" {
			t.Fatalf("script knowledge %s has empty default", spec.id)
		}
		switch spec.scope {
		case "studio", "github":
			continue
		case "format":
			formatCount++
		case "model":
			modelCount++
		case "category":
			categoryCount++
		case "drama-style":
			dramaCount++
		default:
			t.Fatalf("script knowledge %s has unknown scope %q", spec.id, spec.scope)
		}
	}
	if formatCount != len(viraldirector.Formats)+1 {
		t.Fatalf("want one script knowledge card per format plus free creation: got %d want %d", formatCount, len(viraldirector.Formats)+1)
	}
	if modelCount != len(videoReplicationKnowledgeSpecs) {
		t.Fatalf("want one script model card per replication model family: got %d want %d", modelCount, len(videoReplicationKnowledgeSpecs))
	}
	if categoryCount != len(videoScriptCategoryProfiles) {
		t.Fatalf("want one editable script category card per profile: got %d want %d", categoryCount, len(videoScriptCategoryProfiles))
	}
	if dramaCount != len(viraldirector.DramaStyles) {
		t.Fatalf("want all editable drama styles, got %d", dramaCount)
	}
	for id := range viraldirector.Formats {
		if _, ok := videoScriptKnowledgeSpecByID(videoScriptKnowledgeFormatPrefix + id); !ok {
			t.Fatalf("missing format knowledge %s", id)
		}
	}
	var setting VideoReplicationSetting
	enabled, content := setting.scriptKnowledge(videoScriptKnowledgeFormatPrefix + "talking-sell")
	if !enabled || !strings.Contains(content, "口播带货") {
		t.Fatal("talking-sell should default to enabled built-in content")
	}
	if enabled, content := setting.scriptKnowledge(videoScriptKnowledgeModelPrefix + VideoReplicationKnowledgeWan); !enabled || !strings.Contains(content, "Wan") {
		t.Fatal("wan script model knowledge should default to enabled built-in content")
	}
	if enabled, content := setting.scriptKnowledge(videoScriptKnowledgeFormatPrefix + "category:food"); !enabled || !strings.Contains(content, "食品饮料") || !strings.Contains(content, "自然语速") {
		t.Fatal("food category script knowledge should default to enabled and include script rules")
	}
}

func TestVideoScriptKnowledgeNormalizeAndHardGuards(t *testing.T) {
	saved, err := normalizeVideoScriptKnowledge([]VideoScriptKnowledgeBase{{ID: "format:talking-sell", Enabled: true, Content: "自定义真人口播规则"}, {ID: "model:seedance", Enabled: false}})
	if err != nil || len(saved) != 2 {
		t.Fatalf("normalize script knowledge: %v %+v", err, saved)
	}
	if saved[0].Content != "自定义真人口播规则" || saved[1].Enabled {
		t.Fatalf("unexpected normalized values: %+v", saved)
	}
	if _, err := normalizeVideoScriptKnowledge([]VideoScriptKnowledgeBase{{ID: "format:missing"}}); err == nil {
		t.Fatal("unknown script knowledge id should be rejected")
	}
	if _, err := normalizeVideoScriptKnowledge([]VideoScriptKnowledgeBase{{ID: "format:talking-sell", Content: strings.Repeat("x", videoReplicationKnowledgeMaxRunes+1)}}); err == nil {
		t.Fatal("overlong script knowledge should be rejected")
	}
	system := videoScriptKnowledgeSystem([]*videoScriptActiveKnowledge{{ID: "format:talking-sell", Name: "测试", Content: "管理员文本"}})
	for _, want := range []string{"管理员文本", "必须像真人", "禁止机器人念稿", "2 秒能完成就不要写成 3 秒", "自定义内容是建议"} {
		if !strings.Contains(system, want) {
			t.Fatalf("script knowledge system missing %q: %s", want, system)
		}
	}
}

func TestVideoScriptKnowledgeModelPoliciesKeepSemanticContract(t *testing.T) {
	active := []*videoScriptActiveKnowledge{
		{ID: videoScriptKnowledgeModelPrefix + VideoReplicationKnowledgeWan, Name: "Wan", Scope: "model", Content: "管理员 Wan 规则"},
		{ID: videoScriptKnowledgeModelPrefix + VideoReplicationKnowledgeMiniMax, Name: "MiniMax", Scope: "model", Content: "管理员 MiniMax 规则"},
	}
	system := videoScriptKnowledgeSystem(active)
	for _, want := range []string{
		"系统与安全规则 > 用户明确要求",
		"模型适配只改变提示词的表达方式",
		"台词说不完时删减台词",
		"动作已经完成就切镜",
		"Wan：按“主体—场景—运动—美学控制—风格—声音”顺序编译",
		"MiniMax：保留物理过程和方括号运镜语法",
		"管理员 Wan 规则",
		"管理员 MiniMax 规则",
	} {
		if !strings.Contains(system, want) {
			t.Fatalf("script model policy missing %q: %s", want, system)
		}
	}
	if got := videoScriptKnowledgeModelPolicies([]*videoScriptActiveKnowledge{{ID: "model:unknown", Scope: "model"}}); !strings.Contains(got, "通用模型编译") {
		t.Fatalf("unknown model should use conservative compiler policy: %s", got)
	}
}

func TestVideoReplicationAdaptVoice(t *testing.T) {
	params := VideoReplicationParameters{GenerateAudio: true, AudioMode: "generate"}
	if !videoReplicationAdaptVoice(VideoReplicationTypeProduct, params, "") {
		t.Fatal("product replacement should adapt voiceover")
	}
	if videoReplicationAdaptVoice(VideoReplicationTypeModel, params, "") {
		t.Fatal("model-only replacement without notes keeps the original lines")
	}
	if videoReplicationAdaptVoice(VideoReplicationTypeModel, params, "突出防水") {
		t.Fatal("visual notes must not change the voiceover")
	}
	params.RewriteVoice = true
	if !videoReplicationAdaptVoice(VideoReplicationTypeModel, params, "") {
		t.Fatal("explicit rewrite intent ignored")
	}
	params.AudioMode = "mute"
	if videoReplicationAdaptVoice(VideoReplicationTypeProduct, params, "") {
		t.Fatal("muted output never adapts voiceover")
	}
}

func TestVideoReplicationSubtitleCuesFollowVoiceover(t *testing.T) {
	cues := videoReplicationSubtitleCues("姐妹们，这款面霜真的好用！一抹就化开。", 1000, 5000)
	if len(cues) != 3 {
		t.Fatalf("want 3 cues, got %d: %+v", len(cues), cues)
	}
	joined := ""
	end := int64(0)
	for _, cue := range cues {
		joined += cue.Text
		if cue.StartMs < end || cue.DurationMs <= 0 {
			t.Fatalf("cues overlap or empty: %+v", cues)
		}
		end = cue.StartMs + cue.DurationMs
	}
	if joined != "姐妹们这款面霜真的好用！一抹就化开" || end > 6000 {
		t.Fatalf("unexpected cues %q end %d", joined, end)
	}
}

func TestVideoReplicationCleanVoiceover(t *testing.T) {
	if got := videoReplicationCleanVoiceover("（笑）“这款保温杯”真的绝了😍  一整天都热乎"); got != "这款保温杯真的绝了 一整天都热乎" {
		t.Fatalf("got %q", got)
	}
}
