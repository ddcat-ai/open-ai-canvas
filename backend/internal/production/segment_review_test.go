package production

import (
	"strings"
	"testing"
)

func TestSegmentReviewRespectsIntentAcrossScenes(t *testing.T) {
	empty, err := ParseBible(`{"eraAnchor":"秋季山谷","scenes":[{"name":"无人木桥"}]}`)
	if err != nil || empty.WorldAnchor.Direction() == "" {
		t.Fatalf("unpeopled location lost its setting: %+v, %v", empty, err)
	}
	in := SegmentPromptInput{Shots: []SegmentShot{{Scene: "桥", Camera: "固定", DurationMs: 10000}, {Scene: "桥", Camera: "固定", DurationMs: 15000}}}
	if notes := SegmentReviewNotes(in, "水位涨过桥墩。", nil, nil); len(notes) != 0 {
		t.Fatalf("silent locked camera needs no performance warning: %v", notes)
	}
	in.GenerateAudio, in.SoundMode = true, SoundOnSet
	in.Shots = []SegmentShot{{ShotSize: "特写", Action: "指尖停在票号上", Speaker: "甲", Dialogue: "零六。"}, {ShotSize: "特写", Action: "手掌遮住票号", Speaker: "乙", Dialogue: "零六。"}}
	prompt := "甲：“零六。”票面写着00006。背景音乐渐起。只有梦中出现投影。"
	if issue := SegmentDialogueIssue(in.Shots, prompt); !strings.Contains(issue, "第 2 镜") {
		t.Fatalf("repeated lines must be accounted for in order: %s", issue)
	}
	notes := strings.Join(SegmentReviewNotes(in, prompt, []string{"投影"}, []string{"梦中允许投影"}), "\n")
	for _, risk := range []string{"手部特写", "画内数字", "配乐入点"} {
		if !strings.Contains(notes, risk) {
			t.Errorf("missing %s in %s", risk, notes)
		}
	}
	if strings.Contains(notes, "投影") || SegmentDialogueIssue(in.Shots, prompt+"乙：“零六。”") != "" {
		t.Fatal("lost an explicit world exception or a repeated line")
	}
	in.SoundMode = SoundAsWritten
	if strings.Contains(strings.Join(SegmentReviewNotes(in, prompt, nil, nil), "\n"), "配乐入点") {
		t.Fatal("a scored sequence cannot be reviewed as on-set sound")
	}
	in.Shots = []SegmentShot{{DurationMs: 2500, Action: "手掌按平布条，伸出手指，随后收拢。"}}
	notes = strings.Join(SegmentReviewNotes(in, "票面写着一千二百。", nil, nil), "\n")
	if !strings.Contains(notes, "第 1 镜在三秒内") || !strings.Contains(notes, "画内数字") {
		t.Fatal(notes)
	}
	in.Shots[0].DurationMs = 9000
	if notes := SegmentReviewNotes(in, "她口述一千二百。", nil, nil); len(notes) != 0 {
		t.Fatalf("slow intentional gestures and spoken numbers need no warning: %v", notes)
	}
}
