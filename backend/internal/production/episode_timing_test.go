package production

import (
	"errors"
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
		{ShotScene{CastID: "cinema", Name: "五月影院"}, ShotScene{CastID: "cinema", Name: "放映厅（五月）"}, false},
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

func TestConfirmedSegmentEditPointUsesFinalWrittenCut(t *testing.T) {
	for _, sample := range []struct {
		prompt string
		want   int64
	}{
		{"【00.00—02.00秒｜镜头一】\n【2–7.5秒｜镜头二】\n其后至10秒是尾柄。", 7500},
		{"【00.00—07.50秒｜镜头一】\n【07.50—10.00秒｜镜头二】", 0},
		{"镜中人物看向站台，列车在7.5秒离开。", 0},
	} {
		if got := ConfirmedSegmentEditPoint(sample.prompt, 7500); got != sample.want {
			t.Fatalf("confirmed edit point %d, want %d for %q", got, sample.want, sample.prompt)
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
	prompt := SegmentVideoPrompt(SegmentPromptInput{Shots: []SegmentShot{{DurationMs: 3000}, {DurationMs: 4570}}, TrailingHandleMs: 2430})
	for _, want := range []string{"10秒｜", "03.00—07.57秒", "原分镜于 7.57 秒结束", "至 10 秒", "剪辑尾柄"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("authored timings missing %q: %s", want, prompt)
		}
	}
}

func TestSmartSegmentsFitEditableSpansAndModelTiers(t *testing.T) {
	continuous := DurationOptions{Min: 4, Max: 30, Step: 1}
	auto := StoryboardSettings{SegmentMode: SegmentAuto}
	shots := make([]ScriptShot, 8)
	for index := range shots {
		shots[index] = ScriptShot{Scene: "甲", DurationSeconds: 3.75}
	}
	for _, test := range []struct {
		name     string
		settings StoryboardSettings
		model    DurationOptions
		ends     []int
	}{
		{"continuous", auto, continuous, []int{4, 8}},
		{"short model", auto, DurationOptions{Values: []int{5, 10}}, []int{2, 4, 6, 8}},
		{"long slots only", auto, DurationOptions{Values: []int{25, 30}}, []int{8}},
		{"no slot in preferred interval", auto, DurationOptions{Values: []int{4, 30}}, []int{8}},
		{"fixed", StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 30}, continuous, []int{8}},
		{"range", StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 25, SegmentMaxSeconds: 30}, continuous, []int{8}},
	} {
		t.Run(test.name, func(t *testing.T) {
			durations, parts, err := test.settings.PlanWrittenTiming(shots, true, test.model)
			if err != nil || len(parts) != len(test.ends) {
				t.Fatalf("segments = %+v, error = %v", parts, err)
			}
			for index, end := range test.ends {
				if parts[index].End != end {
					t.Fatalf("segments = %+v, want ends %v", parts, test.ends)
				}
			}
			for _, duration := range durations {
				if duration != 3750 {
					t.Fatalf("written shot changed to %d ms", duration)
				}
			}
		})
	}
	longTake := []ScriptShot{{DurationSeconds: 18, Dialogue: strings.Repeat("词", 70)}}
	if durations, parts, err := auto.PlanWrittenTiming(longTake, true, continuous); err != nil || len(parts) != 1 || durations[0] != 18000 {
		t.Fatalf("long dialogue: %v %+v %v", durations, parts, err)
	}
}

func TestSmartSegmentsKeepDraftWhenPreferredCutsExceedBudget(t *testing.T) {
	settings := StoryboardSettings{SegmentMode: SegmentAuto}
	model := DurationOptions{Min: 4, Max: 30, Step: 1}
	shots := make([]ScriptShot, 8)
	for index := range shots {
		shots[index] = ScriptShot{DurationSeconds: 3.55, Dialogue: "请坐。"}
	}
	for _, test := range []struct{ target, parts int }{{30, 2}, {29, 1}} {
		durations, segments, err := settings.PlanEpisodeTiming(shots, test.target, model)
		if err != nil || len(segments) != test.parts {
			t.Fatalf("%ds budget: %+v, %v", test.target, segments, err)
		}
		for _, duration := range durations {
			if duration != 3550 {
				t.Fatalf("budget changed an affordable shot to %d ms", duration)
			}
		}
	}
	guide := segmentBudgetGuide(30, settings.SegmentLimits(model), model)
	if strings.Contains(guide, "1 段 × 30 秒") || !strings.Contains(guide, "4–30 秒") {
		t.Fatalf("smart grouping should describe available tiers without dictating a cut: %s", guide)
	}
}

func TestSegmentEstimateUsesRequestableDuration(t *testing.T) {
	auto := StoryboardSettings{SegmentMode: SegmentAuto}
	for _, test := range []struct {
		settings StoryboardSettings
		model    DurationOptions
		want     int
	}{
		{auto, DurationOptions{Min: 4, Max: 30}, 15},
		{auto, DurationOptions{Min: 4, Max: 30, Step: 4}, 12},
		{auto, DurationOptions{Values: []int{30, 5, 10}}, 10},
		{auto, DurationOptions{Values: []int{4, 30}}, 30},
		{auto, DurationOptions{Values: []int{5, 17, 30}}, 17},
		{auto, DurationOptions{Values: []int{4, 6}}, 6},
		{auto, DurationOptions{Values: []int{25, 30}}, 25},
		{auto, DurationOptions{}, 10},
		{StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 8, SegmentMaxSeconds: 25}, DurationOptions{Values: []int{8, 30}}, 8},
		{StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 8}, DurationOptions{Values: []int{5, 10}}, 0},
	} {
		duration, err := test.settings.SegmentLimits(test.model).TargetRequestSeconds(test.model)
		if duration != test.want || (err != nil) != (test.want == 0) {
			t.Errorf("%s %+v: got %d, %v; want %d", test.settings.SegmentMode, test.model, duration, err, test.want)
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
	var timingErr *EpisodeModelTimingError
	if _, _, err := settings.PlanEpisodeTiming(shots, 120, model); err == nil || errors.As(err, &timingErr) || !strings.Contains(err.Error(), "120 秒") || !strings.Contains(err.Error(), "至少需") {
		t.Fatalf("impossible dialogue should return an actionable budget error, got %v", err)
	}
	if _, _, err := settings.PlanEpisodeTiming(shots[:1], 20, model); !errors.As(err, &timingErr) || !strings.Contains(err.Error(), "30.0 秒") {
		t.Fatalf("request padding must count against even a short script, got %v", err)
	}
}

func TestEpisodeTimingRequiresEnoughActionForModelMinimum(t *testing.T) {
	settings := StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30, Pacing: PacingRapid}
	shot := []ScriptShot{{Action: "推开门", DurationSeconds: 3}}
	var timingErr *EpisodeModelTimingError
	if _, _, err := settings.PlanEpisodeTiming(shot, 120, DurationOptions{Min: 25, Max: 30}); !errors.As(err, &timingErr) || !strings.Contains(err.Error(), "至少 27 秒") {
		t.Fatalf("a single 3s cut cannot become 27s of material: %v", err)
	}
	durations, parts, err := settings.PlanEpisodeTiming(shot, 120, DurationOptions{Values: []int{5}})
	if err != nil || len(parts) != 1 || durations[0] != 3000 {
		t.Fatalf("brief source can use a 5s request without lengthening the original shot: %v %+v %v", durations, parts, err)
	}
}

func TestEpisodeTimingPreservesDraftNearTargetWithShortScene(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentAuto}
	var shots []ScriptShot
	for _, scene := range []struct {
		name    string
		count   int
		seconds float64
	}{
		{"桥头", 7, 2.6}, {"城门", 9, 2.65}, {"南街", 9, 2.65}, {"客栈", 9, 2.65}, {"院中", 11, 2.65},
	} {
		for range scene.count {
			shots = append(shots, ScriptShot{Scene: scene.name, DurationSeconds: scene.seconds})
		}
	}
	for _, test := range []struct {
		name           string
		model          DurationOptions
		requestSeconds int
	}{
		{"continuous", DurationOptions{Min: 25, Max: 30, Step: 1}, 130},
		{"discrete", DurationOptions{Values: []int{26, 31}}, 135},
	} {
		t.Run(test.name, func(t *testing.T) {
			durations, segments, err := settings.PlanEpisodeTiming(shots, 120, test.model)
			if err != nil || len(segments) != 5 {
				t.Fatalf("45-shot draft should fit in five model requests: %+v, %v", segments, err)
			}
			limits := settings.SegmentLimits(test.model)
			var contentMs int64
			var requestSeconds int
			for _, segment := range segments {
				var span int64
				for index := segment.Start; index < segment.End; index++ {
					shot := shots[index]
					if shot.Scene != segment.Title || durations[index] != settings.ShotMs(shot.DurationSeconds, shot.Dialogue) {
						t.Fatalf("segment crossed a scene cut or changed the draft: %+v, shot %d", segment, index)
					}
					span += durations[index]
				}
				seconds, err := limits.RequestSeconds(span, test.model)
				if err != nil {
					t.Fatal(err)
				}
				contentMs += span
				requestSeconds += seconds
			}
			if contentMs != 118900 || requestSeconds != test.requestSeconds {
				t.Fatalf("expected 118.9s of content in %ds of requests, got %dms and %ds", test.requestSeconds, contentMs, requestSeconds)
			}
		})
	}
}

func TestEpisodeTimingCompressesLongSceneToAvoidAnotherRequest(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentRange, SegmentMinSeconds: 25, SegmentMaxSeconds: 30}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	var shots []ScriptShot
	for _, scene := range []struct {
		name    string
		count   int
		seconds float64
	}{
		{"桥头", 7, 2.6}, {"城门", 11, 2.8}, {"南街", 8, 2.6}, {"南街", 1, 2.5}, {"客栈", 8, 2.6}, {"客栈", 1, 2.5}, {"院中", 8, 2.6}, {"院中", 1, 2.5},
	} {
		for range scene.count {
			shots = append(shots, ScriptShot{Scene: scene.name, DurationSeconds: scene.seconds})
		}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil || len(segments) != 5 {
		t.Fatalf("the 30.8s scene should fit into one request after modest compression: %+v, %v", segments, err)
	}
	limits := settings.SegmentLimits(model)
	var requestSeconds int
	for _, segment := range segments {
		var span int64
		for index := segment.Start; index < segment.End; index++ {
			if shots[index].Scene != segment.Title || durations[index] < MinShotMs {
				t.Fatalf("segment crossed a scene cut or shortened a shot below its minimum: %+v, shot %d", segment, index)
			}
			span += durations[index]
		}
		seconds, err := limits.RequestSeconds(span, model)
		if err != nil {
			t.Fatal(err)
		}
		if segment.Title == "城门" && (span < 29900 || span > 30000) {
			t.Fatalf("expected the 30.8s scene to be shortened to about 30s, got %dms", span)
		}
		requestSeconds += seconds
	}
	if requestSeconds != 130 {
		t.Fatalf("expected 130s of requests, got %ds", requestSeconds)
	}
}

func TestEpisodeTimingAcceptsDraftAboveTarget(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentAuto}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	var shots []ScriptShot
	for _, scene := range []string{"码头", "栈桥", "渡船", "甲板", "岸上"} {
		for range 9 {
			shots = append(shots, ScriptShot{Scene: scene, DurationSeconds: 3})
		}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil || len(segments) != 5 || len(durations) != 45 {
		t.Fatalf("135s draft should fit within the allowed drift: %+v, %v", segments, err)
	}
	for index, duration := range durations {
		if duration != 3000 {
			t.Fatalf("shot %d lost its drafted duration: %dms", index, duration)
		}
	}
}

func TestEpisodeTimingCompressesDraftBeyondAllowance(testRun *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentAuto}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	limits := settings.SegmentLimits(model)
	minimumShot, _ := settings.BoundsMs()
	sceneNames := []string{"码头", "栈桥", "渡船", "甲板", "岸上"}
	for _, test := range []struct {
		name           string
		sceneCount     int
		shotsPerScene  int
		shotSeconds    float64
		requestSeconds int
	}{
		{"fits target", 4, 14, 2.5, 120},
		{"needs allowance", 5, 10, 2.8, 135},
	} {
		testRun.Run(test.name, func(testRun *testing.T) {
			var shots []ScriptShot
			for _, scene := range sceneNames[:test.sceneCount] {
				for range test.shotsPerScene {
					shots = append(shots, ScriptShot{Scene: scene, Dialogue: "等船。", DurationSeconds: test.shotSeconds})
				}
			}
			durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
			if err != nil || len(segments) != test.sceneCount || len(durations) != len(shots) {
				testRun.Fatalf("140s draft should fit in %d model requests: %+v, %v", test.sceneCount, segments, err)
			}
			var totalRequestSeconds int
			for sceneIndex, segment := range segments {
				if segment.Start != sceneIndex*test.shotsPerScene || segment.End != (sceneIndex+1)*test.shotsPerScene || segment.Title != sceneNames[sceneIndex] {
					testRun.Fatalf("expected one request per scene, got %+v", segment)
				}
				var span int64
				for index := segment.Start; index < segment.End; index++ {
					if durations[index] < max(minimumShot, settings.SpokenMs(shots[index].Dialogue)) {
						testRun.Fatalf("shot %d compressed below its minimum: %dms", index, durations[index])
					}
					span += durations[index]
				}
				seconds, err := limits.RequestSeconds(span, model)
				if err != nil {
					testRun.Fatal(err)
				}
				totalRequestSeconds += seconds
			}
			if totalRequestSeconds != test.requestSeconds {
				testRun.Fatalf("requested %ds, want %ds", totalRequestSeconds, test.requestSeconds)
			}
		})
	}
}

func TestEpisodeTimingUsesFullEpisodeAllowanceForShortScene(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentAuto}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	var shots []ScriptShot
	for _, scene := range []struct {
		name    string
		count   int
		seconds float64
	}{
		{"码头", 5, 2.48}, {"栈桥", 10, 2.61}, {"渡船", 10, 2.61}, {"甲板", 10, 2.61}, {"岸上", 10, 2.82},
	} {
		for range scene.count {
			shots = append(shots, ScriptShot{Scene: scene.name, DurationSeconds: scene.seconds})
		}
	}
	durations, segments, err := settings.PlanEpisodeTiming(shots, 120, model)
	if err != nil || len(durations) != 45 || len(segments) != 5 || segments[0].End != 5 {
		t.Fatalf("a 12.4s scene should use the 25s slot if the full draft is near target: %+v, %v", segments, err)
	}
	var contentMs int64
	var requestSeconds int
	for _, segment := range segments {
		var span int64
		for index := segment.Start; index < segment.End; index++ {
			span += durations[index]
		}
		contentMs += span
		requestSeconds += SnapVideoSeconds(span, model)
	}
	if contentMs != 118900 || requestSeconds != 135 {
		t.Fatalf("expected 118.9s of content in 135s of requests, got %dms and %ds", contentMs, requestSeconds)
	}
}

func TestEpisodeTimingLimitsExtraRequestsAcrossScenes(t *testing.T) {
	settings := StoryboardSettings{Pacing: PacingRapid, SegmentMode: SegmentAuto}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	var shots []ScriptShot
	for _, scene := range []string{"码头", "栈桥", "渡船", "甲板", "客舱", "岸上"} {
		for range 7 {
			shots = append(shots, ScriptShot{Scene: scene, DurationSeconds: 2.8})
		}
	}
	var timingErr *EpisodeModelTimingError
	if _, _, err := settings.PlanEpisodeTiming(shots, 120, model); !errors.As(err, &timingErr) || !strings.Contains(err.Error(), "最多可排 135 秒") || !strings.Contains(err.Error(), "至少需 150.0 秒") {
		t.Fatalf("six separate 25s calls exceed the allowed drift: %v", err)
	}
}

func TestEpisodeTimingReportsUnavailableModelTier(t *testing.T) {
	settings := StoryboardSettings{SegmentMode: SegmentFixed, SegmentSeconds: 8}
	model := DurationOptions{Values: []int{5, 10, 15}}
	var timingErr *EpisodeModelTimingError
	if _, _, err := settings.PlanEpisodeTiming([]ScriptShot{{DurationSeconds: 4}}, 120, model); !errors.As(err, &timingErr) || !strings.Contains(err.Error(), "没有可用的模型时长档位") || strings.Contains(err.Error(), "分镜") {
		t.Fatalf("an unavailable fixed tier should be classified as a model timing conflict: %v", err)
	}
}

func TestEpisodeTimingReportsDialogueLongerThanAvailableModelTier(t *testing.T) {
	settings := StoryboardSettings{SegmentMode: SegmentRange, SegmentMinSeconds: 25, SegmentMaxSeconds: 28}
	model := DurationOptions{Values: []int{25, 30}}
	shots := []ScriptShot{{Dialogue: strings.Repeat("等", 116)}}
	var timingErr *EpisodeModelTimingError
	if _, _, err := settings.PlanEpisodeTiming(shots, 120, model); err == nil || errors.As(err, &timingErr) || !strings.Contains(err.Error(), "第 1 镜对白含气口需 26.3 秒") {
		t.Fatalf("a shot longer than the only available 25s tier should produce a dialogue error: %v", err)
	}
}

func TestNovelAndAuthoredScriptHaveDifferentTimingContracts(t *testing.T) {
	settings := Settings{EpisodeSeconds: 120, Storyboard: StoryboardSettings{Pacing: PacingRapid, Dialogue: DialogueDense, SegmentMode: SegmentRange, SegmentMinSeconds: 27, SegmentMaxSeconds: 30}}
	model := DurationOptions{Min: 25, Max: 30, Step: 1}
	ctx := ScriptContext{Settings: settings, Segment: settings.Storyboard.SegmentLimits(model), VideoDurations: model, SourceFormat: SourceNovel}
	novel := ScriptSystemPrompt(SourceNovel, NovelDialogueVerbatim) + ScriptPrompt(ctx)
	for _, want := range []string{"4 段 × 30 秒", "建议最多 60 镜", "逐字引用", "前后有因果的事件", "它引起的行动、决定或后果", "本集以约 120 秒为目标，最多 135 秒，无需凑整", `"durationSeconds":2,`, "2 秒有声镜可说 7 字", "3 秒镜头说完，最多 12 字", "画面看得见的变化不配同义旁白"} {
		if !strings.Contains(novel, want) {
			t.Errorf("missing novel adaptation rule %q", want)
		}
	}
	for _, forbidden := range []string{"3–6 个镜头", "按本集镜头节奏参考", "个有声镜共", "个无声镜共", "每一句台词都必须逐字保留", "短剧靠台词推动", "依次拼回原句"} {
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
	for _, want := range []string{`"durationSeconds":2.5,`, "每秒 3.5 字", "0.5 秒气口", "2.5 秒有声镜可说 7 字", "4 秒镜头说完，最多 12 字"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("custom settings missing %q", want)
		}
	}
	settings.Pacing, settings.SpeechRate, settings.LinePauseMs = PacingRapid, 2, 2000
	prompt = ScriptPrompt(ScriptContext{Settings: Settings{EpisodeSeconds: 100, Storyboard: settings}, SourceFormat: SourceNovel})
	for _, want := range []string{"3 秒有声镜可说 2 字", "2 秒气口"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("long custom pause needs longer speaking shots: missing %q", want)
		}
	}
}
