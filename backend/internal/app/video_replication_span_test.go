package app

import "testing"

func TestVideoReplicationWanProductSpan(t *testing.T) {
	p := VideoReplicationParameters{Model: "lec-aj-wan-3-0", ReferenceMode: "reference", ReplaceMode: "product", AudioMode: "keep", KeepOriginalAudio: true, GenerateAudio: true, MaxReferenceVideos: 5, MaxReferenceAudios: 5, MaxReferenceVideoSeconds: 15, MaxReferenceOutputSeconds: 30, SegmentSeconds: 10}
	for i := 2; i <= 30; i++ {
		p.ShotSeconds = append(p.ShotSeconds, i)
	}
	for _, tc := range []struct {
		ms          int64
		output, ref int
	}{{15000, 15, 15}, {15933, 16, 14}, {20000, 20, 10}} {
		s := videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: tc.ms}, p)
		if len(s) != 1 || s[0].EndMs != tc.ms || s[0].StartMs != 0 || s[0].Seconds != tc.output || videoReplicationClipSeconds(p, s[0].Seconds, 0) != tc.ref {
			t.Fatal(s)
		}
	}
	if len(videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: 20001}, p)) != 2 {
		t.Fatal("2x limit")
	}
	p.OriginalSpeed = true
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000, DurationSec: 15}}}
	if videoReplicationSegmentMaxSeconds(p, 10) != 15 || canExtractReplicationVoice(p, b) || len(videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: 15933}, p)) != 2 {
		t.Fatal("original speed")
	}
	p.OriginalSpeed = false
	if !canExtractReplicationVoice(p, b) {
		t.Fatal("voice fits")
	}
	p.AudioMode = "replace"
	if videoReplicationClipSeconds(p, 16, 1) != 10 || videoReplicationSegmentMaxSeconds(p, 10) != 20 {
		t.Fatal("voice budget")
	}
	p.OriginalSpeed = true
	if videoReplicationSegmentMaxSeconds(p, 10) != 10 {
		t.Fatal("original voice limit")
	}
	p.OriginalSpeed = false
	p.ShotSeconds = []int{5, 10, 15, 21, 30}
	if videoReplicationSegmentMaxSeconds(p, 10) != 15 {
		t.Fatal("discrete limit")
	}
}
