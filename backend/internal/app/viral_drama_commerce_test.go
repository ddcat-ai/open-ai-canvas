package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func TestDramaCommerceRequiresKnownStyleBeforePaidAnalysis(t *testing.T) {
	for _, style := range viraldirector.DramaStyles {
		p := VideoReplicationParameters{Viral: &ViralPlanOptions{Stage: "recognize", Format: viraldirector.DramaCommerceFormat, DramaStyle: style.ID}}
		if err := validateViralPlanOptions(&p); err != nil {
			t.Fatalf("%s: %v", style.ID, err)
		}
		if p.Viral.Scene != "电商带货" || validateViralDramaStyle(p.Viral, true) != nil {
			t.Fatalf("style did not retain commerce semantics: %+v", p.Viral)
		}
	}
	options := &ViralPlanOptions{Stage: "recognize", Format: viraldirector.DramaCommerceFormat}
	if validateViralDramaStyle(options, false) != nil || validateViralDramaStyle(options, true) != nil {
		t.Fatal("automatic direction must allow recognition without a fixed preset")
	}
	options.DramaStyle = "invented-style"
	if validateViralDramaStyle(options, false) == nil {
		t.Fatal("unknown style accepted")
	}
	options.Format, options.DramaStyle = "talking-sell", "family-warmth"
	if validateViralDramaStyle(options, false) == nil {
		t.Fatal("another creation format accepted hidden drama parameters")
	}
}

func TestDramaCommerceAcceptsReferenceVideoAndRejectsStaleBatch(t *testing.T) {
	options := &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: "family-warmth"}
	assets := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetProductImage}, {Category: model.VideoReplicationAssetViralReference}, {Category: model.VideoReplicationAssetVoiceAudio}}
	if err := validateViralDramaAssets(options, assets); err != nil {
		t.Fatal(err)
	}
	assets = append(assets, model.VideoReplicationAsset{Category: model.VideoReplicationAssetReferenceVideo})
	if err := validateViralDramaAssets(options, assets); err != nil {
		t.Fatal(err)
	}
	inputs := &ViralScriptInputs{Format: options.Format, DramaStyle: options.DramaStyle}
	if !viralDramaBatchMatches(inputs, options) {
		t.Fatal("unchanged style rejected")
	}
	options.DramaStyle = "mystery-twist"
	if viralDramaBatchMatches(inputs, options) || viralDramaBatchMatches(nil, options) || viralDramaBatchMatches(inputs, nil) {
		t.Fatal("changed style or missing snapshot reused an old script")
	}
	params := VideoReplicationParameters{ProductName: "随行便携保温杯特别系列", Viral: options}
	inputs.MediaDigest, inputs.ProductName = viralMediaDigest(nil, params), params.ProductName
	if !viralScriptMaterialsMatch(inputs, params, nil, nil) {
		t.Fatal("unchanged product name rejected")
	}
	params.ProductName = "另一件商品"
	if viralScriptMaterialsMatch(inputs, params, nil, nil) {
		t.Fatal("changed product name reused an old script")
	}
}

func TestDramaCommerceKnowledgeSelectsOnlyChosenStyleAndHonorsAdmin(t *testing.T) {
	svc, db, _, _ := creationTestService(t)
	params := VideoReplicationParameters{Model: "seedance", Viral: &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: "family-warmth"}}
	key := svc.videoScriptKnowledgeKey(params, params.Viral.Format)
	content := videoScriptKnowledgeSystem(svc.videoScriptKnowledgeFor(params, params.Viral.Format))
	if !strings.Contains(content, "家庭温情") || strings.Contains(content, "短剧带货剧情风格：悬疑反转") {
		t.Fatal("style retrieval mixed unrelated styles")
	}
	setting := VideoReplicationSetting{ScriptKnowledge: []VideoScriptKnowledgeBase{{ID: "drama-style:family-warmth", Enabled: true, Content: "管理员新规则：以整理餐桌的动作完成和解"}}}
	raw, _ := json.Marshal(setting)
	row := model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: string(raw)}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	content = videoScriptKnowledgeSystem(svc.videoScriptKnowledgeFor(params, params.Viral.Format))
	if !strings.Contains(content, "管理员新规则") || svc.videoScriptKnowledgeKey(params, params.Viral.Format) == key {
		t.Fatal("admin customization was not loaded or fingerprinted")
	}
	setting.ScriptKnowledge[0].Enabled = false
	raw, _ = json.Marshal(setting)
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", videoReplicationSettingKey).Update("value_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	content = videoScriptKnowledgeSystem(svc.videoScriptKnowledgeFor(params, params.Viral.Format))
	if strings.Contains(content, "管理员新规则") || strings.Contains(content, "短剧带货剧情风格：家庭温情") {
		t.Fatal("disabled style was silently reintroduced")
	}
	for _, style := range viraldirector.DramaStyles {
		if _, err := normalizeVideoScriptKnowledge([]VideoScriptKnowledgeBase{{ID: videoScriptKnowledgeDramaPrefix + style.ID, Enabled: true, Content: "自定义剧情规则"}}); err != nil {
			t.Fatalf("admin cannot save %s: %v", style.ID, err)
		}
	}
}

func TestDramaCommerceRecognitionContextIncludesAllChoices(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	params := VideoReplicationParameters{ProductName: "通勤随行保温杯特别系列", Model: "seedance", Ratio: "9:16", Resolution: "1080p", TargetSeconds: 30, GenerateAudio: true,
		Viral: &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: "workplace-comeback", Stage: "recognize", Language: "英文", VideoStyle: "电影质感", ContentType: "带货类", FilmingMethod: "情景演绎", Supplement: "开会之前，保留杯身图案", Bindings: []ViralVoiceBinding{{AudioResourceID: "voice-a", ImageResourceIDs: []string{"cast-a"}, Role: "主角", Default: true}}}}
	context := svc.viralDramaRecognitionContext(params)
	for _, want := range []string{"通勤随行保温杯特别系列", "职场逆袭", "30", "9:16", "1080p", "英文", "电影质感", "情景演绎", "带货类", "开会之前", "voice-a", "cast-a", "主角", "insight.scenarios", "建议不当成图片事实"} {
		if !strings.Contains(context, want) {
			t.Errorf("recognition context missing %s", want)
		}
	}
	if err := validateVideoReplicationParameters(&params); err != nil {
		t.Fatalf("valid long product name rejected: %v", err)
	}
	params.ProductName = strings.Repeat("字", 61)
	if validateVideoReplicationParameters(&params) == nil {
		t.Fatal("overlong name accepted")
	}
}

func TestDramaCommerceReferenceStyleStaysExplicit(t *testing.T) {
	params := VideoReplicationParameters{ProductName: "随行杯", Viral: &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: "reference"}}
	brief := viralDramaBrief(params)
	if brief["剧情风格ID"] != "reference" || brief["剧情风格"] != "从参考识别" {
		t.Fatalf("reference style was not preserved in request: %+v", brief)
	}
	instructions := viralDramaDeliveryInstructions(&ViralScriptInputs{Format: viraldirector.DramaCommerceFormat, DramaStyle: "reference"})
	for _, want := range []string{"从参考识别", "题材、年代、媒介", "不得擅自改成古装、穿越"} {
		if !strings.Contains(instructions, want) {
			t.Fatalf("reference delivery instructions missing %q: %s", want, instructions)
		}
	}
}

func TestAncientAbsurdCommerceLoadsSuppliedSkillAndExecutionLocks(t *testing.T) {
	style, ok := viraldirector.FindDramaStyle("ancient-absurd-commerce")
	if !ok || style.Label != "古代无厘头卖货" {
		t.Fatal("ancient absurd commerce style is missing")
	}
	svc, _, _, _ := creationTestService(t)
	params := VideoReplicationParameters{Model: "seedance", Viral: &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: style.ID}}
	knowledge := videoScriptKnowledgeSystem(svc.videoScriptKnowledgeFor(params, params.Viral.Format))
	for _, want := range []string{"核心喜剧公式", "大量同款或同类型商品", "成品视角", "身份保持", "不默认改成30秒或16:9"} {
		if !strings.Contains(knowledge, want) {
			t.Errorf("knowledge omitted %q", want)
		}
	}
	execution := viralDramaDeliveryInstructions(&ViralScriptInputs{Format: params.Viral.Format, DramaStyle: style.ID})
	for _, want := range []string{"第0秒已在冲突", "每1–3秒推进", "五官相对比例", "多人分别绑定不同参考图", "衣服、鞋", "安全错位机位"} {
		if !strings.Contains(execution, want) {
			t.Errorf("execution omitted %q", want)
		}
	}
}

func TestDramaCommerceExecutionAppliesToEveryDirection(t *testing.T) {
	for _, style := range viraldirector.DramaStyles {
		got := viralDramaDeliveryInstructions(&ViralScriptInputs{Format: viraldirector.DramaCommerceFormat, DramaStyle: style.ID})
		if !strings.Contains(got, "第0秒已在冲突") || !strings.Contains(got, "多人分别绑定不同参考图") {
			t.Errorf("execution contract missing for %s", style.ID)
		}
	}
	for _, style := range []string{"reference", "custom", ""} {
		got := viralDramaDeliveryInstructions(&ViralScriptInputs{Format: viraldirector.DramaCommerceFormat, DramaStyle: style})
		if style != "" && !strings.Contains(got, "第0秒已在冲突") {
			t.Errorf("execution contract missing for %s", style)
		}
	}
}

func TestDramaCharacterBindingsFollowProviderImageOrder(t *testing.T) {
	inputs := &ViralScriptInputs{Format: viraldirector.DramaCommerceFormat, DramaStyle: "custom"}
	materials := []ViralMaterialAnalysis{
		{ResourceID: "product", Description: "【商品】白色保温杯"},
		{ResourceID: "lead", Description: "【人物】短发，蓝色外套"},
		{ResourceID: "scene", Description: "【场景】古代街市"},
		{ResourceID: "rival", Description: "【人物+商品】长发，红色长袍"},
	}
	images := []model.VideoReplicationAsset{{ResourceID: "product"}, {ResourceID: "lead"}, {ResourceID: "rival"}}
	got := viralDramaIdentityBindings(inputs, materials, images)
	for _, want := range []string{"@图片2", "短发，蓝色外套", "@图片3", "长发，红色长袍", "脸保持不变", "只执行本段镜头"} {
		if !strings.Contains(got, want) {
			t.Errorf("identity binding omitted %q: %s", want, got)
		}
	}
	if strings.Contains(got, "古代街市") || viralDramaIdentityBindings(nil, materials, images) != "" {
		t.Fatal("non-character or non-drama references entered character bindings")
	}
}

func TestDramaCommerceRecentSearchUsesProductAndStyle(t *testing.T) {
	t.Setenv("BRAVE_SEARCH_API_KEY", "test-only")
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	http.DefaultTransport = viralSearchTransport(func(r *http.Request) (*http.Response, error) {
		for _, want := range []string{"随行杯", "家居", "家庭温情", "短剧", "带货"} {
			if !strings.Contains(r.URL.Query().Get("q"), want) {
				t.Errorf("query omitted %s", want)
			}
		}
		body := `{"web":{"results":[{"title":"家庭照顾小故事","url":"https://www.douyin.com/video/123","page_age":"` + time.Now().UTC().Format(time.RFC3339) + `"}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	got, err := (&Service{}).viralTrendContext(context.Background(), ViralInsight{Name: "随行杯", Category: "家居"}, &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: "family-warmth"}, "抖音")
	if err != nil || !strings.Contains(got, "家庭照顾小故事") || !strings.Contains(got, "热度未核验") {
		t.Fatalf("recent evidence missing: %s %v", got, err)
	}
}

func TestDramaCommercePlanningSendsStyleAssetsParametersAndKeepsSnapshot(t *testing.T) {
	for _, name := range []string{"direct", "studio", "studio-web"} {
		t.Run(name, func(t *testing.T) {
			webSearch := name == "studio-web"
			mode := strings.TrimSuffix(name, "-web")
			svc, db, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			t.Setenv("BRAVE_SEARCH_API_KEY", "")
			t.Setenv("VOLC_WEB_SEARCH_API_KEY", "test-only")
			t.Setenv("VOLC_WEB_SEARCH_URL", "")
			previous := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = previous })
			http.DefaultTransport = viralSearchTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "open.feedcoopapi.com" {
					return previous.RoundTrip(r)
				}
				if !webSearch {
					t.Error("requested web search with the studio toggle off")
				}
				body := `{"Result":{"WebResults":[{"Title":"参考案例：递杯化解误会","Url":"https://www.douyin.com/video/123","PublishTime":"` + time.Now().UTC().Format(time.RFC3339) + `","Summary":"用递杯动作接续可见的矛盾"}]}}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})
			plan, _, _ := viralChunkFixture(15)
			plan.Overview = []string{"家庭温情：用一次递杯表达关心。"}
			for i, role := range viraldirector.Structure(viraldirector.DramaCommerceFormat) {
				plan.Narrative[i].Role = role
			}
			for i := range plan.Shots {
				plan.Shots[i].Visual = "@图片2人物拿起@图片1水杯回应家人的关心"
				plan.Shots[i].Camera = "中景固定机位"
				plan.Shots[i].Evidence = "@图片1杯身与杯盖"
				plan.Shots[i].Performance = "听到呼唤，抬眼确认，递出水杯"
				plan.Shots[i].Transition = "沿递杯动作接下一镜"
			}
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				system, prompt, stream, _ := viralChunkRequest(t, r)
				if strings.Contains(system, "独立脚本质检员") {
					viralChunkRespond(w, map[string]any{"pass": true, "issues": []any{}}, stream)
					return
				}
				calls++
				for _, want := range []string{"家庭温情", "family-warmth", "随行保温杯特别系列", "9:16", "1080p", "15", "保留杯身图案", "蓝色外套", "@图片2", "参考音色", "温和女声", "音频1", "英文", "电商 Agent 剧本创作知识库", "0–1 秒直接切进", "1–3 秒只留一个具体悬念", "关掉声音也要能从画面看懂"} {
					if !strings.Contains(system+prompt, want) {
						t.Errorf("planning request missing %s", want)
					}
				}
				if strings.Contains(prompt, "参考案例：递杯化解误会") != webSearch ||
					strings.Contains(system, "# 联网案例转译") != webSearch {
					t.Errorf("planner sources or research skill did not match webSearch=%v", webSearch)
				}
				viralChunkRespond(w, plan, stream)
			}))
			defer upstream.Close()
			channel := model.ModelChannel{ID: "drama-plan", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL, APIKey: "test"}
			profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "planner")
			profile.Text.References.MaxImages = 3
			planner := model.ChannelModel{ID: "drama-planner", ChannelID: channel.ID, ModelKey: "planner", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}
			setting := model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"drama-planner","channelId":"drama-plan","modelKey":"planner"}}`}
			for _, row := range []any{&channel, &planner, &setting} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			options := &ViralPlanOptions{Format: viraldirector.DramaCommerceFormat, DramaStyle: "family-warmth", Mode: mode, WebSearch: webSearch, Scene: "电商带货", Language: "英文", Supplement: "保留杯身图案", Count: 1, Bindings: []ViralVoiceBinding{{AudioResourceID: "voice", Role: "母亲", Default: true}}}
			params := VideoReplicationParameters{Viral: options, ProductName: "随行保温杯特别系列", Model: "seedance", Ratio: "9:16", Resolution: "1080p", TargetSeconds: 15, ShotSeconds: []int{15}}
			analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: params.ProductName}, Materials: []ViralMaterialAnalysis{{ResourceID: "product", Name: "图片1", Description: "杯身图案"}, {ResourceID: "cast", Name: "图片2", Description: "【人物】蓝色外套"}}, VoiceProfiles: map[string]string{"voice": "温和女声"}}}
			assets := []model.VideoReplicationAsset{{ResourceID: "product", Category: model.VideoReplicationAssetProductImage}, {ResourceID: "cast", Category: model.VideoReplicationAssetViralReference}, {ResourceID: "voice", Category: model.VideoReplicationAssetVoiceAudio}}
			batch, err := svc.planViralScripts(context.Background(), "user", &model.VideoReplicationProject{ID: "draft"}, params, assets, analysis, func(string, int) {})
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 || batch.Inputs.DramaStyle != options.DramaStyle || batch.Inputs.ProductName != params.ProductName || len(batch.Inputs.VoiceResourceIDs) != 1 || !strings.Contains(viralDramaDeliveryInstructions(batch.Inputs), "家庭温情") {
				t.Fatalf("snapshot or final model instructions lost choices: %+v calls=%d", batch.Inputs, calls)
			}
			research := batch.Inputs.WebResearch
			if (research != nil) != webSearch || (research != nil && (research.Status != "found" || len(research.Sources) != 1)) {
				t.Fatalf("wrong research snapshot for webSearch=%v: %+v", webSearch, research)
			}
		})
	}
}
