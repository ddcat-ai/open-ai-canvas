package production

import (
	"fmt"
	"strings"
	"testing"
)

func TestExtractJSONObjectToleratesFences(t *testing.T) {
	raw := "好的，结果如下：\n```json\n{\"a\":1}\n```"
	got, err := ExtractJSONObject(raw)
	if err != nil || got != `{"a":1}` {
		t.Fatalf("got %q err %v", got, err)
	}
	if _, err := ExtractJSONObject("没有 JSON"); err == nil {
		t.Fatal("expected error")
	}
}

func TestReferenceTokensNormalizeAndFlagUnknownNumbers(t *testing.T) {
	text := CleanWrittenPrompt("林逸（@参考图1）站在石碑（参考图 3）旁，王镇山（参考图5）冷笑。")
	if text != "林逸（参考图1）站在石碑（参考图3）旁，王镇山（参考图5）冷笑。" {
		t.Fatalf("tokens must be normalized: %q", text)
	}
	if unknown := UnknownReferenceTokens(text, 4); len(unknown) != 1 || unknown[0] != "参考图5" {
		t.Fatalf("only out-of-range references are unknown: %v", unknown)
	}
}

func TestRewriteReferenceTokensKeepsAssetIdentityWhenOrderChanges(t *testing.T) {
	prompt := "@参考图1站在参考图 2前，参考图10保持不变。"
	got := RewriteReferenceTokens(prompt, map[string]string{"参考图1": "参考图2", "参考图2": "参考图1"})
	if got != "参考图2站在参考图1前，参考图10保持不变。" {
		t.Fatalf("references must be rewritten once without collisions: %q", got)
	}
}

func TestSegmentVideoPromptKeepsReferencesForSameNameAssets(t *testing.T) {
	prompt := SegmentVideoPrompt(SegmentPromptInput{
		References: []SegmentReference{
			{Label: "参考图1", Kind: "character", Name: "同名", Detail: "白衣青年"},
			{Label: "参考图2", Kind: "prop", Name: "同名", Detail: "红色钥匙"},
			{Label: "参考图3", Kind: "scene", Name: "同名", Detail: "蓝色房间"},
		},
		Shots: []SegmentShot{{DurationMs: 3000, Action: "青年拿起钥匙"}},
	})
	for _, label := range []string{"参考图1", "参考图2", "参考图3"} {
		if !strings.Contains(prompt, "同名（"+label+"）") {
			t.Fatalf("same names must not overwrite reference labels: %s", prompt)
		}
	}
}

func TestSegmentWriterPromptSeparatesUnavailableReferences(t *testing.T) {
	in := SegmentPromptInput{
		References: []SegmentReference{
			{Label: "参考图1", Kind: "character", Name: "甲"},
			{Kind: "scene", Name: "荒坡土坟", Detail: "只能按文字设定"},
			{Kind: "image", Name: "亲戚家客厅", Detail: "只能按文字设定"},
		},
		Shots: []SegmentShot{{DurationMs: 5000, Action: "甲走进客厅"}},
	}
	prompt := SegmentWriterPrompt(in, "", nil)
	if !strings.Contains(prompt, "本段只会附带参考图1") {
		t.Fatalf("available reference list missing: %s", prompt)
	}
	if strings.Contains(prompt, "参考图2") || strings.Contains(prompt, "参考图3") {
		t.Fatalf("unavailable references must not receive labels: %s", prompt)
	}
	if !strings.Contains(prompt, "荒坡土坟") || !strings.Contains(prompt, "亲戚家客厅") {
		t.Fatalf("unavailable assets must remain as text context: %s", prompt)
	}
}

func TestParsePlanCoversEveryChapterInBatch(t *testing.T) {
	batch := []Chapter{{Index: 1, Title: "一", Text: "甲"}, {Index: 2, Title: "二", Text: "乙"}, {Index: 3, Title: "三", Text: "丙"}}
	raw := `{"episodes":[{"title":"开端","chapters":[1,"2",9],"synopsis":"开端剧情"}]}`
	episodes, err := ParsePlan(raw, batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(episodes) != 2 {
		t.Fatalf("want 2 episodes (one planned + one gap fill), got %d", len(episodes))
	}
	if got := episodes[0].Chapters; len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("chapter 9 is outside the batch and must be dropped: %v", got)
	}
	if episodes[1].Chapters[0] != 3 {
		t.Fatalf("uncovered chapter must become its own episode: %+v", episodes[1])
	}
}

func TestParseBibleDeduplicatesNames(t *testing.T) {
	raw := `{"characters":[{"name":"萧炎"},{"name":" 萧炎 "},{"name":"药老"}],"scenes":[{"name":"萧家"},{"name":"萧家"}]}`
	bible, err := ParseBible(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(bible.Characters) != 2 || len(bible.Scenes) != 1 {
		t.Fatalf("unexpected bible: %+v", bible)
	}
}

func TestParseBibleDoesNotDuplicateBaseLook(t *testing.T) {
	raw := `{"characters":[{"name":"主角","gender":"男","age":"青年","appearance":"黑发，白衣。","looks":[
		{"name":"初始造型","appearance":"初次登场的白衣少年"},
		{"name":"日常","appearance":" 黑发 白衣 "},
		{"name":"初登场","appearance":"男，青年，黑发白衣"},
		{"name":"夜行","appearance":"黑色夜行衣，蒙面","fromChapter":5},
		{"name":"潜行","appearance":"黑色夜行衣 蒙面"}
	]},{"name":"配角","appearance":"红衣","looks":[]}]}`
	bible, err := ParseBible(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(bible.Characters[0].Looks) != 1 || bible.Characters[0].Looks[0].Name != "夜行" || len(bible.Characters[1].Looks) != 0 {
		t.Fatalf("only an actual costume change should create another look: %+v", bible.Characters)
	}
}

func TestParseScriptDropsEmptyShotsAndClearsSpeaker(t *testing.T) {
	raw := `{"shots":[{"action":"他抬头","speaker":"萧炎","dialogue":""},{"speaker":"x"}]}`
	result, err := ParseScriptWithDiagnostics(raw)
	if err != nil {
		t.Fatal(err)
	}
	shots := result.Shots
	if len(shots) != 1 || shots[0].Speaker != "" || shots[0].ImagePrompt != "他抬头" {
		t.Fatalf("unexpected shots: %+v", shots)
	}
}

func TestShotDurationFollowsDialogue(t *testing.T) {
	if got := ShotDurationMs(3, "台词"); got != 3000 {
		t.Fatalf("script hint wins over a short line, got %d", got)
	}
	if got := ShotDurationMs(0, ""); got != 4500 {
		t.Fatalf("default duration, got %d", got)
	}
	if got := ShotDurationMs(40, ""); got != 8000 {
		t.Fatalf("script hints are clamped to the pacing max, got %d", got)
	}
	if got := ShotDurationMs(0, strings.Repeat("话", 90)); got != 20500 {
		t.Fatalf("long dialogue must not be cut, got %d", got)
	}
	if got := ShotDurationMs(0, strings.Repeat("话", 400)); got != MaxStoryboardShotSeconds*1000 {
		t.Fatalf("absolute shot cap, got %d", got)
	}
}
func TestImportedShotKeepsWrittenDuration(t *testing.T) {
	rules := StoryboardSettings{Pacing: PacingFast, Dialogue: DialogueStandard}
	model := DurationOptions{Values: []int{5, 10, 15}}
	durations, _, err := rules.PlanWrittenTiming([]ScriptShot{{DurationSeconds: 8}, {}}, true, model)
	if err != nil || len(durations) != 2 || durations[0] != 8000 || durations[1] != 2500 {
		t.Fatalf("keep authored timing, infer only the missing duration: %v, %v", durations, err)
	}
	for _, shot := range []ScriptShot{{DurationSeconds: 1, Dialogue: strings.Repeat("话", 18)}, {DurationSeconds: 90}, {DurationSeconds: -2}} {
		if _, _, err := rules.PlanWrittenTiming([]ScriptShot{shot}, true, model); err == nil {
			t.Fatalf("infeasible authored timing must be reported: %+v", shot)
		}
	}
}

func TestStoryboardRules(t *testing.T) {
	fast := StoryboardSettings{Pacing: PacingFast, Dialogue: DialogueDense, SegmentMode: SegmentFixed, SegmentSeconds: 10}
	if got := fast.ShotMs(9, ""); got != 4000 {
		t.Fatalf("fast pacing caps shots at 4s, got %d", got)
	}
	if got := fast.ShotTarget(300); got != 120 {
		t.Fatalf("5 minutes of 2.5s shots is 120 shots, got %d", got)
	}
	if got := fast.LineTarget(300); got != 100 {
		t.Fatalf("dense dialogue is a line every 3 seconds, got %d", got)
	}
	upTo15 := DurationOptions{Max: 15}
	if got := fast.SegmentLimits(upTo15); got != (SegmentLimits{Mode: SegmentFixed, MinMs: 10000, MaxMs: 10000}) {
		t.Fatalf("fixed segment keeps its length under the model max: %+v", got)
	}
	if got := (StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 30}).SegmentLimits(upTo15); got.MaxMs != 15000 {
		t.Fatalf("fixed segment is capped by the model max: %+v", got)
	}
	if got := (StoryboardSettings{}).SegmentLimits(upTo15); got != (SegmentLimits{Mode: SegmentRange, MinMs: 8000, MaxMs: 15000}) {
		t.Fatalf("default range under model max: %+v", got)
	}
	if got := (StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 20, SegmentMaxSeconds: 8}).SegmentLimits(upTo15); got != (SegmentLimits{Mode: SegmentRange, MinMs: 8000, MaxMs: 15000}) {
		t.Fatalf("range is ordered and capped by the model max: %+v", got)
	}
	// 模型下限在每种模式下都生效，智能模式也不例外；设置的上限低于模型下限时抬到模型下限。
	fiveToTen := DurationOptions{Values: []int{10, 5}}
	if got := (StoryboardSettings{SegmentMode: SegmentAuto}).SegmentLimits(fiveToTen); got != (SegmentLimits{Mode: SegmentAuto, MinMs: 5000, MaxMs: 10000}) {
		t.Fatalf("auto segment uses the model min and max: %+v", got)
	}
	if got := (StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 4}).SegmentLimits(fiveToTen); got != (SegmentLimits{Mode: SegmentFixed, MinMs: 5000, MaxMs: 5000}) {
		t.Fatalf("fixed segment is raised to the model min: %+v", got)
	}
	if got := (StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 4, SegmentMaxSeconds: 8}).SegmentLimits(DurationOptions{Min: 6, Max: 30, Step: 1}); got != (SegmentLimits{Mode: SegmentRange, MinMs: 6000, MaxMs: 8000}) {
		t.Fatalf("range minimum is raised to the model min: %+v", got)
	}
	if got := (StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 4, SegmentMaxSeconds: 4}).SegmentLimits(DurationOptions{Min: 5, Max: 30, Step: 1}); got != (SegmentLimits{Mode: SegmentRange, MinMs: 5000, MaxMs: 5000}) {
		t.Fatalf("range below the model min becomes the model min: %+v", got)
	}
	if auto := (StoryboardSettings{SegmentMode: SegmentAuto}).PromptRules(300, (StoryboardSettings{SegmentMode: SegmentAuto}).SegmentLimits(fiveToTen), SourceScript); !strings.Contains(auto, "单段 5–10 秒") || !strings.Contains(auto, "最短 5 秒") {
		t.Fatalf("auto prompt rules must state the model minimum:\n%s", auto)
	}
	rules := fast.PromptRules(300, fast.SegmentLimits(upTo15), SourceScript)
	for _, want := range []string{"每 10 秒一个剧情段", "快节奏", "各段镜数按事件决定", "每 3 秒有一句", "参考全集 100 句", "逐字取自原文"} {
		if !strings.Contains(rules, want) {
			t.Fatalf("prompt rules missing %q:\n%s", want, rules)
		}
	}
	forced := StoryboardSettings{Transition: TransitionBlack}
	if forced.EffectiveTransition("cut", false) != TransitionBlack || forced.EffectiveTransition("", true) != TransitionCut {
		t.Fatalf("forced transition applies to every cut but never before the first shot")
	}
	if (StoryboardSettings{}).EffectiveTransition("闪白", false) != TransitionWhite {
		t.Fatalf("auto mode keeps the script transition")
	}
	if !strings.Contains(ScriptPrompt(ScriptContext{Segment: fast.SegmentLimits(upTo15), Settings: Settings{EpisodeSeconds: 300, Storyboard: fast}}), "建议最多 120 镜") {
		t.Fatalf("script prompt must use the storyboard shot target")
	}
}

func TestSnapVideoSeconds(t *testing.T) {
	if got := SnapVideoSeconds(4700, DurationOptions{Values: []int{10, 5}}); got != 5 {
		t.Fatalf("want 5, got %d", got)
	}
	if got := SnapVideoSeconds(5100, DurationOptions{Values: []int{5, 10}}); got != 10 {
		t.Fatalf("want 10, got %d", got)
	}
	if got := SnapVideoSeconds(3200, DurationOptions{Min: 2, Max: 12, Step: 1}); got != 4 {
		t.Fatalf("want 4, got %d", got)
	}
	if got := SnapVideoSeconds(20000, DurationOptions{Values: []int{5, 10}}); got != 10 {
		t.Fatalf("longest available, got %d", got)
	}
}

func TestCastIndexMatchesAliases(t *testing.T) {
	index := NewCastIndex()
	index.Add("c1", "萧炎", "炎儿", "萧少爷")
	if id, ok := index.Lookup("炎儿"); !ok || id != "c1" {
		t.Fatal("alias lookup failed")
	}
	if _, ok := index.Lookup("药老"); ok {
		t.Fatal("unexpected match")
	}
}

func TestSampleNovelRespectsBudget(t *testing.T) {
	chapters := make([]Chapter, 100)
	for i := range chapters {
		chapters[i] = Chapter{Index: i + 1, Title: "章", Text: strings.Repeat("字", 2000)}
	}
	sample := SampleNovel(chapters, 10000)
	if n := len([]rune(sample)); n > 11000 {
		t.Fatalf("sample too long: %d", n)
	}
	if !strings.Contains(sample, "节选") {
		t.Fatal("later chapters should be sampled")
	}
}

func TestSegmentShotsGroupsScenesIntoReviewableBlocks(t *testing.T) {
	scenes := []string{"大厅", "大厅", "大厅", "大厅", "后山", "后山", "后山", "后山", "后山", "后山", "后山", "后山", "后山", "后山", "后山", "后山", "门口"}
	durations := make([]int64, len(scenes))
	for i := range durations {
		durations[i] = 2000
	}
	segments := SegmentShotsForVideo(scenes, durations, SegmentLimits{Mode: SegmentAuto})
	covered := 0
	for _, segment := range segments {
		if segment.Start != covered {
			t.Fatalf("segments must be contiguous: %+v", segments)
		}
		covered = segment.End
	}
	if covered != len(scenes) {
		t.Fatalf("segments must cover all shots: %d/%d", covered, len(scenes))
	}
	if segments[0].Title != "大厅" || segments[0].End != 4 {
		t.Fatalf("first scene should be its own segment: %+v", segments[0])
	}
	last := segments[len(segments)-1]
	if last.Title != "门口" || last.End-last.Start != 1 {
		t.Fatalf("a single shot in a new scene starts its own segment: %+v", segments)
	}
}

func TestSegmentVideoPrompt(t *testing.T) {
	prompt := SegmentVideoPrompt(SegmentPromptInput{
		Index: 2, Count: 4, Title: "神丹入腹", AspectRatio: "9:16", Style: "国漫3D", Language: "中文", GenerateAudio: true, FirstFrame: true,
		References: []SegmentReference{{Label: "参考图1", Kind: "character", Name: "陆沉", Detail: "18岁少年，粗麻道袍", Voice: "低沉青年音"}, {Label: "参考图2", Kind: "scene", Name: "演武台", Detail: "汉白玉浮空台"}},
		Shots: []SegmentShot{
			{ShotSize: "特写", Camera: "推", ImagePrompt: "陆沉趴在泥里", Action: "陆沉吞下神丹", Speaker: "二狗", Dialogue: "张嘴！", DurationMs: 5500},
			{ShotSize: "中景", Camera: "固定", Action: "金色气浪炸开", DurationMs: 6000, Transition: TransitionBlack},
		},
	})
	for _, want := range []string{
		"第3段视频《神丹入腹》", "11.5秒｜9:16｜国漫3D｜中文对白｜无字幕｜2个镜头",
		"视频请求将以第2段尾帧作首帧", "陆沉（参考图1）：18岁少年", "演武台（参考图2）：汉白玉浮空台", "陆沉：低沉青年音",
		"【00.00—05.50秒｜镜头一：特写·推】", "85mm特写，随情绪推近。", "二狗：“张嘴！”",
		"【05.50—11.50秒｜镜头二：中景】", "本镜从黑场淡入。", "作为第4段的接续基准",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("segment prompt missing %q:\n%s", want, prompt)
		}
	}
	pending := SegmentVideoPrompt(SegmentPromptInput{Index: 1, Count: 4, Shots: []SegmentShot{{DurationMs: 3000, ImagePrompt: "雨夜"}}})
	if strings.Contains(pending, "尾帧作首帧") || !strings.Contains(pending, "未附上段画面") {
		t.Fatalf("without a tail frame the prompt must not claim one is attached:\n%s", pending)
	}
	last := SegmentVideoPrompt(SegmentPromptInput{Index: 3, Count: 4, Shots: []SegmentShot{{DurationMs: 3000}}})
	if strings.Contains(last, "接续基准") {
		t.Fatal("the last segment must not freeze for a next segment")
	}
}

func TestSegmentPromptKeepsDialogueAndNativeVoice(t *testing.T) {
	prompt := SegmentVideoPrompt(SegmentPromptInput{Index: 0, Count: 2, Language: "中文", GenerateAudio: true, Shots: []SegmentShot{{Speaker: "林逸", Dialogue: "我来守护你。", DurationMs: 5000}}, References: []SegmentReference{{Kind: "character", Name: "林逸", Voice: "少年低沉", Label: "参考图1"}}})
	for _, text := range []string{"我来守护你。", "少年低沉", "口型与台词同步", "末0.8秒"} {
		if !strings.Contains(prompt, text) {
			t.Fatalf("missing %s: %s", text, prompt)
		}
	}
}

func TestSegmentStyleLabelAndVisualDescription(t *testing.T) {
	longStyle := strings.Repeat("暖灰颗粒", 300)
	for _, test := range []struct {
		name, style, label string
		inVisual           bool
	}{
		{"胶片", longStyle, "胶片", true},
		{"", longStyle, "自定义画风", true},
		{"", "逆光\n暖灰颗粒", "自定义画风", true},
		{"", "侧光｜暖灰", "自定义画风", true},
		{"", "冷色侧光，边缘柔和。", "自定义画风", true},
		{"国漫3D", "国漫3D", "国漫3D", false},
	} {
		prompt := SegmentVideoPrompt(SegmentPromptInput{StyleName: test.name, Style: test.style, VisualRules: test.style, Shots: []SegmentShot{{DurationMs: 2000}}})
		_, body, _ := strings.Cut(prompt, "\n")
		header, _, _ := strings.Cut(body, "\n")
		_, body, _ = strings.Cut(body, "【视觉与首帧】\n")
		visual, _, _ := strings.Cut(body, "\n【")
		if header != "2秒｜9:16｜"+test.label+"｜静音画面｜无字幕｜1个镜头" || strings.Contains(visual, test.style) != test.inVisual || strings.Count(prompt, test.style) != 1 {
			t.Fatalf("style misplaced or duplicated for %q: %s", test.label, prompt)
		}
	}
}

func TestWriterUsesOneFrameSourceAndHonorsSilentVideo(t *testing.T) {
	for _, test := range []struct {
		input    SegmentPromptInput
		frame    string
		previous string
		tail     bool
	}{
		{SegmentPromptInput{Count: 2}, "首帧：", " ", true},
		{SegmentPromptInput{Index: 1, Count: 3, FirstFrame: true}, "第1段尾帧作首帧", "她面向门口", true},
		{SegmentPromptInput{Index: 1, Count: 2, TailFrameAsReference: true}, "第1段尾帧作开场参考图", "她握住门把", false},
		{SegmentPromptInput{Index: 1, Count: 3, Independent: true}, "本段独立生成", "她站在窗边", false},
	} {
		input := test.input
		input.Shots = []SegmentShot{{DurationMs: 2500, Action: "她推开门", Speaker: "甲", Dialogue: "等等。"}, {DurationMs: 4000, Action: "雨落在窗台", Transition: TransitionWhite}}
		input.References = []SegmentReference{{Kind: "character", Name: "甲", Voice: "沙哑低沉"}}
		prompt := SegmentWriterPrompt(input, test.previous, nil)
		if strings.Count(prompt, test.frame) != 1 {
			t.Fatalf("frame source %q must appear once: %s", test.frame, prompt)
		}
		rules, draft, _ := strings.Cut(prompt, "【本段素材稿】\n")
		hasPrevious := strings.TrimSpace(test.previous) != ""
		if strings.Contains(rules, "【上一段末镜的文字记录】\n"+test.previous) != hasPrevious {
			t.Fatalf("opening did not follow the available record: %s", rules)
		}
		if strings.Contains(rules, "末镜须保留") != test.tail || strings.Contains(draft, "末0.8秒动作收住、镜头停稳") != test.tail {
			t.Fatalf("tail handoff disagrees with the segment mode: %s", prompt)
		}
		for _, want := range []string{"静音出片", "甲：“等等。”", "00.00—02.50秒", "02.50—06.50秒", "本镜以短暂闪白切入", "她推开门", "雨落在窗台"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("silent writer missing %q: %s", want, prompt)
			}
		}
		for _, unwanted := range []string{"沙哑低沉", "对白由视频模型生成", "绝对无台词", "无全屏闪白"} {
			if strings.Contains(prompt, unwanted) {
				t.Fatalf("silent writer includes %q", unwanted)
			}
		}
	}
}

func TestSegmentWriterKeepsTimingAndHonorsSilentSkillPriority(t *testing.T) {
	in := SegmentPromptInput{Count: 1, CharsPerSecond: 6.5, PauseMs: 300, Shots: []SegmentShot{
		{Speaker: "甲", Dialogue: "等等。", DurationMs: 1500},
		{Speaker: "旁白", Dialogue: "雨终于停了。", DurationMs: 3200},
		{Action: "窗帘垂下", DurationMs: 1200},
	}}
	skill := &WritingSkill{Name: "对白表演", Content: "每句台词后写配音情绪。"}
	for _, audio := range []bool{false, true} {
		in.GenerateAudio = audio
		rules, draft, _ := strings.Cut(SegmentWriterPrompt(in, "", skill), "【本段素材稿】\n")
		if !strings.Contains(rules, skill.Content) || !strings.Contains(rules, "每秒约6.5字、句末余量0.3秒估算") || strings.Contains(rules, "静音设置优先") != !audio {
			t.Fatalf("incorrect writer instructions with audio=%t: %s", audio, rules)
		}
		if strings.Contains(draft, "画外对白与旁白只作表演计时") != !audio || strings.Contains(draft, "口型与台词同步") != audio {
			t.Fatalf("incorrect narration mode with audio=%t: %s", audio, draft)
		}
		if !strings.Contains(draft, "甲：“等等。”") || !strings.Contains(draft, "旁白：“雨终于停了。”") || strings.Contains(draft, "连续发声") || strings.Contains(draft, "每秒") || strings.Contains(draft, "句末留") {
			t.Fatalf("draft must keep the lines and attribution without dictating identical delivery: %s", draft)
		}
	}
	in.CharsPerSecond, in.PauseMs = DefaultCharsPerSecond, 325
	if prompt := SegmentWriterPrompt(in, "", nil); !strings.Contains(prompt, "句末余量0.325秒估算") {
		t.Fatalf("custom pause must inform the writer's capacity estimate: %s", prompt)
	}
}

func TestSegmentSoundFollowsRecordedLines(t *testing.T) {
	for _, test := range []struct {
		name, speaker, line, sound, want string
		voice                            bool
	}{
		{"对白", "甲", "我听见了。", SoundOnSet, "中文对白", true},
		{"旁白", "画外音", "风停了。", SoundOnSet, "中文旁白", false},
		{"缺省旁白", "", "风停了。", SoundAsWritten, "中文旁白", false},
		{"无词动作", "", "", SoundOnSet, "有声·无台词", false},
		{"静音表演", "甲", "我听见了。", SoundSilent, "静音画面", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := SegmentPromptInput{GenerateAudio: true, SoundMode: test.sound, Shots: []SegmentShot{{Speaker: test.speaker, Dialogue: test.line, DurationMs: 3500}}, References: []SegmentReference{{Kind: "character", Name: "甲", Voice: "沙哑低沉"}}}
			draft := SegmentVideoPrompt(in)
			if !strings.Contains(draft, "｜"+test.want+"｜") || strings.Contains(draft, "沙哑低沉") != test.voice || !strings.Contains(draft, test.line) {
				t.Fatal(draft)
			}
		})
	}
}

func TestSegmentWriterBudgetsForTheVideoModel(t *testing.T) {
	in := SegmentPromptInput{GenerateAudio: true, Count: 1, Shots: []SegmentShot{
		{DurationMs: 2800, Camera: "固定", Speaker: "甲", Dialogue: "还有谁没领到？"},
		{DurationMs: 2100, Camera: "固定", Speaker: "乙", Dialogue: "我娘。"},
	}, References: []SegmentReference{{Name: "甲", Kind: "character", Label: "参考图1"}}}
	for _, limit := range []int{0, 500, 10800} {
		in.MaxChars = limit
		in.References[0].Detail = "蓝色衣领"
		rules, material, _ := strings.Cut(SegmentWriterPrompt(in, "", nil), "【本段素材稿】\n")
		in.References[0].Detail += strings.Repeat("外衣领口缝线平整。", 80)
		longRules, longMaterial, _ := strings.Cut(SegmentWriterPrompt(in, "", nil), "【本段素材稿】\n")
		if rules != longRules || material == longMaterial || strings.TrimSpace(longMaterial) != SegmentVideoPrompt(in) {
			t.Fatalf("asset descriptions should change only the material at limit %d", limit)
		}
		if strings.Contains(rules, "正文最多") != (limit > 0) || limit > 0 && (!strings.Contains(rules, fmt.Sprintf("正文最多 %d 个字符", limit)) || !strings.Contains(rules, "每镜时间码、定稿台词")) {
			t.Fatalf("expected the model's limit and required output priorities at limit %d", limit)
		}
	}
}

func TestShortShotsKeepCinematographyInWriterAndCondense(t *testing.T) {
	in := SegmentPromptInput{Shots: []SegmentShot{{DurationMs: 1500, ShotSize: "近景", Action: "纸角滑开，露出砖瓦用料栏"}}}
	rules, draft, _ := strings.Cut(SegmentWriterPrompt(in, "", nil), "【本段素材稿】\n")
	for _, want := range []string{"【起—止秒｜镜头名】", "保持原分镜指定的切点"} {
		if !strings.Contains(rules, want) {
			t.Errorf("short-shot writing instruction missing %q", want)
		}
	}
	if !strings.Contains(draft, "00.00—01.50秒") || !strings.Contains(draft, "50mm近景") || !strings.Contains(draft, in.Shots[0].Action) {
		t.Fatal("short shot lost its time or source action")
	}
	for _, want := range []string{"已定的出镜资产、机位、动作结果和切点", "细分时码可并为连续表演"} {
		if !strings.Contains(SegmentCondensePrompt(draft, 1500), want) {
			t.Errorf("condense step discarded %q", want)
		}
	}
}

func TestSegmentDraftSeparatesDialogueTimeFromPause(t *testing.T) {
	settings := StoryboardSettings{Dialogue: DialogueDense}
	const line = "修建半地穴式的夯土屋"
	prompt := SegmentVideoPrompt(SegmentPromptInput{GenerateAudio: true, PauseMs: settings.DialoguePauseMs(), Shots: []SegmentShot{
		{DurationMs: 4500},
		{Speaker: "李浩", Dialogue: line, DurationMs: settings.ShotMs(2, line)},
	}})
	if !strings.Contains(prompt, "【04.50—"+segmentClock(4500+settings.ShotMs(2, line))+"秒｜镜头二") || !strings.Contains(prompt, "李浩：“"+line+"”") || strings.Contains(prompt, "连续发声约") {
		t.Fatalf("line timing does not match the allocated shot: %s", prompt)
	}
}

func TestSegmentCondenseKeepsShotAndHandoffConstraints(t *testing.T) {
	const original = "【窗边】\n【00.00—01.50秒｜镜头一】\n甲（参考图1）：“等等。”"
	rules, payload, _ := strings.Cut(SegmentCondensePrompt(original, 300), "<prompt>\n")
	if payload != original+"\n</prompt>\n" || strings.Contains(rules, "栏目") || strings.Contains(rules, "禁止项") {
		t.Fatalf("condensing must use the supplied structure: %s%s", rules, payload)
	}
	for _, want := range []string{"段首背景说明", "起止时间码", "镜头数量与顺序", "逐字留在原镜头", "声音模式", "作品世界锚卡", "收势时长和结束状态", "编号及其绑定对象"} {
		if !strings.Contains(rules, want) {
			t.Fatalf("condensing lost %q: %s", want, rules)
		}
	}
}

func TestAdaptationUsesConfiguredRatioCameraAndAssetEvidence(t *testing.T) {
	settings := Settings{AspectRatio: "16:9"}
	script := ScriptPrompt(ScriptContext{Settings: settings})
	bible := BiblePrompt("作品", settings, nil, 100, nil)
	late := LateAssetPrompt("作品", settings, nil, nil, "", nil)
	for _, prompt := range []string{script, bible, late} {
		if !strings.Contains(prompt, "画幅：16:9") || !strings.Contains(prompt, "appearance 必须留空") || strings.Contains(prompt, "按身份合理补全") {
			t.Fatalf("inconsistent ratio or asset policy: %s", prompt)
		}
	}
	if strings.Contains(BibleSystemPrompt()+PlanSystemPrompt()+ScriptSystemPrompt(SourceNovel, NovelDialogueVerbatim), "竖屏") || !strings.Contains(script, "摇/横移/跟/环绕/升降/手持") || !strings.Contains(script, "无需补充时留空") {
		t.Fatalf("inconsistent script contract: %s", script)
	}
}

func TestSegmentPromptCarriesWrittenCameraMoves(t *testing.T) {
	written, err := ParseStoryboardSource("运镜\t动作\t景别\t时长\n横移\t沿案走两步\t中景\t3\n摇\t从门框看向桌面\t中景\t2\n环绕\t显露柱后的人\t中景\t3\n从门外俯拍\t推门\t全景\t2")
	if err != nil || len(written) != 4 {
		t.Fatalf("imported %d shots: %v", len(written), err)
	}
	var shots []SegmentShot
	for _, shot := range written {
		shots = append(shots, SegmentShot{ShotSize: shot.ShotSize, Camera: shot.Camera, Action: shot.Action, DurationMs: int64(shot.DurationSeconds * 1000)})
	}
	for _, level := range []int{2, 5, 9} {
		draft := SegmentVideoPrompt(SegmentPromptInput{CameraMotion: level, Shots: shots})
		for _, want := range []string{"镜头一：中景·横移", "沿直线横移", "镜头二：中景·摇", "35mm中景，原地", "镜头三：中景·环绕", "24mm全景，从门外俯拍"} {
			if !strings.Contains(draft, want) {
				t.Errorf("camera level %d lost %q", level, want)
			}
		}
	}
}

func TestScriptCoverageHonorsTheSourceFormat(t *testing.T) {
	for _, format := range []string{SourceNovel, SourceScript, SourceStoryboard} {
		prompt := ScriptPrompt(ScriptContext{SourceFormat: format})
		for _, rule := range []string{"从上一镜的落点接起", "沿用当前构图和动作", "保留原稿明写的构图和出镜范围"} {
			if strings.Contains(prompt, rule) != (format != SourceStoryboard) {
				t.Errorf("%s coverage instruction %q", format, rule)
			}
		}
		for _, rule := range []string{"重复或停顿改变了含义", "先排实际对白、必要旁白和气口", "无词镜按动作或环境变化估时"} {
			if strings.Contains(prompt, rule) != (format == SourceNovel) {
				t.Errorf("%s adaptation instruction %q", format, rule)
			}
		}
	}
}

func TestSegmentPromptFollowsWrittenBlocking(t *testing.T) {
	references := []SegmentReference{{Kind: "character", Name: "程姐", Label: "参考图1"}, {Kind: "character", Name: "阿元", Label: "参考图2"}}
	for _, test := range []struct {
		name  string
		shots []SegmentShot
	}{
		{"独白", []SegmentShot{{ImagePrompt: "程姐独自数硬币", Speaker: "程姐", Dialogue: "还缺一枚。"}}},
		{"电话两端", []SegmentShot{{Scene: "值班室", ImagePrompt: "程姐对着电话报数", Speaker: "程姐", Dialogue: "只剩三枚。"}, {Scene: "值班室", ImagePrompt: "仍在程姐手边的电话", Speaker: "阿元", Dialogue: "我听见了。"}}},
		{"动作", []SegmentShot{{ImagePrompt: "车窗上的水珠", Action: "水珠沿裂纹滑落"}}},
		{"旁白空镜", []SegmentShot{{ImagePrompt: "码头空无一人", Speaker: "旁白", Dialogue: "天已经亮了。"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := SegmentPromptInput{Shots: test.shots, References: references, GenerateAudio: true}
			for _, prompt := range []string{SegmentVideoPrompt(input), SegmentWriterPrompt(input, "", nil)} {
				for _, cue := range []string{"过肩", "肩侧", "双方视线"} {
					if strings.Contains(prompt, cue) {
						t.Fatalf("异场声源或跨镜参考引入了双人机位 %q", cue)
					}
				}
				for _, shot := range test.shots {
					if !strings.Contains(prompt, shot.ImagePrompt) || !strings.Contains(prompt, shot.Dialogue) {
						t.Fatalf("镜头的既定取景或台词遗失：%+v", shot)
					}
				}
			}
		})
	}
	const framing = "从阿元的右肩过肩拍程姐，她从桌旁与他对视"
	input := SegmentPromptInput{Shots: []SegmentShot{{ImagePrompt: framing, Camera: "固定", Speaker: "程姐", Dialogue: "你也看到了？"}}, References: references, CameraMotion: 9}
	for _, prompt := range []string{SegmentVideoPrompt(input), SegmentWriterPrompt(input, "", nil)} {
		if !strings.Contains(prompt, framing) || !strings.Contains(prompt, "固定机位") {
			t.Fatal("高运镜档位遗失了分镜写明的同场过肩固定镜")
		}
	}
}

func TestScriptCoverageHonorsCameraAndPacing(t *testing.T) {
	for _, test := range []struct {
		level  int
		pacing string
	}{
		{3, PacingRelaxed}, {5, PacingStandard}, {5, PacingRapid}, {7, PacingStandard}, {10, PacingRapid},
	} {
		settings := Settings{Storyboard: StoryboardSettings{CameraMotion: test.level, Pacing: test.pacing}}
		prompt := ScriptPrompt(ScriptContext{Settings: settings, SourceFormat: SourceScript})
		if !strings.Contains(prompt, CameraMotionRule(test.level)) || !strings.Contains(prompt, pacingRules[test.pacing].label) {
			t.Errorf("运镜 %d / 节奏 %s 未按场景给出机位选择", test.level, test.pacing)
		}
	}
}

func TestSegmentShotsForVideoRespectsModelLimit(t *testing.T) {
	scenes := []string{"大殿", "大殿", "大殿", "大殿", "后山", "后山"}
	durations := []int64{5000, 5000, 5000, 5000, 4000, 4000}
	segments := SegmentShotsForVideo(scenes, durations, SegmentLimits{Mode: SegmentAuto, MaxMs: 15000})
	want := []Segment{{Start: 0, End: 2, Title: "大殿"}, {Start: 2, End: 4, Title: "大殿"}, {Start: 4, End: 6, Title: "后山"}}
	if len(segments) != len(want) {
		t.Fatalf("segments = %+v", segments)
	}
	for i := range want {
		if segments[i] != want[i] {
			t.Fatalf("segment %d = %+v, want %+v", i, segments[i], want[i])
		}
	}
	long := SegmentShotsForVideo([]string{"a", "a"}, []int64{20000, 3000}, SegmentLimits{Mode: SegmentAuto, MaxMs: 15000})
	if len(long) != 0 {
		t.Fatalf("an indivisible shot longer than the limit cannot be generated: %+v", long)
	}
	fixed := SegmentShotsForVideo(scenes, durations, SegmentLimits{Mode: SegmentFixed, MinMs: 10000, MaxMs: 10000})
	if len(fixed) != 3 || fixed[0].End != 2 || fixed[1].End != 4 || fixed[2].End != 6 || fixed[2].Title != "后山" {
		t.Fatalf("fixed segments pack by duration: %+v", fixed)
	}
	ranged := SegmentShotsForVideo(scenes, durations, SegmentLimits{Mode: SegmentRange, MinMs: 12000, MaxMs: 20000})
	if len(ranged) != 2 || ranged[0].End != 4 || ranged[1].Start != 4 || ranged[1].Title != "后山" {
		t.Fatalf("a short trailing scene keeps its own segment: %+v", ranged)
	}
	choppy := SegmentShotsForVideo([]string{"a", "b", "c", "d", "e", "f"}, []int64{4000, 4000, 4000, 4000, 4000, 4000}, SegmentLimits{Mode: SegmentRange, MinMs: 12000, MaxMs: 20000})
	if len(choppy) != 6 || choppy[0].End != 1 || choppy[0].Title != "a" {
		t.Fatalf("distinct scenes must be generated separately: %+v", choppy)
	}
}

func TestSegmentShotsForVideoRebalancesShortTrailingSegment(t *testing.T) {
	same := []string{"a", "a", "a", "a"}
	// 4+4+4=12 秒装满上限，最后 1 秒并不进前一段；挪一镜后两段为 8 秒与 5 秒，都不低于 5 秒下限。
	balanced := SegmentShotsForVideo(same, []int64{4000, 4000, 4000, 1000}, SegmentLimits{Mode: SegmentRange, MinMs: 5000, MaxMs: 12000})
	if len(balanced) != 2 || balanced[0] != (Segment{Start: 0, End: 2, Title: "a"}) || balanced[1] != (Segment{Start: 2, End: 4, Title: "a"}) {
		t.Fatalf("short trailing segment must borrow from the previous one: %+v", balanced)
	}
	short := SegmentShotsForVideo(same[:3], []int64{5000, 5000, 1000}, SegmentLimits{Mode: SegmentRange, MinMs: 6000, MaxMs: 10000})
	if len(short) != 2 || short[0].End != 1 || short[1].Start != 1 {
		t.Fatalf("a 5s/6s split requires less padding than 10s/1s: %+v", short)
	}
	// 前一段 9 秒的单镜挪过来会超过 10 秒上限：保持原样。
	overflow := SegmentShotsForVideo(same, []int64{5000, 5000, 9000, 2000}, SegmentLimits{Mode: SegmentRange, MinMs: 3000, MaxMs: 10000})
	if len(overflow) != 3 || overflow[2] != (Segment{Start: 3, End: 4, Title: "a"}) {
		t.Fatalf("rebalancing must not exceed the maximum: %+v", overflow)
	}
	auto := SegmentShotsForVideo([]string{"a", "a", "b", "b"}, []int64{4000, 4000, 2000, 1000}, SegmentLimits{Mode: SegmentAuto, MinMs: 4000, MaxMs: 10000})
	if len(auto) != 2 || auto[0] != (Segment{Start: 0, End: 2, Title: "a"}) || auto[1] != (Segment{Start: 2, End: 4, Title: "b"}) {
		t.Fatalf("auto mode must keep contiguous same-scene runs: %+v", auto)
	}
}

func TestStripFrameDirectivesRemovesWorkFrameRules(t *testing.T) {
	for _, tc := range []struct {
		in       string
		unwanted []string
		wanted   []string
	}{
		{"真人实拍质感，竖屏构图主体突出。横版构图，主体完整。9:16竖屏构图，冷灰蓝色调；16:9画幅比例。", []string{"竖屏", "横版", "9:16", "16:9", "画幅"}, []string{"真人实拍质感", "主体突出", "主体完整", "冷灰蓝色调"}},
		{"9:16 竖屏，人物居中", []string{"9:16", "竖屏"}, []string{"人物居中"}},
		{"画面比例为 9：16，冷色调；竖向构图", []string{"9：16", "比例", "竖向"}, []string{"冷色调"}},
		// 不是画幅要求的文字不动：短剧题材、相机画幅、时间。
		{"竖屏短剧风格，全画幅相机质感，12:30 的暖光", []string{"竖屏"}, []string{"短剧风格", "全画幅相机质感", "12:30 的暖光"}},
	} {
		got := StripFrameDirectives(tc.in)
		for _, item := range tc.unwanted {
			if strings.Contains(got, item) {
				t.Fatalf("StripFrameDirectives(%q) = %q, still contains %q", tc.in, got, item)
			}
		}
		for _, item := range tc.wanted {
			if !strings.Contains(got, item) {
				t.Fatalf("StripFrameDirectives(%q) = %q, lost %q", tc.in, got, item)
			}
		}
		if strings.HasPrefix(got, "，") || strings.Contains(got, "，，") || strings.Contains(got, "。。") {
			t.Fatalf("StripFrameDirectives(%q) left dangling punctuation: %q", tc.in, got)
		}
	}
	if got := StripFrameDirectives("9:16竖屏构图"); got != "" {
		t.Fatalf("a rule made only of frame directives must become empty, got %q", got)
	}
	if got := WithAssetRatio("横版构图，人物完整。", "9:16"); !strings.Contains(got, "最终输出画幅必须为 9:16，竖版，高度大于宽度") {
		t.Fatalf("portrait ratio was not appended: %s", got)
	}
	if got := WithAssetRatio("道具设定图", "16:9"); !strings.HasSuffix(got, "最终输出画幅必须为 16:9，横版，宽度大于高度；不得改成其他比例。") {
		t.Fatalf("landscape ratio was not appended: %s", got)
	}
}

// 设定和方案模板里的文字不经过画幅清理：角色设定里的“1:1 比例复刻”“竖向条纹”原样发给模型。
func TestCastImagePromptKeepsCastDescription(t *testing.T) {
	prompt := CastImagePrompt(AssetSettings{Mode: AssetModePortrait}, "prop", "城堡模型", "按 1:1 比例复刻的城堡模型，竖向条纹底座", "写实，9:16 竖屏构图", "冷色调；竖屏")
	for _, wanted := range []string{"按 1:1 比例复刻的城堡模型", "竖向条纹底座", "横版构图", "写实", "冷色调"} {
		if !strings.Contains(prompt, wanted) {
			t.Fatalf("cast prompt lost %q: %s", wanted, prompt)
		}
	}
	if strings.Contains(prompt, "9:16") || strings.Contains(prompt, "竖屏") {
		t.Fatalf("work frame rules leaked into the asset prompt: %s", prompt)
	}
}

// 道具模板和场景一样存进作品设置：没存过用默认模板，存了按存的渲染，未知变量保存时拒绝。
func TestCastImagePromptUsesPropTemplate(t *testing.T) {
	if got := (AssetSettings{}).Normalized().PropPrompt; got != DefaultPropPrompt() {
		t.Fatalf("empty prop prompt must fall back to the default template, got %q", got)
	}
	custom := AssetSettings{PropPrompt: "{{项目画风}}｜{{道具名称}}｜{{道具设定}}"}
	if got := CastImagePrompt(custom, "prop", "短斧", "黑色斧刃", "国漫3D", ""); got != "国漫3D｜短斧｜黑色斧刃" {
		t.Fatalf("prop prompt must render the saved template, got %q", got)
	}
	if problem := ValidateAssetPrompts(AssetSettings{PropPrompt: "{{道具名称}}{{角色名称}}"}.Normalized()); !strings.Contains(problem, "道具参考图提示词") || !strings.Contains(problem, "{{角色名称}}") {
		t.Fatalf("unknown prop placeholder must be rejected, got %q", problem)
	}
}

func TestSegmentWriterUsesSkill(t *testing.T) {
	in := SegmentPromptInput{Index: 0, Count: 2, Shots: []SegmentShot{{DurationMs: 5000, Dialogue: "醒了"}}}
	plain := SegmentWriterPrompt(in, "", nil)
	if strings.Contains(plain, "【写作技能") {
		t.Fatal("no skill selected must not mention a skill")
	}
	withSkill := SegmentWriterPrompt(in, "", &WritingSkill{Name: "老李分镜", Path: "SKILL.md", Content: "每段先写承接，再写五镜"})
	for _, want := range []string{`<skill name="老李分镜" path="SKILL.md">`, "每段先写承接，再写五镜", "保留本段参数行、镜序和时间码，执行【输出格式】与【硬性规则】"} {
		if !strings.Contains(withSkill, want) {
			t.Fatalf("skill prompt missing %q", want)
		}
	}
	rules, _, _ := strings.Cut(withSkill, "【本段素材稿】")
	for _, want := range []string{"逐字复制参数行", "按说话人逐字留在原镜", "保持作品画幅和世界设定", "逐镜动作决定登场、走位与持物归属"} {
		if !strings.Contains(rules, want) {
			t.Fatalf("writer instructions with a skill missing %q", want)
		}
	}
}
