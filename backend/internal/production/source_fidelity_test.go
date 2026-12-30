package production

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestAdaptedNovelRequiresLiteralSourceAnchors(t *testing.T) {
	chapters := []string{"她没有告诉他真相。门刚关上。", "火车已经开走。"}
	shots := []ScriptShot{
		{Speaker: "她", Dialogue: "我没说。", SourceQuote: "没有告诉他真相"},
		{Action: "站台逐渐安静"},
		{Speaker: "旁白", Dialogue: "已经来不及了。", SourceQuote: "火车已经开走。"},
		{Speaker: "他", Dialogue: "错过了。", SourceQuote: "关上。火车"},
		{Speaker: "她", Dialogue: "你等等。", SourceQuote: "。"},
		{Speaker: "她", Dialogue: "我走了。"},
	}
	selected, missing := CheckAdaptedDialogueSources(chapters, shots)
	if selected != 5 || len(missing) != 3 || !strings.Contains(missing[0], "第4镜") {
		t.Fatalf("selected %d, invalid citations %v", selected, missing)
	}
	ctx := ScriptContext{Settings: Settings{NovelDialogueMode: NovelDialogueAdapted}, SourceFormat: SourceNovel}
	adapted := ScriptSystemPrompt(SourceNovel, NovelDialogueAdapted) + ScriptPrompt(ctx)
	if !strings.Contains(adapted, "有出处的口语化改编") || strings.Contains(adapted, "入选短句逐字引用") || !strings.Contains(adapted, "sourceQuote 必须逐字连续摘录") {
		t.Fatalf("adaptation contract: %s", adapted)
	}
	for _, format := range []string{SourceScript, SourceStoryboard} {
		ctx.SourceFormat = format
		locked := ScriptSystemPrompt(format, NovelDialogueAdapted) + ScriptPrompt(ctx)
		if !strings.Contains(locked, "每一句台词都必须逐字保留") || strings.Contains(locked, "有出处的口语化改编") {
			t.Fatalf("%s contract: %s", format, locked)
		}
	}
}

func TestPlanAndScriptReadTheSameChapterTail(t *testing.T) {
	source := []Chapter{{Index: 1, Text: strings.Repeat("春", 8500) + "雪后看见第一列火车"}}
	plan := PlanPrompt("书", Settings{}, "", source, 2, "", &WritingSkill{Name: "试用分集", Content: "以事件容量估时"})
	script := ScriptPrompt(ScriptContext{SourceChapters: source})
	if !strings.Contains(plan, "以事件容量估时") || !strings.Contains(plan, "雪后看见第一列火车") || !strings.Contains(script, "雪后看见第一列火车") {
		t.Fatal("chapter tail and planning method must reach their text steps")
	}
}

func TestPlanValidatesSharedChapterExcerpts(t *testing.T) {
	const first, second = "初雪落下。", "渡船离岸。"
	chapters := []Chapter{{Index: 1, Text: first + "有人等候。有人等候。" + second}, {Index: 2, Text: "列车到站。"}}
	window := func(start, end string) map[int]SourceWindow {
		return map[int]SourceWindow{1: {StartQuote: start, EndQuote: end}}
	}
	for _, test := range []struct {
		name   string
		first  map[int]SourceWindow
		second map[int]SourceWindow
		issue  string
	}{
		{"ordered", window(first, first), window(second, second), ""},
		{"missing", nil, window(second, second), "缺少"},
		{"missing quote", window(first, ""), window(second, second), "含正文"},
		{"punctuation only", window("。", "。"), window(second, second), "含正文"},
		{"absent", window("从未写过。", first), window(second, second), "不存在"},
		{"ambiguous", window(first, "有人等候。"), window(second, second), "不唯一"},
		{"wrong chapter", map[int]SourceWindow{2: {StartQuote: "列车到站。", EndQuote: "列车到站。"}}, window(second, second), "不属于"},
		{"reverse window", window(second, first), window(second, second), "之前"},
		{"overlap", window(first, second), window(second, second), "重叠"},
		{"viewpoint revisit", window(first, second), map[int]SourceWindow{1: {StartQuote: first, EndQuote: first, RevisitReason: "改由等船的人回看初雪。"}}, ""},
		{"empty revisit reason", window(first, second), map[int]SourceWindow{1: {StartQuote: first, EndQuote: first, RevisitReason: "…"}}, "重叠"},
		{"reversed episodes", window(second, second), window(first, first), "倒序"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"episodes": []any{
				map[string]any{"chapters": []int{1}, "synopsis": "上集", "sourceWindows": test.first},
				map[string]any{"chapters": []int{1, 2}, "synopsis": "下集", "sourceWindows": test.second},
			}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = ParsePlan(string(raw), chapters)
			if test.issue == "" && err != nil || test.issue != "" && (err == nil || !strings.Contains(err.Error(), test.issue)) {
				t.Fatalf("ParsePlan returned %v, expected issue %q", err, test.issue)
			}
		})
	}
	if err := validatePlanWindows([]PlannedEpisode{
		{Chapters: []int{1}, SourceWindows: window(first, second)},
		{Chapters: []int{1}, SourceWindows: map[int]SourceWindow{1: {StartQuote: first, EndQuote: first, RevisitReason: "改用旁观者视角。"}}},
		{Chapters: []int{1}, SourceWindows: window(second, second)},
	}, chapters); err == nil {
		t.Fatal("a flashback cannot reset the position for later unmarked episodes")
	}
}

func TestPlanRecoversGapsInSourceOrder(t *testing.T) {
	batch := []Chapter{{Index: 2, Text: "第二章原文"}, {Index: 4, Text: "第四章原文"}, {Index: 5, Text: "来。去。"}, {Index: 6}}
	raw := `{"episodes":[{"chapters":[2],"synopsis":" "},{"chapters":[5],"synopsis":"上半","sourceWindows":{"5":{"startQuote":"来。","endQuote":"来。"}}},{"chapters":[5,6],"synopsis":"下半","sourceWindows":{"5":{"startQuote":"去。","endQuote":"去。"}}}]}`
	episodes, err := ParsePlan(raw, batch)
	if err != nil || len(episodes) != 4 {
		t.Fatalf("planned episodes: %+v, %v", episodes, err)
	}
	for index, want := range [][]int{{2}, {4}, {5}, {5, 6}} {
		if !slices.Equal(episodes[index].Chapters, want) {
			t.Fatalf("episode %d: %+v", index, episodes[index])
		}
	}
	if episodes[0].Synopsis != batch[0].Text || episodes[1].Synopsis != batch[1].Text || len(episodes[0].Warnings) != 1 || len(episodes[1].Warnings) != 1 {
		t.Fatalf("gap must use its own source: %+v", episodes)
	}
	middle := `{"episodes":[{"chapters":[2],"synopsis":"开场"},{"chapters":[5,6],"synopsis":"结尾"}]}`
	episodes, err = ParsePlan(middle, batch)
	if err != nil || len(episodes) != 3 || !slices.Equal(episodes[1].Chapters, []int{4}) {
		t.Fatalf("middle gap: %+v, %v", episodes, err)
	}
	episodes, err = ParsePlan(`{"episodes":[{"chapters":[2,5],"synopsis":"合并集"}]}`, batch)
	if err != nil || len(episodes) != 2 || !slices.Equal(episodes[0].Chapters, []int{2, 4, 5}) || len(episodes[0].Warnings) != 1 {
		t.Fatalf("gap inside one episode: %+v, %v", episodes, err)
	}
}

func TestStoryboardImportRejectsPartialResults(t *testing.T) {
	const header = "| 动作 | 对白 | 旁白 |\n| --- | --- | --- |\n"
	mixed := header + "| 推门 | 甲：我回来了 | 三年前，她也说过这句话 |"
	if shots, err := ParseStoryboardSource(mixed); shots != nil || err == nil || !strings.Contains(err.Error(), "第 3 行") {
		t.Fatalf("ambiguous speech columns: %+v, %v", shots, err)
	}
	if lines, err := SourceDialogueLines(mixed, SourceStoryboard); lines != nil || err == nil {
		t.Fatalf("ambiguous board cannot pass dialogue check: %+v, %v", lines, err)
	}
	if shots, err := ParseStoryboardSource("未制成表格的分镜"); shots != nil || err != nil {
		t.Fatalf("unrecognized format must allow transcription: %+v, %v", shots, err)
	}
	const row = "| 推门 | — | 她回来了 |\n"
	atLimit := header + strings.Repeat(row, MaxScriptShots)
	shots, err := ParseStoryboardSource(atLimit)
	if err != nil || len(shots) != MaxScriptShots || shots[0].Speaker != "旁白" || shots[0].Dialogue != "她回来了" {
		t.Fatalf("at limit: %d shots, %v", len(shots), err)
	}
	tooMany, err := json.Marshal(map[string]any{"shots": append(shots, shots[0])})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{atLimit + row, string(tooMany)} {
		if parsed, err := ParseStoryboardSource(raw); parsed != nil || err == nil || !strings.Contains(err.Error(), "第 241 镜") {
			t.Fatalf("over-limit import: %d shots, %v", len(parsed), err)
		}
	}
	if parsed, err := ParseScriptWithDiagnostics(string(tooMany)); err != nil || len(parsed.Shots) != MaxScriptShots || len(parsed.Warnings) != 1 {
		t.Fatalf("over-limit generated script: %d shots, %v, %v", len(parsed.Shots), parsed.Warnings, err)
	}
}

func TestParseScriptWithDiagnosticsKeepsUsableShots(t *testing.T) {
	raw := `{"shots":[{"scene":"室内","action":"推门"},{"scene":3},{"dialogue":"等等。","speaker":"甲"}]}`
	result, err := ParseScriptWithDiagnostics(raw)
	if err != nil || len(result.Shots) != 2 || len(result.Warnings) != 1 {
		t.Fatalf("diagnostic parse = %+v, %v", result, err)
	}
	if !strings.Contains(result.Warnings[0], "第 2 镜") {
		t.Fatalf("warning should identify the invalid shot: %v", result.Warnings)
	}
	if _, err := ParseStoryboardSource(raw); err == nil {
		t.Fatal("strict import must reject malformed user-authored shots")
	}
}

func TestParseScriptWithDiagnosticsAcceptsAnnotatedArray(t *testing.T) {
	for _, raw := range []string{
		`以下是结果：[ {"action":"推门"} ]`,
		`[{"dialogue":"回来。"}] 完毕`,
		`[1] 剧本 {"shots":[{"action":"推门"}]}`,
		"```json\n[{\"dialogue\":\"等等。\"}]\n```",
	} {
		result, err := ParseScriptWithDiagnostics(raw)
		if err != nil || len(result.Shots) != 1 {
			t.Fatalf("annotated array = %+v, %v", result, err)
		}
	}
}

func TestParsePlanRequiresMappedContentAndKeepsSplitWithoutSynopsis(t *testing.T) {
	batch := []Chapter{{Index: 1, Title: "渡口", Text: "上船。离岸。"}}
	for _, raw := range []string{`{}`, `{"episodes":[]}`, `{"episodes":[{"title":"甲","chapters":[1.9]}]}`, `{"episodes":[{"title":"乙","chapters":[9]}]}`} {
		if result, err := ParsePlan(raw, batch); err == nil || len(result) != 0 {
			t.Fatalf("empty plan advanced: %s, %+v", raw, result)
		}
	}
	raw := `{"episodes":[{"chapters":["1"],"sourceWindows":{"1":{"startQuote":"上船。","endQuote":"上船。"}}},{"chapters":[1],"title":"启程","sourceWindows":{"1":{"startQuote":"离岸。","endQuote":"离岸。"}}}]}`
	got, err := ParsePlan(raw, batch)
	if err != nil || len(got) != 2 || got[0].Title != "渡口" || got[0].Synopsis != "" || got[1].SourceWindows[1].StartQuote != "离岸。" {
		t.Fatalf("split without synopsis: %+v, %v", got, err)
	}
	if _, err := ParsePlan(strings.ReplaceAll(raw, "离岸。", "上船。"), batch); err == nil || !strings.Contains(err.Error(), "重叠") {
		t.Fatalf("overlap must still fail: %v", err)
	}
	badTitle := strings.Replace(raw, `"title":"启程"`, `"title":7,"synopsis":{}`, 1)
	got, err = ParsePlan(badTitle, batch)
	if err != nil || len(got) != 2 || got[1].SourceWindows[1].StartQuote != "离岸。" || len(got[1].Warnings) != 1 || !strings.Contains(got[1].Warnings[0], "synopsis") {
		t.Fatalf("bad optional fields lost a mapped episode: %+v, %v", got, err)
	}
	if _, err := ParsePlan(strings.Replace(badTitle, `"startQuote":"离岸。"`, `"startQuote":7`, 1), batch); err == nil {
		t.Fatal("invalid source binding must still fail")
	}
}

func TestParseScriptOptionalFieldsDoNotDiscardDialogueOrCast(t *testing.T) {
	raw := `以下是结果 {"episode":{"hook":5,"synopsis":" 城门 "},"cast":[42,{"kind":"character","name":"甲","appearance":"灰衣","voice":5}],
		"shots":[{"camera":3,"extra":"忽略","characters":["甲",5,"乙"],"durationSeconds":"3.5秒","dialogue":"回来。","action":"推门"},
		{"videoPrompt":"镜头移向门外"},{"dialogue":"等等。"}]} 完毕`
	got, err := ParseScriptWithDiagnostics(raw)
	if err != nil || len(got.Shots) != 3 || len(got.Cast) != 1 || got.Cast[0].Name != "甲" || got.Episode.Synopsis != "城门" {
		t.Fatalf("usable fields lost: %+v, %v", got, err)
	}
	shot := got.Shots[0]
	if shot.DurationSeconds != 3.5 || shot.Dialogue != "回来。" || shot.Action != "推门" || !slices.Equal(shot.Characters, []string{"甲", "乙"}) || got.Shots[2].Action != "" {
		t.Fatalf("shot contents changed: %+v", got.Shots)
	}
	if got.Cast[0].Appearance != "灰衣" || got.Cast[0].Voice != "" || len(got.Warnings) != 4 || !strings.Contains(got.Warnings[0], "camera") || !strings.Contains(got.Warnings[0], "characters") || !strings.Contains(strings.Join(got.Warnings, " "), "voice") {
		t.Fatalf("missing field and cast diagnostics: %v", got.Warnings)
	}
}

func TestParseScriptCountsOnlyUsableShots(t *testing.T) {
	raw := `[null,` + strings.Repeat(`{"action":"推门"},`, MaxScriptShots-1) + `{"dialogue":"最后一句。"}]`
	got, err := ParseScriptWithDiagnostics(raw)
	if err != nil || len(got.Shots) != MaxScriptShots || got.Shots[MaxScriptShots-1].Dialogue != "最后一句。" || len(got.Warnings) != 1 {
		t.Fatalf("lost last usable shot: %d, %v, %v", len(got.Shots), got.Warnings, err)
	}
	if _, err := ParseScriptWithDiagnostics(`{"shots":[null,{"scene":3}]}`); err == nil {
		t.Fatal("empty result must fail")
	}
}

func TestStoryboardImportKeepsOneRowAsOneLockedShot(t *testing.T) {
	raw := "动作\t对白\t时长\n推门\t甲：等等。<br>甲：先别走。\t8"
	shots, err := ParseStoryboardSource(raw)
	if err != nil || len(shots) != 1 {
		t.Fatalf("one row must stay one shot: %#v, %v", shots, err)
	}
	if shots[0].DurationSeconds != 8 || shots[0].Speaker != "甲" || !strings.Contains(shots[0].Dialogue, "等等。\n先别走") {
		t.Fatalf("row fields changed: %#v", shots[0])
	}
	_, err = ParseStoryboardSource("动作\t对白\t时长\n推门\t甲：等等。<br>乙：好。\t8")
	if err == nil || !strings.Contains(err.Error(), "只能记录一位说话人") {
		t.Fatalf("multiple speakers in one locked row must be rejected: %v", err)
	}
	for _, duration := range []string{"-3", "0", "3–5 秒"} {
		if _, err := ParseStoryboardSource("动作\t时长\n推门\t" + duration); err == nil || !strings.Contains(err.Error(), "第 2 行") {
			t.Fatalf("invalid authored duration %q must identify the row: %v", duration, err)
		}
	}
}

func TestDialogueOrderMultiplicityAndAttribution(t *testing.T) {
	const script = "雨中传来一句“门外有人。”\n甲（低声）：“等等。”\n乙：等等。\n旁白：天亮了，雨也停了。"
	lines, err := SourceDialogueLines(script, SourceScript)
	expected := []DialogueLine{{Text: "门外有人。"}, {Speaker: "甲", Text: "等等。"}, {Speaker: "乙", Text: "等等。"}, {Speaker: "旁白", Text: "天亮了，雨也停了。"}}
	if err != nil || !slices.Equal(lines, expected) {
		t.Fatalf("source: %+v, %v", lines, err)
	}
	characters := NewCastIndex()
	characters.Add("character-a", "甲", "阿甲")
	shots := []DialogueLine{{"乙", "门外有人"}, {"阿甲", "等等"}, {"乙", "等等"}, {"画外音", "天亮了"}, {"旁白", "雨也停了"}}
	for _, test := range []struct {
		name    string
		shots   []DialogueLine
		missing []string
	}{
		{"split and alias", shots, nil},
		{"one repeat missing", slices.Delete(slices.Clone(shots), 2, 3), []string{"乙：等等。"}},
		{"reordered", []DialogueLine{shots[0], shots[2], shots[1], shots[3], shots[4]}, []string{"乙：等等。"}},
		{"speaker changed", []DialogueLine{shots[0], shots[1], shots[1], shots[3], shots[4]}, []string{"乙：等等。"}},
		{"split across speakers", []DialogueLine{shots[0], shots[1], shots[2], shots[3], {"甲", "雨也停了"}}, []string{"旁白：天亮了，雨也停了。"}},
	} {
		if missing := MissingDialogue(lines, test.shots, characters); !slices.Equal(missing, test.missing) {
			t.Errorf("%s: missing %v, want %v", test.name, missing, test.missing)
		}
	}
	board, err := SourceDialogueLines("角色\t动作\t对白\n甲\t推门\t我回来了", SourceStoryboard)
	if err != nil || len(board) != 1 || board[0].Speaker != "" {
		t.Fatalf("an inferred speaker is not author attribution: %+v, %v", board, err)
	}
	wrapped, err := SourceDialogueLines("甲：“门外有人，\n我去开门。”\n乙：好。", SourceScript)
	if err != nil || len(wrapped) != 2 || dialogueKey(wrapped[0].Text) != "门外有人我去开门" || wrapped[0].Speaker != "甲" {
		t.Fatalf("multiline quoted dialogue: %+v, %v", wrapped, err)
	}
}

func TestScriptDialogueCheckIgnoresStageDirectionsAndMatchesSpeakerModifiers(t *testing.T) {
	const script = `沈砚轻轻呼气：“……回来了。”

光幕同步显示短字段：任务完成｜寿命＋100年｜修为保留。

极短的记忆碎片闪过：被围攻的庭院；他转身挡在薇澜身前。

沈砚小声给自己壮胆：“修为都还在，我怕什么。”

刚才那句“我怕什么”的气势全没了。

画面接到暖灯下：她伏案睡着，沈砚把披肩搭在她肩上。

前世沈砚现场对白：“再来一次。”

薇澜画外音：“他们拦我，我就破了他们的阵。”

前世薇澜：“老师！”`

	lines, err := SourceDialogueLines(script, SourceScript)
	if err != nil {
		t.Fatalf("SourceDialogueLines error: %v", err)
	}
	if len(lines) != 5 {
		t.Fatalf("expected 5 dialogue lines without narrative false positives, got %d: %+v", len(lines), lines)
	}

	characters := NewCastIndex()
	characters.Add("c-shenyan", "沈砚", "老师", "宿主")
	characters.Add("c-weilan", "薇澜", "老师的学生")

	shots := []DialogueLine{
		{Speaker: "沈砚", Text: "……回来了。"},
		{Speaker: "沈砚", Text: "修为都还在，我怕什么。"},
		{Speaker: "沈砚", Text: "再来一次。"},
		{Speaker: "薇澜", Text: "他们拦我，我就破了他们的阵。"},
		{Speaker: "薇澜", Text: "老师！"},
	}
	if missing := MissingDialogue(lines, shots, characters); len(missing) != 0 {
		t.Fatalf("expected all 5 modified-speaker lines to match, got missing: %v", missing)
	}

	// 换错说话人或遗漏台词仍必须被检出。
	wrongSpeaker := slices.Clone(shots)
	wrongSpeaker[3].Speaker = "沈砚"
	if missing := MissingDialogue(lines, wrongSpeaker, characters); !slices.Equal(missing, []string{"薇澜画外音：他们拦我，我就破了他们的阵。"}) {
		t.Fatalf("expected wrong speaker to be flagged, got: %v", missing)
	}

	// 长别名优先于短别名（“老师的学生”归属薇澜，不误归“老师”沈砚）。
	if id, ok := characters.LookupSpeaker("老师的学生轻声"); !ok || id != "c-weilan" {
		t.Fatalf("expected longest alias prefix match c-weilan, got %q (%v)", id, ok)
	}
}
