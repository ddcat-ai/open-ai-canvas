package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationScopeAndReview(t *testing.T) {
	b := VideoReplicationStoryboard{SourceLook: "左侧黄色小鸭玩偶，右侧另有同款玩偶", NewSubject: "棕色松鼠"}
	p := VideoReplicationParameters{ReplaceMode: "combination", SubjectHint: "左边的黄鸭"}
	refs := []map[string]string{{"category": "product_image"}}
	s := videoReplicationProductCoverage("product", p, b, "a", refs)
	if !strings.Contains(s, p.SubjectHint) || strings.Contains(s, "不同款式都要换") {
		t.Fatal(s)
	}
	p.SubjectHint = "跳跳松鼠"
	b.SourceLook = ""
	b.NewSubject = "一只红棕色的松鼠玩偶"
	if resolvedProductTarget(p, b).SubjectHint != "" {
		t.Fatal("new SKU used as old")
	}
	b.SourceLook = "牛奶"
	b.NewSubject = "橙汁"
	p.SubjectHint = "牛奶"
	if s := videoReplicationProductCoverage("product", p, b, "a", refs); strings.Contains(s, "翅膀") {
		t.Fatal(s)
	}
	for _, c := range []struct {
		raw, status string
		n           int
	}{
		{`{"compared":true}`, "skipped", 0},
		{`{"compared":true,"issues":[]}`, "review", 0},
		{`{"compared":true,"issues":[{"start":4.5,"end":5,"evidence":"鸭嘴"},{"start":11.5,"end":12,"evidence":"旧轮廓"},{"start":16.5,"end":20,"evidence":"超时"},{"evidence":"缺时间"},null]}`, "warn", 2},
	} {
		var r videoReplicationProductReviewResult
		if err := json.Unmarshal([]byte(c.raw), &r); err != nil {
			t.Fatal(err)
		}
		v := videoReplicationProductReviewCheck(r, 18533)
		if v.Status != c.status || len(v.Issues) != c.n {
			t.Fatal(v)
		}
	}
}
func TestVideoReplicationOriginalSpeedAndMissingLines(t *testing.T) {
	p := VideoReplicationParameters{OriginalSpeed: true, ReferenceMode: "reference", ReplaceMode: "product", AudioMode: "replace", MaxReferenceVideos: 1, MaxReferenceVideoSeconds: 15, MaxReferenceAudios: 1}
	for i := 5; i <= 30; i++ {
		p.ShotSeconds = append(p.ShotSeconds, i)
	}
	a := VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{HasAudio: true, DurationMs: 18533, Shots: []VideoReplicationSourceShot{{StartMs: 0, EndMs: 9000, Voiceover: "第一句"}, {StartMs: 9000, EndMs: 18533, SpeechDetected: true}}}}}
	parts := videoReplicationSourceSegments(a.Videos[0], p)
	if len(parts) != 2 || parts[0].EndMs != 9000 || parts[1].EndMs != 18533 || replicationSpanFits(p, 18533, 10) {
		t.Fatal(parts)
	}
	b := VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 9000, Voiceover: "第一句"}, {SourceStartMs: 9000, SourceEndMs: 18533}}}
	if validateReplicationShotSpeech(p, &a, &b) == nil {
		t.Fatal("missing second speech")
	}
	a.Videos[0].Shots[1].SpeechDetected = false
	if err := validateReplicationShotSpeech(p, &a, &b); err != nil {
		t.Fatal(err)
	}
	a.Videos[0].Shots[1].Voiceover = "第二句"
	if validateReplicationShotSpeech(p, &a, &b) == nil {
		t.Fatal("lost transcribed speech")
	}
	p.AudioMode = "mute"
	if err := validateReplicationShotSpeech(p, &a, &b); err != nil {
		t.Fatal(err)
	}
}
func TestVideoReplicationBurnAdapted(t *testing.T) {
	b := VideoReplicationStoryboard{Subtitles: true, SubtitlesAdapted: true, Shots: []VideoReplicationShot{{ID: "a", DurationSec: 5, Subtitle: "松鼠玩偶", SourceEndMs: 5000}}}
	runs := []model.VideoReplicationShotRun{{ID: "run", ShotID: "a", Status: model.VideoReplicationRunSucceeded, OutputResourceID: "result"}}
	timeline, _, missing := buildVideoReplicationTimeline(b, VideoReplicationParameters{Ratio: "9:16", Resolution: "720p"}, nil, runs, func(string) int64 { return 5000 })
	if len(missing) > 0 || timeline.BurnSubtitleStyle == "" || len(timeline.Clips) != 2 || timeline.Clips[1].Text != "松鼠玩偶" {
		t.Fatal(timeline)
	}
	if dir := os.Getenv("REPLICATION_QA_RENDER"); dir != "" {
		c := timeline.Clips[1]
		ass, err := viralCaptionASS(&ViralCaptionPlan{Style: timeline.BurnSubtitleStyle, Font: timeline.BurnSubtitleFont, Cues: []ViralCaptionCue{{StartMs: c.StartMs, EndMs: c.StartMs + c.DurationMs, Text: c.Text}}}, 720, 1280)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "preview.ass"), []byte(ass), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=black:s=720x1280:d=1", "-vf", "ass=preview.ass,scale=360:640", "-ss", "0.8", "-frames:v", "1", "caption.png")
		cmd.Dir = dir
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(raw))
		}
	}
	b.Subtitles = false
	b.SubtitlesAdapted = false
	timeline, _, _ = buildVideoReplicationTimeline(b, VideoReplicationParameters{}, nil, runs, func(string) int64 { return 5000 })
	if timeline.BurnSubtitleStyle != "" || len(timeline.Clips) != 1 {
		t.Fatal("unwanted captions")
	}
}

func TestVideoReplicationStartSpeedCompatibility(t *testing.T) {
	for _, c := range []struct {
		body        string
		saved, want bool
	}{
		{`{"originalSpeed":true}`, false, true}, {`{"originalSpeed":false}`, true, false}, {`{}`, true, true}, {`{}`, false, false},
	} {
		var input VideoReplicationStartInput
		if err := json.Unmarshal([]byte(c.body), &input); err != nil {
			t.Fatal(err)
		}
		p := VideoReplicationParameters{OriginalSpeed: c.saved, ReferenceMode: "reference", ReplaceMode: "product", MaxReferenceVideos: 1, MaxReferenceVideoSeconds: 15, ShotSeconds: []int{10, 15, 20, 25, 30}}
		input.applySpeed(&p)
		if p.OriginalSpeed != c.want {
			t.Fatalf("body=%s saved=%v got=%v", c.body, c.saved, p.OriginalSpeed)
		}
		if c.want && replicationSpanFits(p, 18533, 10) {
			t.Fatal("original speed allowed compressed reference")
		}
	}
}
