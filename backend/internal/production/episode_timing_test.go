package production

import (
	"slices"
	"strings"
	"testing"
)

func TestShotSceneAliasesAndExplicitSlate(t *testing.T) {
	for _, test := range []struct {
		before, after ShotScene
		cut           bool
	}{
		{ShotScene{CastID: "station", Name: "总站"}, ShotScene{CastID: "station", Name: "老车站"}, false},
		{ShotScene{CastID: "station", Name: "老车站"}, ShotScene{CastID: "station", Name: "老车站", Transition: TransitionWhite}, true},
		{ShotScene{CastID: "station", Name: "总站（日）"}, ShotScene{CastID: "station", Name: "老车站（夜）"}, true},
		{ShotScene{CastID: "station", Name: "总站（内景）"}, ShotScene{CastID: "station", Name: "老车站（外景）"}, true},
		{ShotScene{CastID: "station", Name: "总站"}, ShotScene{CastID: "station", Name: "老车站（三年后）"}, true},
		{ShotScene{CastID: "city-a", Name: "总站"}, ShotScene{CastID: "city-b", Name: "总站"}, true},
		{ShotScene{Name: "总站"}, ShotScene{Name: "渡口"}, true},
	} {
		if got := test.after.CutsAfter(test.before); got != test.cut {
			t.Errorf("%+v → %+v: cut = %v, want %v", test.before, test.after, got, test.cut)
		}
	}
}

func TestSceneBoundariesApplyAcrossSourcesAndModelSlots(t *testing.T) {
	model := DurationOptions{Values: []int{4, 8, 12, 15}}
	for _, settings := range []StoryboardSettings{{}, {SegmentMode: SegmentFixed, SegmentSeconds: 12}, {SegmentMode: SegmentAuto}} {
		for _, locations := range [][]string{{"候车厅", "", "车厢"}, {"维修间", "维修间", "月台"}} {
			var shots []ScriptShot
			for _, scene := range locations {
				shots = append(shots, ScriptShot{Scene: scene, DurationSeconds: 4})
			}
			for _, source := range []string{SourceNovel, SourceScript, SourceStoryboard} {
				var durations []int64
				var segments []Segment
				var err error
				if source == SourceNovel {
					durations, segments, err = settings.PlanEpisodeTiming(shots, 24, model)
				} else {
					durations, segments, err = settings.PlanWrittenTiming(shots, source == SourceStoryboard, model)
				}
				if err != nil || !slices.Equal(durations, []int64{4000, 4000, 4000}) || len(segments) != 2 || segments[0].End != 2 || segments[1].Title != locations[2] {
					t.Fatalf("%s/%s %q: %v %+v %v", settings.SegmentMode, source, locations, durations, segments, err)
				}
			}
		}
	}
}

func TestSceneBoundaryChargesBothRequestsAndKeepsWrittenCuts(t *testing.T) {
	model := DurationOptions{Values: []int{5, 10, 15}}
	settings := StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 10}
	shots := []ScriptShot{{Scene: "甲", DurationSeconds: 4}, {Scene: "乙", DurationSeconds: 4}}
	if _, _, err := settings.PlanEpisodeTiming(shots, 15, model); err == nil || !strings.Contains(err.Error(), "20.0 秒") {
		t.Fatalf("two scenes each need one 10s request: %v", err)
	}
	if _, _, err := settings.PlanWrittenTiming([]ScriptShot{{Scene: "仓库", DurationSeconds: 12}}, true, model); err == nil || !strings.Contains(err.Error(), "第 1 镜") {
		t.Fatalf("a locked 12s shot must not be truncated to 10: %v", err)
	}
	if _, _, err := settings.PlanWrittenTiming([]ScriptShot{{DurationSeconds: 1, Dialogue: "把门钥匙放在窗台上。"}}, true, model); err == nil || !strings.Contains(err.Error(), "气口") {
		t.Fatalf("a locked shot must report inadequate dialogue time: %v", err)
	}
	if _, err := (StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 8}).SegmentLimits(model).RequestSeconds(5000, model); err == nil {
		t.Fatal("a fixed duration between model tiers must not silently change")
	}
	prompt := SegmentVideoPrompt(SegmentPromptInput{Shots: []SegmentShot{{DurationMs: 3000}, {DurationMs: 4000}}, TrailingHandleMs: 3000})
	for _, want := range []string{"10秒｜", "03.00—07.00秒", "原分镜于 7 秒结束", "至 10 秒", "剪辑尾柄"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("authored timings missing %q: %s", want, prompt)
		}
	}
}

func TestEpisodeBudgetPacksRapidCutsIntoFourModelRequests(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	shots := make([]ScriptShot, 60)
	for index := range shots {
		shots[index] = ScriptShot{Scene: "街道", DurationSeconds: 2}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil || len(segments) != 4 {
		t.Fatalf("60 two-second cuts should fit four requests: %v %v", segments, err)
	}
	for index, segment := range segments {
		if segment.Start != index*15 || segment.End != (index+1)*15 {
			t.Fatalf("incorrect segment: %+v", segment)
		}
		var total int64
		for _, duration := range durations[segment.Start:segment.End] {
			total += duration
		}
		if total != 30000 || SnapVideoSeconds(total, model) != 30 {
			t.Fatalf("requested %d ms", total)
		}
	}
}

func TestDefaultDramaPacingFitsSevenPerformedShotsPerThirtySeconds(t *testing.T) {
	settings := StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 30}.Normalized()
	if settings.ShotTarget(30) != 7 || settings.CameraMotion != 5 || settings.Dialogue != DialogueStandard {
		t.Fatalf("unexpected performance defaults: %+v", settings)
	}
	model := DurationOptions{Values: []int{25, 30}}
	lines := []string{"不能干换人。", "不批。", "青砖、板瓦不够用就去库房提。", "给你60人凑合用吧。", "不批。", "看着太费劲，打回去。", "叫他用表格的形式重做一遍。"}
	seconds := []float64{4.5, 3.8, 4.1, 4.5, 4.2, 4.3, 4.6}
	var shots []ScriptShot
	for range 4 {
		for index, line := range lines {
			shots = append(shots, ScriptShot{Scene: "议事厅", Dialogue: line, DurationSeconds: seconds[index]})
		}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil || len(segments) != 4 {
		t.Fatalf("four 30s scenes: %+v, %v", segments, err)
	}
	for _, segment := range segments {
		var total int64
		for index := segment.Start; index < segment.End; index++ {
			if durations[index] < max(2500, settings.SpokenMs(shots[index].Dialogue)) {
				t.Fatalf("shot %d shortened to %d ms", index+1, durations[index])
			}
			total += durations[index]
		}
		if segment.End-segment.Start != 7 || total != 30000 || SnapVideoSeconds(total, model) != 30 {
			t.Fatalf("expected seven shots within the 30s SKU: %+v %d ms", segment, total)
		}
	}
}

func TestEpisodeBudgetPreservesWordsAndUsesModelSlots(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30}
	model := DurationOptions{Values: []int{30, 25}}
	shots := make([]ScriptShot, 60)
	for index := range shots {
		shots[index] = ScriptShot{Scene: "车站", DurationSeconds: 3}
		if index%3 == 0 {
			shots[index].Dialogue = "等一下。"
		}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil {
		t.Fatal(err)
	}
	var requests int
	for _, segment := range segments {
		var total int64
		for index := segment.Start; index < segment.End; index++ {
			if durations[index] < max(MinShotMs, settings.SpokenMs(shots[index].Dialogue)) {
				t.Fatal("compressed speech or a shot below its minimum")
			}
			total += durations[index]
		}
		requests += SnapVideoSeconds(total, model)
	}
	if requests != 120 || len(segments) != 4 {
		t.Fatalf("wanted four affordable slots, got %d seconds in %d segments", requests, len(segments))
	}
	for index := range shots {
		shots[index].Dialogue = "把这句话逐字说完再关门。"
	}
	if _, _, err := settings.PlanEpisodeTiming(shots, 120, model); err == nil || !strings.Contains(err.Error(), "120 秒") || !strings.Contains(err.Error(), "至少需") {
		t.Fatalf("impossible dialogue should return an actionable budget error, got %v", err)
	}
	if _, _, err := settings.PlanEpisodeTiming(shots[:1], 20, model); err == nil || !strings.Contains(err.Error(), "25.0 秒") {
		t.Fatalf("request padding must count against even a short script, got %v", err)
	}
}

func TestSegmentPromptPaddingFollowsShotLengths(t *testing.T) {
	shots := []SegmentShot{{DurationMs: 2000}, {DurationMs: 3000}, {DurationMs: 1000}}
	FitSegmentPromptTiming(shots, 9, StoryboardSettings{Pacing: PacingRapid})
	if shots[0].DurationMs != 3000 || shots[1].DurationMs != 3000 || shots[2].DurationMs != 3000 {
		t.Fatalf("head, dialogue, and reaction beats must share model padding: %+v", shots)
	}
}

func TestEpisodeTimingRequiresEnoughActionForModelMinimum(t *testing.T) {
	settings := StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30, Pacing: PacingRapid}
	shot := []ScriptShot{{Action: "推开门", DurationSeconds: 3}}
	if _, _, err := settings.PlanEpisodeTiming(shot, 120, DurationOptions{Min: 25, Max: 30}); err == nil || !strings.Contains(err.Error(), "25.0 秒") {
		t.Fatalf("a single 3s cut cannot become 25s of material: %v", err)
	}
	durations, parts, err := settings.PlanEpisodeTiming(shot, 120, DurationOptions{Values: []int{5}})
	if err != nil || len(parts) != 1 || durations[0] != 3000 {
		t.Fatalf("brief source can use a 5s request without lengthening the original shot: %v %+v %v", durations, parts, err)
	}
}

func TestNovelAndAuthoredScriptHaveDifferentTimingContracts(t *testing.T) {
	settings := Settings{EpisodeSeconds: 120, Storyboard: StoryboardSettings{Pacing: PacingRapid, Dialogue: DialogueDense, SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30}}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	ctx := ScriptContext{Settings: settings, Segment: settings.Storyboard.SegmentLimits(model), VideoDurations: model, SourceFormat: SourceNovel}
	novel := ScriptSystemPrompt(SourceNovel, NovelDialogueVerbatim) + ScriptPrompt(ctx)
	for _, want := range []string{"4 段 × 30 秒", "建议最多 60 镜", "逐字引用", "关键选择和后果", "接住上一镜", "总秒数也要在这个预算内", `"durationSeconds":2,`, "2 秒有声镜可说 7 字", "3 秒镜头说完，最多 12 字", "40 个有声镜共 80 秒", "合计控制在 280 字以内", "20 个无声镜共 40 秒", "画面看得见的变化不配同义旁白"} {
		if !strings.Contains(novel, want) {
			t.Errorf("missing novel adaptation rule %q", want)
		}
	}
	for _, forbidden := range []string{"3–6 个镜头", "每一句台词都必须逐字保留", "短剧靠台词推动", "依次拼回原句"} {
		if strings.Contains(novel, forbidden) {
			t.Errorf("novel adaptation conflicts with %q", forbidden)
		}
	}
	ctx.SourceFormat = SourceScript
	authored := ScriptSystemPrompt(SourceScript, NovelDialogueAdapted) + ScriptPrompt(ctx)
	if !strings.Contains(authored, "每一句台词都必须逐字保留") || !strings.Contains(authored, "依次拼回原句") || strings.Contains(authored, "选句上限") {
		t.Fatal("script dialogue must retain full fidelity")
	}
	ctx.SourceFormat = SourceStoryboard
	storyboard := ScriptPrompt(ctx)
	if !strings.Contains(storyboard, "镜头数与原分镜一致") || strings.Contains(storyboard, "4 段 × 30 秒") || strings.Contains(storyboard, "选句上限") {
		t.Fatal("explicit storyboard timings and shot count must survive transcription")
	}
}

func TestNovelDialogueGuideFitsActualModelSlots(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, Dialogue: DialogueDense, SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	shots := make([]ScriptShot, 60)
	for index := range shots {
		shots[index] = ScriptShot{Scene: "院门", DurationSeconds: 2}
		if index%3 != 2 {
			shots[index].Dialogue = "你把门打开吧。"
		}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil || len(segments) != 4 {
		t.Fatalf("the example with 40 seven-character lines and 20 action shots must fit the project: %+v, %v", segments, err)
	}
	for _, segment := range segments {
		var duration int64
		for _, shotMs := range durations[segment.Start:segment.End] {
			duration += shotMs
		}
		if seconds := SnapVideoSeconds(duration, model); seconds != 30 {
			t.Fatalf("expected four 30-second model requests; got %d seconds", seconds)
		}
	}
}

func TestNovelDialogueGuideUsesCustomSpeechAndPacing(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingFast, Dialogue: DialogueCustom, SpeechRate: 3.5, LinePauseMs: 500, LineMaxRunes: 20, LineSeconds: 5}
	prompt := ScriptPrompt(ScriptContext{Settings: Settings{EpisodeSeconds: 100, Storyboard: settings}, SourceFormat: SourceNovel})
	for _, want := range []string{`"durationSeconds":2.5,`, "每秒 3.5 字", "0.5 秒气口", "2.5 秒有声镜可说 7 字", "4 秒镜头说完，最多 12 字", "20 个有声镜共 50 秒", "合计控制在 140 字以内", "20 个无声镜共 50 秒"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("custom settings missing %q", want)
		}
	}
	settings.Pacing, settings.SpeechRate, settings.LinePauseMs = PacingRapid, 2, 2000
	prompt = ScriptPrompt(ScriptContext{Settings: Settings{EpisodeSeconds: 100, Storyboard: settings}, SourceFormat: SourceNovel})
	for _, want := range []string{"3 秒有声镜可说 2 字", "13 个有声镜共 39 秒", "30 个无声镜共 60 秒"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("long custom pause needs longer speaking shots: missing %q", want)
		}
	}
}
