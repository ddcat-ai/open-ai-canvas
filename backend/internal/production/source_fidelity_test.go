package production

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestPlanRecoversGapsInSourceOrder(t *testing.T) {
	batch := []Chapter{{Index: 2, Text: "第二章原文"}, {Index: 4, Text: "第四章原文"}, {Index: 5}, {Index: 6}}
	raw := `{"episodes":[{"chapters":[2],"synopsis":" "},{"chapters":[5],"synopsis":"上半"},{"chapters":[5,6],"synopsis":"下半"}]}`
	episodes, err := ParsePlan(raw, batch)
	if err != nil || len(episodes) != 4 {
		t.Fatalf("planned episodes: %+v, %v", episodes, err)
	}
	for index, want := range [][]int{{2}, {4}, {5}, {5, 6}} {
		if !slices.Equal(episodes[index].Chapters, want) {
			t.Fatalf("episode %d: %+v", index, episodes[index])
		}
	}
	if episodes[0].Synopsis != batch[0].Text || episodes[1].Synopsis != batch[1].Text {
		t.Fatalf("gap must use its own source: %+v", episodes)
	}
	middle := `{"episodes":[{"chapters":[2],"synopsis":"开场"},{"chapters":[5,6],"synopsis":"结尾"}]}`
	episodes, err = ParsePlan(middle, batch)
	if err != nil || len(episodes) != 3 || !slices.Equal(episodes[1].Chapters, []int{4}) {
		t.Fatalf("middle gap: %+v, %v", episodes, err)
	}
	episodes, err = ParsePlan(`{"episodes":[{"chapters":[2,5],"synopsis":"合并集"}]}`, batch)
	if err != nil || len(episodes) != 2 || !slices.Equal(episodes[0].Chapters, []int{2, 4, 5}) {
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
	if parsed, err := ParseScript(string(tooMany)); parsed != nil || err == nil {
		t.Fatalf("over-limit generated script: %d shots, %v", len(parsed), err)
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
