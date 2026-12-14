package app

import (
	"strings"
	"testing"
)

func TestStudioDirectorParts(t *testing.T) {
	s := ViralScript{Director: &ViralDirectorPlan{Parts: []studioPart{{"茶罐", "黄褐色麻绳柄"}, {"炉体", "米白橙带"}, {"烤网", "金属格网"}}}, Shots: []ViralScriptShot{{Visual: "宫女接过茶罐"}, {Visual: "茶罐落在炉体右侧，同框"}, {Visual: "推进炉体"}}}
	bindStudioParts(&s)
	a := s.Shots[1].Visual
	bindStudioParts(&s)
	if a != s.Shots[1].Visual || !strings.Contains(a, "黄褐色麻绳柄") || !strings.Contains(a, "米白橙带") || strings.Contains(a, "金属格网") || strings.Contains(s.Shots[0].Visual, "米白") || strings.Contains(s.Shots[2].Visual, "麻绳") {
		t.Fatal(s.Shots)
	}
}
func TestStudioDirectorTail(t *testing.T) {
	tail := ViralScriptShot{Visual: "套装全景定格", Voiceover: "十年烧不烂，一炉暖冬夜。18.8元起的围炉煮茶套装，现货速发，烧坏包赔。把仪式感带回家。", Start: 34, End: 45}
	if studioSpeechFits(tail, 11, true) {
		t.Fatal("crowded closing line")
	}
	s := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 34, Visual: "展示"}, tail}}
	if e := fitStudioTimeline(&s, 45, []int{45}); e != nil || s.Shots[1].Start >= 34 || s.Shots[1].End != 45 {
		t.Fatal(e, s.Shots)
	}
	tail.Voiceover = "十八块八起，把暖意带回家。"
	if !studioSpeechFits(tail, 6, true) {
		t.Fatal("short closing line")
	}
}
func TestStudioDirectorReview(t *testing.T) {
	shots := []ViralScriptShot{{Start: 28, End: 34, Voiceover: "这陶土耐火。"}}
	yes, no := true, false
	for _, tc := range []struct {
		heard  []studioHeardLine
		status string
	}{
		{nil, "unavailable"}, {[]studioHeardLine{{1, "这陶土耐火", &yes}}, "passed"},
		{[]studioHeardLine{{1, "这陶土聂火", &yes}}, "deviated"}, {[]studioHeardLine{{1, "", &no}}, "deviated"},
	} {
		r := studioFinishReview(&ViralOutputReview{}, viralOutputReviewResponse{Heard: tc.heard, Pass: &yes}, shots, 45)
		if r.Status != tc.status || r.Status == "deviated" && (len(r.Issues) != 1 || r.Issues[0].Start != 28) {
			t.Fatal(r)
		}
	}
}
